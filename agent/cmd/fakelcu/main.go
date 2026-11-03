// Command fakelcu imitates the League client's local API for development on Linux:
// it writes a lockfile into -dir and serves HTTPS (self-signed) on 127.0.0.1.
//
//	go run ./cmd/fakelcu -dir /tmp/fakelol
//	# then set "lol_dir": "/tmp/fakelol" in the agent config
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"time"
)

func main() {
	dir := flag.String("dir", "fakelol", "dossier où écrire le lockfile")
	failLaunch := flag.Bool("fail-launch", false, "répondre 500 à watch/launch")
	flag.Parse()

	pw := make([]byte, 12)
	_, _ = rand.Read(pw)
	password := hex.EncodeToString(pw)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	var mu sync.Mutex
	phase := "None"

	mux := http.NewServeMux()
	mux.HandleFunc("GET /lol-gameflow/v1/gameflow-phase", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(phase)
	})
	mux.HandleFunc("POST /lol-gameflow/v1/watch/launch", func(w http.ResponseWriter, r *http.Request) {
		var args []string
		if err := json.NewDecoder(r.Body).Decode(&args); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		log.Printf("watch/launch %q", args)
		if *failLaunch {
			http.Error(w, `{"message":"fake failure"}`, http.StatusInternalServerError)
			return
		}
		mu.Lock()
		phase = "WatchInProgress"
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	auth := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "riot" || p != password {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		log.Printf("%s %s", r.Method, r.URL.Path)
		mux.ServeHTTP(w, r)
	})

	if err := os.MkdirAll(*dir, 0o755); err != nil {
		log.Fatal(err)
	}
	lockfile := filepath.Join(*dir, "lockfile")
	content := fmt.Sprintf("LeagueClient:%d:%d:%s:https", os.Getpid(), port, password)
	if err := os.WriteFile(lockfile, []byte(content), 0o644); err != nil {
		log.Fatal(err)
	}
	defer os.Remove(lockfile)

	srv := &http.Server{Handler: auth, TLSConfig: &tls.Config{Certificates: []tls.Certificate{selfSigned()}}}
	go func() {
		if err := srv.ServeTLS(ln, "", ""); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	log.Printf("faux client LCU sur https://127.0.0.1:%d, lockfile %s", port, lockfile)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig
	_ = srv.Close()
}

func selfSigned() tls.Certificate {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
