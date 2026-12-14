package relay

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"
)

// fakeStore is a Store in a variable: it exercises the save and load of the state.
type fakeStore struct {
	mu    sync.Mutex
	state []byte
	err   error
}

func (f *fakeStore) Update(_ context.Context, fn func([]byte) ([]byte, error)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	next, err := fn(f.state)
	if err == nil && next != nil {
		f.state = next
	}
	return err
}

// TestMain runs the whole package three times: state in memory, through a fake store and,
// with LMW_TEST_DATABASE_URL, through PostgreSQL.
func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 {
		testStore = func(*testing.T) Store { return &fakeStore{} }
		code = m.Run()
	}
	if url := os.Getenv("LMW_TEST_DATABASE_URL"); code == 0 && url != "" {
		testStore = func(t *testing.T) Store { return emptyPostgres(t, url) }
		code = m.Run()
	}
	os.Exit(code)
}

// replicas returns two Hubs sharing one store, like two API pods.
func replicas(t *testing.T) (a, b *Hub) {
	t.Helper()
	var s Store = &fakeStore{}
	if testStore != nil {
		s = testStore(t)
	}
	cfg := Config{Store: s, PollWait: 2 * time.Second, PollEvery: 10 * time.Millisecond}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(cfg, log), New(cfg, log)
}

func TestAcrossReplicas(t *testing.T) {
	a, b := replicas(t)
	if err := a.Report("pc1", ready()); err != nil {
		t.Fatal(err)
	}
	if av := avail(t, b); av.Ready != 1 {
		t.Fatalf("availability on the other replica %+v", av)
	}

	got := make(chan *Command, 1)
	go func() { c, _ := a.Poll(context.Background(), "pc1"); got <- c }()
	time.Sleep(50 * time.Millisecond)
	s, err := b.Watch(req)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-got:
		if c == nil || c.Type != "watch" || c.Watch.EncryptionKey != req.EncryptionKey {
			t.Fatalf("command %+v", c)
		}
	case <-time.After(time.Second):
		t.Fatal("the other replica's command never arrived")
	}
	if st := state(t, a, s.ID); st.State != Starting {
		t.Fatalf("session %+v", st)
	}
}

func TestOneAgentOneSession(t *testing.T) {
	a, b := replicas(t)
	if err := a.Report("pc1", ready()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 10)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := req
			r.GameID += int64(i)
			_, errs[i] = []*Hub{a, b}[i%2].Watch(r)
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrNoAgent):
			t.Fatal(err)
		}
	}
	if won != 1 {
		t.Fatalf("%d sessions for one agent", won)
	}
}

func TestStoreDown(t *testing.T) {
	h := New(Config{Store: &fakeStore{err: errors.New("dial tcp: secret-host refused")}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, err := h.Watch(req)
	if !errors.Is(err, ErrStore) || err.Error() != ErrStore.Error() {
		t.Fatalf("got %v, want a bare ErrStore", err)
	}
}
