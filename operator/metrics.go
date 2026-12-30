package main

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

type snapshot struct {
	phases                                  map[string]int
	bindings, overdue, unexpected, approved int
	earliest                                int64
	waitSum                                 float64
}
type metrics struct {
	mu sync.Mutex
	snapshot
	last                              int64
	grants, revokes, failures, cycles uint64
}

func (m *metrics) action(what string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if what == "grant" {
		m.grants++
	} else {
		m.revokes++
	}
}
func (m *metrics) observe(s snapshot) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.snapshot = s
}
func (m *metrics) finished(t time.Time, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cycles++
	if err == nil {
		m.last = t.Unix()
	} else {
		m.failures++
	}
}
func (m *metrics) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		last := m.last
		m.mu.Unlock()
		if time.Now().Unix()-last > 30 {
			http.Error(w, "no recent successful reconciliation", 503)
			return
		}
		fmt.Fprintln(w, "ready")
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		s, ts, gr, rv, fl, cy := m.snapshot, m.last, m.grants, m.revokes, m.failures, m.cycles
		m.mu.Unlock()
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		fmt.Fprintln(w, "# HELP kubeguard_requests Current requests by observed phase.\n# TYPE kubeguard_requests gauge")
		for _, p := range []string{"Pending", "Provisioning", "Active", "Revoking", "Expired", "Denied", "Rejected", "Error", "Revoked"} {
			fmt.Fprintf(w, "kubeguard_requests{namespace=%q,phase=%q} %d\n", ns, p, s.phases[p])
		}
		write := func(name, help, kind string, value any) {
			fmt.Fprintf(w, "# HELP kubeguard_%s %s\n# TYPE kubeguard_%s %s\nkubeguard_%s %v\n", name, help, name, kind, name, value)
		}
		write("managed_bindings", "Managed bindings in the last observed set.", "gauge", s.bindings)
		write("overdue_bindings", "Observed bindings at or beyond the request deadline.", "gauge", s.overdue)
		write("unexpected_bindings", "Orphaned, invalid or no longer authorized managed bindings.", "gauge", s.unexpected)
		write("earliest_expiry_timestamp_seconds", "Earliest known deadline among observed bindings or zero.", "gauge", s.earliest)
		write("last_success_timestamp_seconds", "Unix time of the last successful reconciliation.", "gauge", ts)
		write("reconciliations_total", "Reconciliation attempts.", "counter", cy)
		write("reconcile_errors_total", "Reconciliation attempts with at least one error.", "counter", fl)
		write("grants_total", "Successful RoleBinding creates.", "counter", gr)
		write("revocations_total", "Successful RoleBinding delete submissions.", "counter", rv)
		write("approval_wait_seconds", "Sum of approval wait times for retained matching approvals.", "gauge", s.waitSum)
		write("approvals", "Number of retained matching approvals.", "gauge", s.approved)
	})
	return mux
}
