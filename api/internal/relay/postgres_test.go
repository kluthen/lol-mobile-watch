package relay

import (
	"context"
	"testing"
)

// emptyPostgres is the database of LMW_TEST_DATABASE_URL, its state erased.
func emptyPostgres(t *testing.T, url string) Store {
	t.Helper()
	ctx := context.Background()
	p, err := OpenPostgres(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err := p.Update(ctx, func([]byte) ([]byte, error) { return []byte{}, nil }); err != nil {
		t.Fatal(err)
	}
	return p
}
