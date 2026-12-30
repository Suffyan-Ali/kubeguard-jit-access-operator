// KubeGuard is a deliberately small, single-namespace access controller.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	group     = "security.kubeguard.io/v1alpha1"
	ns        = "payments"
	custom    = "/apis/" + group + "/namespaces/" + ns
	requests  = custom + "/accessrequests"
	decisions = custom + "/accessdecisions"
	bindings  = "/apis/rbac.authorization.k8s.io/v1/namespaces/" + ns + "/rolebindings"
	saDir     = "/var/run/secrets/kubernetes.io/serviceaccount/"
)

type API struct {
	base, tokenFile string
	http            *http.Client
}

func inCluster() (*API, error) {
	ca, err := os.ReadFile(saDir + "ca.crt")
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, fmt.Errorf("invalid API CA")
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}, MaxIdleConnsPerHost: 4, IdleConnTimeout: 30 * time.Second}
	return &API{"https://kubernetes.default.svc", saDir + "token", &http.Client{Transport: tr, Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// Never include credentials, request bodies, API error bodies or free-form reasons in logs.
func (a *API) call(ctx context.Context, method, path string, in, out any) error {
	var buf bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&buf).Encode(in); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, &buf)
	if err != nil {
		return err
	}
	// Projected ServiceAccount tokens rotate without restarting the process.
	token, err := os.ReadFile(a.tokenFile)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(token)) == 0 {
		return fmt.Errorf("empty service account credential")
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "kubeguard/v0.1")
	if method == "PATCH" {
		req.Header.Set("Content-Type", "application/merge-patch+json")
	} else if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s API transport failed", method)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s returned %d", method, strings.Split(path, "?")[0], resp.StatusCode)
	}
	if out == nil {
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return err
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

// Read every page before deriving desired state. Never treat a failed list as empty.
func list[T any](ctx context.Context, a *API, path string) ([]T, error) {
	var items []T
	q := url.Values{"limit": {"200"}}
	for {
		var page struct {
			Items []T `json:"items"`
			Meta  struct {
				Next string `json:"continue"`
			} `json:"metadata"`
		}
		if err := a.call(ctx, "GET", path+"?"+q.Encode(), nil, &page); err != nil {
			return nil, err
		}
		if page.Items == nil {
			return nil, fmt.Errorf("invalid list response for %s", path)
		}
		items = append(items, page.Items...)
		if page.Meta.Next == "" {
			return items, nil
		}
		if q.Get("continue") == page.Meta.Next {
			return nil, fmt.Errorf("repeated page token")
		}
		q.Set("continue", page.Meta.Next)
	}
}
