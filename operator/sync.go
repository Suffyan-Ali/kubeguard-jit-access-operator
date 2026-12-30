package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

type controller struct {
	api   *API
	stats *metrics
	now   func() time.Time
}

func (c *controller) update(ctx context.Context, r request, s status) error {
	if r.Status == s || r.Meta.Deleting != nil {
		return nil
	}
	patch := map[string]any{"metadata": map[string]string{"resourceVersion": r.Meta.Version}, "status": s}
	if err := c.api.call(ctx, "PATCH", requests+"/"+r.Meta.Name+"/status", patch, nil); err != nil {
		return err
	}
	slog.Info("request transition", "namespace", ns, "name", r.Meta.Name, "uid", r.Meta.UID, "subject", r.Spec.Requester, "phase", s.Phase, "detail", s.Detail, "deadline", s.ExpiresAt)
	return nil
}
func (c *controller) remove(ctx context.Context, b binding) error {
	if b.Meta.UID == "" || b.Meta.Version == "" {
		return fmt.Errorf("missing binding precondition")
	}
	opts := map[string]any{"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": map[string]string{"uid": b.Meta.UID, "resourceVersion": b.Meta.Version}}
	if err := c.api.call(ctx, "DELETE", bindings+"/"+b.Meta.Name, opts, nil); err != nil {
		return err
	}
	c.stats.action("revoke")
	slog.Info("delete requested", "binding", b.Meta.Name, "uid", b.Meta.UID)
	return nil
}
func (c *controller) create(ctx context.Context, r request, d decision) error {
	// Recheck both resources immediately before a grant. These are not an atomic transaction.
	var current request
	var review decision
	if err := c.api.call(ctx, "GET", requests+"/"+r.Meta.Name, nil, &current); err != nil {
		return err
	}
	if err := c.api.call(ctx, "GET", decisions+"/"+r.Meta.Name, nil, &review); err != nil {
		return err
	}
	if current.Meta.UID != r.Meta.UID || review.Meta.UID != d.Meta.UID || current.Spec != r.Spec || review.Spec != d.Spec ||
		evaluate(current, review, c.now()).Phase != "Active" {
		return fmt.Errorf("eligibility changed before grant")
	}
	if err := c.api.call(ctx, "POST", bindings, grant(current), nil); err != nil {
		return err
	}
	c.stats.action("grant")
	slog.Info("created binding", "name", r.Meta.Name, "uid", r.Meta.UID, "reviewer", d.Spec.Reviewer, "subject", r.Spec.Requester)
	return nil
}
func (c *controller) sync(ctx context.Context) error {
	rs, err := list[request](ctx, c.api, requests)
	if err != nil {
		return err
	}
	ds, err := list[decision](ctx, c.api, decisions)
	if err != nil {
		return err
	}
	bs, err := list[binding](ctx, c.api, bindings)
	if err != nil {
		return err
	}
	reviews := map[string]decision{}
	for _, d := range ds {
		reviews[d.Meta.Name] = d
	}
	byID := map[string]request{}
	for _, r := range rs {
		byID["kg-"+r.Meta.UID] = r
	}
	existing := map[string]binding{}
	snap := snapshot{phases: map[string]int{}}
	var failures []error
	// Remove obsolete managed grants first. Never adopt or delete a foreign binding.
	for _, b := range bs {
		key := b.Meta.Name
		existing[key] = b
		if b.Meta.Labels[managedBy] != "kubeguard" || !strings.HasPrefix(key, "kg-") || !uidRE.MatchString(strings.TrimPrefix(key, "kg-")) {
			continue
		}
		snap.bindings++
		r, ok := byID[key]
		if ok {
			until := r.deadline().Unix()
			if snap.earliest == 0 || until < snap.earliest {
				snap.earliest = until
			}
			if !c.now().Before(r.deadline()) {
				snap.overdue++
			}
		}
		if !ok || evaluate(r, reviews[r.Meta.Name], c.now()).Phase != "Active" || !b.matches(grant(r)) {
			snap.unexpected++
			if b.Meta.Deleting == nil {
				if err := c.remove(ctx, b); err != nil {
					failures = append(failures, err)
				}
			}
		}
	}
	for _, r := range rs {
		d := reviews[r.Meta.Name]
		state := evaluate(r, d, c.now())
		b, found := existing["kg-"+r.Meta.UID]
		if state.Phase == "Active" {
			switch {
			case found && !b.matches(grant(r)):
				state.Phase, state.Detail, state.Binding = "Error", "BindingConflict", ""
				failures = append(failures, fmt.Errorf("binding conflict for %s", r.Meta.Name))
			case !found:
				if err := c.create(ctx, r, d); err != nil {
					failures = append(failures, err)
					state.Phase, state.Detail, state.Binding = "Error", "GrantFailed", ""
				} else {
					state.Phase, state.Detail = "Provisioning", "AwaitingObservation"
				}
			}
		} else if found && b.Meta.Labels[managedBy] == "kubeguard" {
			state.Phase, state.Detail = "Revoking", "AwaitingRemoval"
		}
		if d.Spec.UID == r.Meta.UID && d.Spec.Reviewer == "sam" && d.Spec.Verdict == "Approved" && d.Meta.Created != nil && r.Meta.Created != nil && !d.Meta.Created.Before(*r.Meta.Created) {
			snap.waitSum += d.Meta.Created.Sub(*r.Meta.Created).Seconds()
			snap.approved++
		}
		snap.phases[state.Phase]++
		if err := c.update(ctx, r, state); err != nil {
			failures = append(failures, err)
		}
	}
	c.stats.observe(snap)
	return errors.Join(failures...)
}

func (c *controller) run(ctx context.Context) {
	for ctx.Err() == nil {
		err := c.sync(ctx)
		c.stats.finished(c.now(), err)
		if err != nil {
			slog.Error("reconciliation failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
