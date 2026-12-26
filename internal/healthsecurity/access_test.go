package healthsecurity

import (
	"errors"
	"testing"
	"time"
)

func TestAuthorizeRequiresExactTenantScopedGrant(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	req := AccessRequest{TenantRef:"hospital-a", ActorRef:"actor-pseudo", Role:"clinician", ResourceClass:"medical_record", Action:ActionRead, Purpose:"treatment", At:now}
	grant := AccessGrant{TenantRef:"hospital-a", ActorRef:"actor-pseudo", Role:"clinician", ResourceClass:"medical_record", Action:ActionRead, Purpose:"treatment", ValidFrom:now.Add(-time.Hour), ValidUntil:now.Add(time.Hour)}
	if err := Authorize(req, []AccessGrant{grant}); err != nil { t.Fatal(err) }
	req.TenantRef = "hospital-b"
	if err := Authorize(req, []AccessGrant{grant}); !errors.Is(err, ErrAccessDenied) { t.Fatalf("cross-tenant access should fail: %v", err) }
}

func TestAuthorizeRejectsExpiredGrant(t *testing.T) {
	now := time.Now().UTC()
	req := AccessRequest{TenantRef:"t1", ActorRef:"a1", Role:"auditor", ResourceClass:"audit", Action:ActionRead, Purpose:"compliance", At:now}
	grant := AccessGrant{TenantRef:"t1", ActorRef:"a1", Role:"auditor", ResourceClass:"audit", Action:ActionRead, Purpose:"compliance", ValidFrom:now.Add(-time.Hour), ValidUntil:now}
	if err := Authorize(req, []AccessGrant{grant}); !errors.Is(err, ErrAccessDenied) { t.Fatalf("expired grant should fail: %v", err) }
}
