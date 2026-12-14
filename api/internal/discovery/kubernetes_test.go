package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRefresh(t *testing.T) {
	down := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down || r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/api/v1/namespaces/lol/pods":
			pod := func(node, ready, extra string) string {
				return `{"metadata":{` + extra + `},"spec":{"nodeName":"` + node + `"},"status":{"conditions":[{"type":"Ready","status":"` + ready + `"}]}}`
			}
			_, _ = w.Write([]byte(`{"items":[` + pod("b", "True", "") + "," + pod("a", "True", "") + "," +
				pod("c", "False", "") + "," + pod("d", "True", `"deletionTimestamp":"x"`) + "," + pod("", "True", "") + `]}`))
		case "/api/v1/nodes/a", "/api/v1/nodes/b":
			ip := map[string]string{"a": "1.1.1.1", "b": "2.2.2.2"}[filepath.Base(r.URL.Path)]
			_, _ = w.Write([]byte(`{"status":{"addresses":[{"type":"InternalIP","address":"10.0.0.1"},{"type":"ExternalIP","address":"` + ip + `"}]}}`))
		default:
			t.Errorf("appel inattendu: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k := &Kubernetes{API: srv.URL, TokenFile: token, Namespace: "lol", Selector: "app=mediamtx",
		Address: "ExternalIP", Port: "8889", Client: srv.Client()}

	if err := k.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{"http://1.1.1.1:8889", "http://2.2.2.2:8889"}
	if got := k.List(); !slices.Equal(got, want) {
		t.Fatalf("relais = %v, attendu %v", got, want)
	}
	down = true
	if err := k.Refresh(context.Background()); err == nil {
		t.Fatal("erreur attendue")
	}
	if got := k.List(); !slices.Equal(got, want) {
		t.Fatalf("liste perdue après une erreur: %v", got)
	}
}
