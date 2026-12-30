package main

import (
	"regexp"
	"time"
)

const (
	roleName  = "kg-pod-logs"
	rbacGroup = "rbac.authorization.k8s.io"
	managedBy = "app.kubernetes.io/managed-by"
)

type metadata struct {
	Name      string            `json:"name"`
	Namespace string            `json:"namespace,omitempty"`
	UID       string            `json:"uid,omitempty"`
	Version   string            `json:"resourceVersion,omitempty"`
	Created   *time.Time        `json:"creationTimestamp,omitempty"`
	Deleting  *time.Time        `json:"deletionTimestamp,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
	Owners    []owner           `json:"ownerReferences,omitempty"`
}
type owner struct {
	API  string `json:"apiVersion"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	UID  string `json:"uid"`
}
type requestSpec struct {
	Requester string `json:"requester"`
	Profile   string `json:"accessProfile"`
	TTL       int    `json:"ttlSeconds"`
}
type status struct {
	Phase     string `json:"phase"`
	Detail    string `json:"detail"`
	ExpiresAt string `json:"expiresAt"`
	Binding   string `json:"bindingName"`
}
type request struct {
	Meta   metadata    `json:"metadata"`
	Spec   requestSpec `json:"spec"`
	Status status      `json:"status"`
}
type decisionSpec struct {
	UID      string `json:"requestUID"`
	Reviewer string `json:"reviewer"`
	Verdict  string `json:"verdict"`
}
type decision struct {
	Meta metadata     `json:"metadata"`
	Spec decisionSpec `json:"spec"`
}
type reference struct {
	Group string `json:"apiGroup"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
}
type binding struct {
	APIVersion string      `json:"apiVersion"`
	Kind       string      `json:"kind"`
	Meta       metadata    `json:"metadata"`
	Role       reference   `json:"roleRef"`
	Subjects   []reference `json:"subjects"`
}

var uidRE = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

func (r request) deadline() time.Time {
	if r.Meta.Created == nil {
		return time.Time{}
	}
	return r.Meta.Created.Add(time.Duration(r.Spec.TTL) * time.Second)
}
func grant(r request) binding {
	return binding{"rbac.authorization.k8s.io/v1", "RoleBinding",
		metadata{Name: "kg-" + r.Meta.UID, Namespace: ns, Labels: map[string]string{managedBy: "kubeguard"},
			Owners: []owner{{group, "AccessRequest", r.Meta.Name, r.Meta.UID}}},
		reference{rbacGroup, "Role", roleName}, []reference{{rbacGroup, "User", r.Spec.Requester}}}
}
func (b binding) matches(want binding) bool {
	return b.Meta.Deleting == nil && b.Meta.Namespace == ns && b.Meta.Name == want.Meta.Name && b.Meta.Labels[managedBy] == "kubeguard" &&
		len(b.Meta.Owners) == 1 && b.Meta.Owners[0] == want.Meta.Owners[0] && len(b.Subjects) == 1 && b.Subjects[0] == want.Subjects[0] && b.Role == want.Role
}

// Only this function decides eligibility. The lab deliberately supports one profile
// and two independent identities. The API also enforces those identities on create.
func evaluate(r request, d decision, now time.Time) status {
	out := status{Phase: "Rejected", Detail: "InvalidRequest"}
	if r.Meta.Namespace != ns || r.Meta.Name == "" || !uidRE.MatchString(r.Meta.UID) || r.Meta.Created == nil || r.Meta.Created.After(now) ||
		r.Spec.Requester != "alex" || r.Spec.Profile != "pod-log-reader" || r.Spec.TTL < 30 || r.Spec.TTL > 900 {
		return out
	}
	end := r.deadline()
	out.ExpiresAt = end.UTC().Format(time.RFC3339)
	switch {
	case r.Meta.Deleting != nil:
		out.Phase, out.Detail = "Revoked", "RequestDeleting"
	case !now.Before(end):
		out.Phase, out.Detail = "Expired", "WindowEnded"
	case d.Meta.Name == "":
		out.Phase, out.Detail = "Pending", "AwaitingReview"
	case d.Meta.Namespace != ns || d.Meta.Name != r.Meta.Name || d.Meta.Deleting != nil || d.Spec.UID != r.Meta.UID:
		out.Detail = "InvalidDecision"
	case d.Spec.Reviewer == r.Spec.Requester || d.Spec.Reviewer != "sam":
		out.Detail = "InvalidReviewer"
	case d.Spec.Verdict == "Denied":
		out.Phase, out.Detail = "Denied", "ReviewerDenied"
	case d.Spec.Verdict != "Approved":
		out.Detail = "UnknownVerdict"
	default:
		out.Phase, out.Detail, out.Binding = "Active", "Approved", grant(r).Meta.Name
	}
	return out
}
