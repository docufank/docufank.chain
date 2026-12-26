package healthsecurity

import (
	"errors"
	"time"
)

var ErrAccessDenied = errors.New("healthsecurity: access denied")

type AccessRequest struct {
	TenantRef    string
	ActorRef     string
	Role         string
	ResourceClass string
	Action       Action
	Purpose      string
	At           time.Time
}

type AccessGrant struct {
	TenantRef     string
	ActorRef      string
	Role          string
	ResourceClass string
	Action        Action
	Purpose       string
	ValidFrom     time.Time
	ValidUntil    time.Time
}

// Authorize evaluates an exact, tenant-scoped grant. It is a policy decision
// helper, not an identity provider or replacement for institutional consent,
// emergency-access governance, or a complete authorization server.
func Authorize(request AccessRequest, grants []AccessGrant) error {
	if !validOpaqueRef(request.TenantRef) || !validOpaqueRef(request.ActorRef) ||
		request.Role == "" || request.ResourceClass == "" || request.Purpose == "" ||
		request.At.IsZero() || !validAction(request.Action) {
		return ErrAccessDenied
	}
	at := request.At.UTC()
	for _, grant := range grants {
		if grant.TenantRef != request.TenantRef ||
			grant.ActorRef != request.ActorRef ||
			grant.Role != request.Role ||
			grant.ResourceClass != request.ResourceClass ||
			grant.Action != request.Action ||
			grant.Purpose != request.Purpose ||
			grant.ValidFrom.IsZero() || grant.ValidUntil.IsZero() {
			continue
		}
		if at.Before(grant.ValidFrom.UTC()) || !at.Before(grant.ValidUntil.UTC()) {
			continue
		}
		return nil
	}
	return ErrAccessDenied
}

func validAction(action Action) bool {
	switch action {
	case ActionRead, ActionExport, ActionUpdate, ActionAdminister:
		return true
	default:
		return false
	}
}
