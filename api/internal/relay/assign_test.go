package relay

import (
	"errors"
	"io"
	"log/slog"
	"testing"
)

func TestOneRelayPerSession(t *testing.T) {
	relays := []string{"http://r1:8889"}
	h := New(Config{Relays: func() []string { return relays }}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ready := AgentStatus{Enabled: true, Ready: true}
	for _, id := range []string{"a", "b", "c"} {
		if err := h.Report(id, ready); err != nil {
			t.Fatal(err)
		}
	}
	watch := func(game int64) (Session, error) {
		return h.Watch(WatchRequest{Platform: "EUW1", GameID: game, EncryptionKey: "abcdefgh12345678"})
	}

	s1, err := watch(1)
	if err != nil || s1.RelayURL != "http://r1:8889" {
		t.Fatalf("1re partie: %q %v", s1.RelayURL, err)
	}
	if _, err := watch(2); !errors.Is(err, ErrNoRelay) {
		t.Fatalf("relais saturé: %v", err)
	}
	// A second viewer of the same game joins, on the same relay.
	if again, err := watch(1); err != nil || again.ID != s1.ID || again.RelayURL != s1.RelayURL {
		t.Fatalf("même partie: %+v %v", again, err)
	}

	relays = []string{"http://r1:8889", "http://r2:8889"} // scaled up
	s2, err := watch(2)
	if err != nil || s2.RelayURL != "http://r2:8889" {
		t.Fatalf("2e partie: %q %v", s2.RelayURL, err)
	}
	cmd, err := h.Poll(t.Context(), "b")
	if err != nil || cmd == nil || cmd.Watch.MediaMTXURL != s2.RelayURL {
		t.Fatalf("commande: %+v %v", cmd, err)
	}
}

func TestLeastLoadedRelay(t *testing.T) {
	h := New(Config{RelayCapacity: 2, Relays: func() []string { return []string{"r1", "r2"} }},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	var got []string
	for i, id := range []string{"a", "b", "c", "d", "e"} {
		if err := h.Report(id, AgentStatus{Enabled: true, Ready: true}); err != nil {
			t.Fatal(err)
		}
		s, err := h.Watch(WatchRequest{Platform: "EUW1", GameID: int64(i + 1), EncryptionKey: "abcdefgh12345678"})
		if i == 4 {
			if !errors.Is(err, ErrNoRelay) {
				t.Fatalf("capacité dépassée: %v", err)
			}
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, s.RelayURL)
	}
	if want := "r1 r2 r1 r2"; join(got) != want {
		t.Fatalf("répartition = %q", join(got))
	}
}

func join(s []string) (out string) {
	for i, v := range s {
		if i > 0 {
			out += " "
		}
		out += v
	}
	return out
}
