// Package discovery finds the video relays (MediaMTX pods) through the Kubernetes API.
// Each relay listens on its node (hostPort), so its address is the node's IP.
package discovery

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const serviceAccount = "/var/run/secrets/kubernetes.io/serviceaccount/"

type Kubernetes struct {
	API       string // base URL of the API server
	TokenFile string
	Namespace string
	Selector  string // label selector of the relay pods
	Address   string // node address type: ExternalIP, or InternalIP (minikube)
	Port      string
	Client    *http.Client

	mu     sync.Mutex
	relays []string
}

// InCluster reads the pod's service account.
func InCluster() (*Kubernetes, error) {
	ca, err := os.ReadFile(serviceAccount + "ca.crt")
	if err != nil {
		return nil, err
	}
	ns, err := os.ReadFile(serviceAccount + "namespace")
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("certificat du cluster illisible")
	}
	return &Kubernetes{
		API:       "https://kubernetes.default.svc",
		TokenFile: serviceAccount + "token",
		Namespace: strings.TrimSpace(string(ns)),
		Client: &http.Client{
			Timeout:   5 * time.Second,
			Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
		},
	}, nil
}

// List returns the URLs of the ready relays, as of the last successful Refresh.
func (k *Kubernetes) List() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.relays)
}

type podList struct {
	Items []struct {
		Metadata struct {
			DeletionTimestamp *string `json:"deletionTimestamp"`
		} `json:"metadata"`
		Spec struct {
			NodeName string `json:"nodeName"`
		} `json:"spec"`
		Status struct {
			Conditions []struct {
				Type   string `json:"type"`
				Status string `json:"status"`
			} `json:"conditions"`
		} `json:"status"`
	} `json:"items"`
}

type node struct {
	Status struct {
		Addresses []struct {
			Type    string `json:"type"`
			Address string `json:"address"`
		} `json:"addresses"`
	} `json:"status"`
}

// Refresh reads the pods and their nodes again. On error the previous list stays.
func (k *Kubernetes) Refresh(ctx context.Context) error {
	var pods podList
	path := "/api/v1/namespaces/" + url.PathEscape(k.Namespace) + "/pods?labelSelector=" + url.QueryEscape(k.Selector)
	if err := k.get(ctx, path, &pods); err != nil {
		return err
	}
	var relays []string
	for _, p := range pods.Items {
		ready := false
		for _, c := range p.Status.Conditions {
			ready = ready || c.Type == "Ready" && c.Status == "True"
		}
		if !ready || p.Metadata.DeletionTimestamp != nil || p.Spec.NodeName == "" {
			continue
		}
		var n node
		if err := k.get(ctx, "/api/v1/nodes/"+url.PathEscape(p.Spec.NodeName), &n); err != nil {
			return err
		}
		for _, a := range n.Status.Addresses {
			if a.Type == k.Address {
				relays = append(relays, "http://"+net.JoinHostPort(a.Address, k.Port))
				break
			}
		}
	}
	slices.Sort(relays)
	k.mu.Lock()
	k.relays = relays
	k.mu.Unlock()
	return nil
}

func (k *Kubernetes) get(ctx context.Context, path string, out any) error {
	// Read each time: the kubelet rotates the token.
	token, err := os.ReadFile(k.TokenFile)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.API+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	res, err := k.Client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("API Kubernetes: HTTP %d sur %s", res.StatusCode, path)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
