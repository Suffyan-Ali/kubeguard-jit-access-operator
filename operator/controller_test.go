package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

const id = "ef31a933-8dc5-435f-b27a-561abcdde123"

func example() (request, decision, time.Time) {
	start := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	reviewed := start.Add(8 * time.Second)
	r := request{Meta: metadata{Name: "incident", Namespace: ns, UID: id, Version: "2", Created: &start}, Spec: requestSpec{"alex", "pod-log-reader", 60}}
	d := decision{Meta: metadata{Name: "incident", Namespace: ns, UID: "review-1", Created: &reviewed}, Spec: decisionSpec{id, "sam", "Approved"}}
	return r, d, reviewed
}
func TestEligibility(t *testing.T) {
	cases := []struct {
		name, expected string
		change         func(*request, *decision, *time.Time)
	}{
		{"approved", "Active", func(*request, *decision, *time.Time) {}},
		{"no review", "Pending", func(_ *request, d *decision, _ *time.Time) { *d = decision{} }},
		{"wrong namespace", "Rejected", func(r *request, _ *decision, _ *time.Time) { r.Meta.Namespace = "other" }},
		{"invalid ID", "Rejected", func(r *request, _ *decision, _ *time.Time) { r.Meta.UID = "broken" }},
		{"no timestamp", "Rejected", func(r *request, _ *decision, _ *time.Time) { r.Meta.Created = nil }},
		{"late review", "Expired", func(r *request, _ *decision, n *time.Time) { *n = r.deadline().Add(time.Second) }},
		{"exact deadline", "Expired", func(r *request, _ *decision, n *time.Time) { *n = r.deadline() }},
		{"right before deadline", "Active", func(r *request, _ *decision, n *time.Time) { *n = r.deadline().Add(-time.Nanosecond) }},
		{"wrong clock", "Rejected", func(r *request, _ *decision, n *time.Time) { *n = r.Meta.Created.Add(-time.Second) }},
		{"role injection", "Rejected", func(r *request, _ *decision, _ *time.Time) { r.Spec.Profile = "other" }},
		{"wrong requester", "Rejected", func(r *request, _ *decision, _ *time.Time) { r.Spec.Requester = "guest" }},
		{"too short", "Rejected", func(r *request, _ *decision, _ *time.Time) { r.Spec.TTL = 29 }},
		{"too long", "Rejected", func(r *request, _ *decision, _ *time.Time) { r.Spec.TTL = 901 }},
		{"upper bound", "Active", func(r *request, _ *decision, _ *time.Time) { r.Spec.TTL = 900 }},
		{"lower bound", "Active", func(r *request, _ *decision, _ *time.Time) { r.Spec.TTL = 30 }},
		{"same person", "Rejected", func(r *request, d *decision, _ *time.Time) { d.Spec.Reviewer = r.Spec.Requester }},
		{"unknown reviewer", "Rejected", func(_ *request, d *decision, _ *time.Time) { d.Spec.Reviewer = "visitor" }},
		{"stale approval", "Rejected", func(_ *request, d *decision, _ *time.Time) { d.Spec.UID = "stale" }},
		{"wrong review name", "Rejected", func(_ *request, d *decision, _ *time.Time) { d.Meta.Name = "different" }},
		{"denied", "Denied", func(_ *request, d *decision, _ *time.Time) { d.Spec.Verdict = "Denied" }},
		{"unknown verdict", "Rejected", func(_ *request, d *decision, _ *time.Time) { d.Spec.Verdict = "Allow" }},
		{"deleting decision", "Rejected", func(_ *request, d *decision, n *time.Time) { d.Meta.Deleting = n }},
		{"deleting request", "Revoked", func(r *request, _ *decision, n *time.Time) { r.Meta.Deleting = n }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, d, n := example()
			tc.change(&r, &d, &n)
			s := evaluate(r, d, n)
			if s.Phase != tc.expected || ((s.Binding != "") != (s.Phase == "Active")) {
				t.Fatalf("bad state %+v", s)
			}
		})
	}
}

// Stateful TLS API double. It validates the wire contract, not Kubernetes authorization.
type fixture struct {
	mu                                                                sync.Mutex
	r                                                                 request
	d                                                                 decision
	bs                                                                []binding
	reqGone, reviewGone, denyDelete, denyList, staleRead, bumpVersion bool
	posts, deletes, patches                                           int
}

func (f *fixture) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if q.Header.Get("Authorization") != "Bearer fixture" {
		http.Error(w, "sensitive-test-body", 401)
		return
	}
	enc := json.NewEncoder(w)
	listResponse := func(data any) { _ = enc.Encode(map[string]any{"items": data}) }
	path := q.URL.Path
	switch {
	case q.Method == "GET" && path == requests:
		if f.denyList {
			http.Error(w, "sensitive-test-body", 503)
			return
		}
		if f.reqGone {
			listResponse([]request{})
			return
		}
		listResponse([]request{f.r})
	case q.Method == "GET" && path == decisions:
		if f.reviewGone {
			listResponse([]decision{})
			return
		}
		listResponse([]decision{f.d})
	case q.Method == "GET" && path == bindings:
		listResponse(f.bs)
	case q.Method == "GET" && path == requests+"/incident":
		current := f.r
		if f.staleRead {
			current.Meta.UID = "replaced"
		}
		_ = enc.Encode(current)
	case q.Method == "GET" && path == decisions+"/incident":
		_ = enc.Encode(f.d)
	case q.Method == "PATCH" && path == requests+"/incident/status":
		if f.bumpVersion {
			f.bumpVersion = false
			f.r.Meta.Version = "99"
		}
		var patch request
		if q.Header.Get("Content-Type") != "application/merge-patch+json" || json.NewDecoder(q.Body).Decode(&patch) != nil || patch.Meta.Version != f.r.Meta.Version {
			w.WriteHeader(409)
			return
		}
		f.patches++
		f.r.Status = patch.Status
		f.r.Meta.Version = fmt.Sprint(f.patches + 2)
		_ = enc.Encode(f.r)
	case q.Method == "POST" && path == bindings:
		var b binding
		if len(f.bs) > 0 || json.NewDecoder(q.Body).Decode(&b) != nil || !b.matches(grant(f.r)) {
			w.WriteHeader(409)
			return
		}
		f.posts++
		b.Meta.UID = "binding"
		b.Meta.Version = "7"
		f.bs = append(f.bs, b)
		w.WriteHeader(201)
	case q.Method == "DELETE" && path == bindings+"/kg-"+id:
		if f.denyDelete {
			w.WriteHeader(403)
			return
		}
		var opts struct{ Preconditions metadata }
		if json.NewDecoder(q.Body).Decode(&opts) != nil || opts.Preconditions.UID != "binding" || opts.Preconditions.Version != "7" {
			w.WriteHeader(409)
			return
		}
		f.deletes++
		f.bs = []binding{}
		w.WriteHeader(200)
	default:
		http.Error(w, "unexpected request", 400)
	}
}

type rig struct {
	f     *fixture
	c     *controller
	clock time.Time
	t     *testing.T
}

func setup(t *testing.T) *rig {
	t.Helper()
	r, d, n := example()
	f := &fixture{r: r, d: d, bs: []binding{}}
	s := httptest.NewTLSServer(f)
	t.Cleanup(s.Close)
	path := t.TempDir() + "/token"
	if err := os.WriteFile(path, []byte("fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	z := &rig{f: f, clock: n, t: t}
	z.c = &controller{&API{s.URL, path, s.Client()}, &metrics{}, func() time.Time { return z.clock }}
	return z
}
func (z *rig) step(phase string, fail bool) {
	z.t.Helper()
	err := z.c.sync(context.Background())
	z.c.stats.finished(z.clock, err)
	if (err != nil) != fail {
		z.t.Fatalf("unexpected error %v", err)
	}
	z.f.mu.Lock()
	defer z.f.mu.Unlock()
	if phase != "" && z.f.r.Status.Phase != phase {
		z.t.Fatalf("want %s got %+v", phase, z.f.r.Status)
	}
}
func (z *rig) change(fn func(*fixture)) { z.f.mu.Lock(); defer z.f.mu.Unlock(); fn(z.f) }
func TestLifecycleRestartAndRetry(t *testing.T) {
	z := setup(t)
	z.change(func(f *fixture) { f.reviewGone = true })
	z.step("Pending", false)
	z.change(func(f *fixture) { f.reviewGone = false })
	z.step("Provisioning", false)
	z.step("Active", false)
	z.step("Active", false)
	z.change(func(f *fixture) {
		if f.posts != 1 || f.patches != 3 {
			t.Fatal("repeated writes")
		}
		f.denyDelete = true
	})
	z.clock = z.clock.Add(55 * time.Second)
	z.c = &controller{z.c.api, &metrics{}, z.c.now}
	z.step("Revoking", true)
	if z.c.stats.overdue != 1 || z.c.stats.failures != 1 {
		t.Fatal("missing overdue signal")
	}
	z.change(func(f *fixture) { f.denyDelete = false })
	z.step("Revoking", false)
	z.step("Expired", false)
	z.change(func(f *fixture) {
		if f.deletes != 1 || len(f.bs) != 0 {
			t.Fatal("grant still present")
		}
	})
}
func TestStateRepair(t *testing.T) {
	for _, name := range []string{"orphan", "foreign", "drift", "reviewRemoved", "partialList", "changedUID", "missingBinding", "denial"} {
		t.Run(name, func(t *testing.T) {
			z := setup(t)
			if name == "changedUID" {
				z.change(func(f *fixture) { f.staleRead = true })
				z.step("Error", true)
				z.change(func(f *fixture) {
					if f.posts != 0 {
						t.Fatal("stale grant")
					}
				})
				return
			}
			if name == "denial" {
				z.change(func(f *fixture) { f.d.Spec.Verdict = "Denied" })
				z.step("Denied", false)
				z.change(func(f *fixture) {
					if f.posts != 0 {
						t.Fatal("denial granted")
					}
				})
				return
			}
			z.step("Provisioning", false)
			switch name {
			case "orphan":
				z.change(func(f *fixture) { f.reqGone = true })
				z.step("", false)
			case "foreign":
				z.change(func(f *fixture) { f.bs[0].Meta.Labels = nil })
				z.step("Error", true)
			case "drift":
				z.change(func(f *fixture) { f.bs[0].Subjects[0].Name = "unexpected" })
				z.step("Error", true)
			case "reviewRemoved":
				z.change(func(f *fixture) { f.reviewGone = true })
				z.step("Revoking", false)
				z.step("Pending", false)
			case "partialList":
				z.change(func(f *fixture) { f.denyList = true })
				z.step("", true)
			case "missingBinding":
				z.change(func(f *fixture) { f.bs = []binding{} })
				z.step("Provisioning", false)
				z.step("Active", false)
			}
			z.change(func(f *fixture) {
				if (f.deletes == 1) != (name == "orphan" || name == "drift" || name == "reviewRemoved") {
					t.Fatal("bad delete count")
				}
				if (f.posts == 2) != (name == "missingBinding") {
					t.Fatal("bad grant count")
				}
			})
		})
	}
}
func TestRotatingTokenAndErrors(t *testing.T) {
	z := setup(t)
	path := z.c.api.tokenFile
	for _, secret := range []string{"wrong", "", "fixture"} {
		if err := os.WriteFile(path, []byte(secret), 0600); err != nil {
			t.Fatal(err)
		}
		err := z.c.sync(context.Background())
		if (err == nil) != (secret == "fixture") || err != nil && strings.Contains(err.Error(), "sensitive-test-body") {
			t.Fatalf("%v", err)
		}
	}
}
func TestPagination(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("continue") == "next+/=" {
			fmt.Fprint(w, `{"items":[2]}`)
			return
		}
		fmt.Fprint(w, `{"items":[1],"metadata":{"continue":"next+/="}}`)
	}))
	defer s.Close()
	z := setup(t)
	a := &API{s.URL, z.c.api.tokenFile, s.Client()}
	xs, err := list[int](context.Background(), a, requests)
	if err != nil || len(xs) != 2 || xs[1] != 2 {
		t.Fatalf("pages %v, %v", xs, err)
	}
}
func TestHealthAndMetrics(t *testing.T) {
	m := &metrics{}
	h := m.handler()
	get := func(path string, want int) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Fatalf("%s status %d", path, w.Code)
		}
		b, _ := io.ReadAll(w.Result().Body)
		return string(b)
	}
	get("/readyz", 503)
	get("/livez", 200)
	m.finished(time.Now(), nil)
	get("/readyz", 200)
	m.observe(snapshot{phases: map[string]int{"Active": 1}})
	m.action("grant")
	v := get("/metrics", 200)
	if !strings.Contains(v, `kubeguard_requests{namespace="payments",phase="Active"} 1`) || !strings.Contains(v, "kubeguard_grants_total 1") || strings.Contains(v, "alex") {
		t.Fatal(v)
	}
	if path := os.Getenv("KG_TEST_METRICS"); path != "" {
		if err := os.WriteFile(path, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m.finished(time.Now().Add(-time.Minute), nil)
	get("/readyz", 503)
}

func TestStatusConflictDoesNotDuplicateGrant(t *testing.T) {
	z := setup(t)
	z.change(func(f *fixture) { f.bumpVersion = true })
	z.step("", true)
	z.step("Active", false)
	z.change(func(f *fixture) {
		if f.posts != 1 || len(f.bs) != 1 || f.patches != 1 {
			t.Fatal("conflict caused duplicate work")
		}
	})
}
