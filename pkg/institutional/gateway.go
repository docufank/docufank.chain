package institutional

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	ErrGatewayNotReady       = errors.New("institutional gateway is not ready")
	ErrGatewayIdentityScope  = errors.New("authenticated service identity does not match participant registry")
	ErrGatewayAdapterMissing = errors.New("no sandbox adapter is configured for requested rail")
	ErrGatewayEnvironment    = errors.New("gateway only permits registered sandbox participants")
)

type GatewayIdempotencyStore interface {
	Reserve(IdempotencyRecord) (IdempotencyRecord, bool, error)
	UpdateOutcome(string, string, string, string, Status) (IdempotencyRecord, error)
	Get(string, string) (IdempotencyRecord, error)
}

// InstitutionalGateway composes trust registry, mTLS identity, authorization,
// durable idempotency, per-participant resilience and sandbox rail adapters.
// It deliberately has no production transport.
type InstitutionalGateway struct {
	registry    *ParticipantRegistry
	authorizer  *Authorizer
	idempotency GatewayIdempotencyStore
	resilience  *ResilienceManager
	adapters    map[Rail]RailAdapter
	now         func() time.Time
}

func NewInstitutionalGateway(
	registry *ParticipantRegistry,
	authorizer *Authorizer,
	idempotency GatewayIdempotencyStore,
	resilience *ResilienceManager,
	adapters map[Rail]RailAdapter,
) (*InstitutionalGateway, error) {
	if registry == nil || authorizer == nil || idempotency == nil || resilience == nil || len(adapters) == 0 {
		return nil, ErrGatewayNotReady
	}
	copied := make(map[Rail]RailAdapter, len(adapters))
	for rail, adapter := range adapters {
		if adapter == nil || adapter.Rail() != rail || adapter.Environment() != EnvironmentSandbox {
			return nil, ErrGatewayEnvironment
		}
		if rail != RailBIFAST && rail != RailBIRTGS && rail != RailOther {
			return nil, ErrGatewayAdapterMissing
		}
		copied[rail] = adapter
	}
	return &InstitutionalGateway{
		registry: registry, authorizer: authorizer, idempotency: idempotency,
		resilience: resilience, adapters: copied, now: time.Now,
	}, nil
}

func (g *InstitutionalGateway) authorize(
	ctx context.Context,
	identity ServiceIdentity,
	request PaymentRequest,
	action Action,
) (RailAdapter, error) {
	if g == nil || g.registry == nil || g.authorizer == nil || ctx == nil {
		return nil, ErrGatewayNotReady
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var record ParticipantRecord
	var err error
	if action == ActionPaymentStatusRead || action == ActionReconciliationRead {
		record, err = g.registry.AuthorizeRail(request.ParticipantID, request.Rail, ParticipantSandbox)
	} else {
		record, err = g.registry.Authorize(request.ParticipantID, request.Rail, request.Currency, ParticipantSandbox)
	}
	if err != nil {
		return nil, err
	}
	if identity.participantID != request.ParticipantID ||
		identity.trustDomain != record.TrustDomain ||
		!identity.notAfter.After(g.now()) ||
		!containsString(record.CertificateSHA256, identity.certificateSHA256) {
		return nil, ErrGatewayIdentityScope
	}
	adapter := g.adapters[request.Rail]
	if adapter == nil {
		return nil, ErrGatewayAdapterMissing
	}
	if adapter.Environment() != EnvironmentSandbox {
		return nil, ErrGatewayEnvironment
	}
	if err := g.authorizer.Authorize(ctx, identity, request.Rail, action, request.IdempotencyKey); err != nil {
		return nil, err
	}
	return adapter, nil
}

// Submit performs one rail submission at most. Repeated keys are resolved by
// status inquiry; they are never blindly submitted again after an uncertain
// outcome. A local rate-limit/circuit rejection occurs before reservation.
func (g *InstitutionalGateway) Submit(
	ctx context.Context,
	identity ServiceIdentity,
	request PaymentRequest,
	evidence AttestationEvidence,
) (RailSubmission, error) {
	if g == nil || ctx == nil {
		return RailSubmission{}, ErrGatewayNotReady
	}
	if err := request.Validate(g.now()); err != nil {
		return RailSubmission{}, err
	}
	digest, err := request.Digest()
	if err != nil {
		return RailSubmission{}, err
	}
	digestHex := fmt.Sprintf("%x", digest[:])
	existing, getErr := g.idempotency.Get(request.ParticipantID, request.IdempotencyKey)
	if getErr == nil {
		if existing.DigestHex != digestHex || existing.Rail != request.Rail {
			return RailSubmission{}, ErrIdempotencyConflict
		}
		statusAdapter, authErr := g.authorize(ctx, identity, request, ActionPaymentStatusRead)
		if authErr != nil {
			return RailSubmission{}, authErr
		}
		var resolved RailSubmission
		queryErr := g.resilience.Execute(ctx, request.ParticipantID, request.Rail, func(callCtx context.Context) error {
			var resolveErr error
			resolved, resolveErr = g.resolveExisting(callCtx, statusAdapter, existing)
			return resolveErr
		})
		return resolved, queryErr
	}
	if !errors.Is(getErr, ErrIdempotencyNotFound) {
		return RailSubmission{}, getErr
	}
	adapter, err := g.authorize(ctx, identity, request, ActionPaymentSubmit)
	if err != nil {
		return RailSubmission{}, err
	}

	var submission RailSubmission
	var operationErr error
	err = g.resilience.Execute(ctx, request.ParticipantID, request.Rail, func(callCtx context.Context) error {
		record, created, reserveErr := g.idempotency.Reserve(IdempotencyRecord{
			ParticipantID: request.ParticipantID, IdempotencyKey: request.IdempotencyKey,
			DigestHex: digestHex, Rail: request.Rail,
		})
		if reserveErr != nil {
			return reserveErr
		}
		if !created {
			if record.DigestHex != digestHex || record.Rail != request.Rail {
				return ErrIdempotencyConflict
			}
			statusAdapter, authErr := g.authorize(callCtx, identity, request, ActionPaymentStatusRead)
			if authErr != nil {
				return authErr
			}
			var resolveErr error
			submission, resolveErr = g.resolveExisting(callCtx, statusAdapter, record)
			return resolveErr
		}

		// Exactly one external submission attempt. Any error after this point
		// is conservatively treated as an unknown rail outcome.
		submission, operationErr = adapter.Submit(callCtx, request, evidence)
		if operationErr != nil {
			submission = RailSubmission{Rail: request.Rail, Status: StatusUnknown, DigestHex: digestHex}
			_, persistErr := g.idempotency.UpdateOutcome(
				request.ParticipantID, request.IdempotencyKey, digestHex, "", StatusUnknown,
			)
			if persistErr != nil {
				return fmt.Errorf("rail outcome unknown and durable status update failed: %w", persistErr)
			}
			return operationErr
		}
		if submission.DigestHex != digestHex || submission.Rail != request.Rail {
			submission = RailSubmission{Rail: request.Rail, Status: StatusUnknown, DigestHex: digestHex}
			_, persistErr := g.idempotency.UpdateOutcome(
				request.ParticipantID, request.IdempotencyKey, digestHex, "", StatusUnknown,
			)
			if persistErr != nil {
				return persistErr
			}
			return errors.New("rail adapter returned evidence not bound to the submitted payment")
		}
		_, persistErr := g.idempotency.UpdateOutcome(
			request.ParticipantID, request.IdempotencyKey, digestHex,
			submission.Reference, submission.Status,
		)
		if persistErr != nil {
			submission.Status = StatusUnknown
			return fmt.Errorf("rail response received but outcome persistence failed; reconcile before retry: %w", persistErr)
		}
		return nil
	})
	if err != nil {
		if operationErr != nil && submission.Status == StatusUnknown {
			return submission, operationErr
		}
		return submission, err
	}
	return submission, nil
}

func (g *InstitutionalGateway) resolveExisting(
	ctx context.Context,
	adapter RailAdapter,
	record IdempotencyRecord,
) (RailSubmission, error) {
	if record.Status == StatusSettled || record.Status == StatusRejected {
		return RailSubmission{
			Rail: record.Rail, Reference: record.Reference, Status: record.Status, DigestHex: record.DigestHex,
		}, nil
	}
	result, err := adapter.QueryStatus(ctx, StatusQuery{
		ParticipantID:  record.ParticipantID,
		IdempotencyKey: record.IdempotencyKey,
		DigestHex:      record.DigestHex,
	})
	if err != nil {
		return RailSubmission{Rail: record.Rail, Status: StatusUnknown, DigestHex: record.DigestHex}, err
	}
	if result.Rail != record.Rail || result.DigestHex != record.DigestHex {
		return RailSubmission{}, errors.New("status inquiry response does not match reserved payment")
	}
	if _, err := g.idempotency.UpdateOutcome(
		record.ParticipantID, record.IdempotencyKey, record.DigestHex, result.Reference, result.Status,
	); err != nil {
		return RailSubmission{Rail: record.Rail, Status: StatusUnknown, DigestHex: record.DigestHex}, err
	}
	return result, nil
}

// QueryStatus requires a separately authorized read grant and never submits
// or retries a payment.
func (g *InstitutionalGateway) QueryStatus(
	ctx context.Context,
	identity ServiceIdentity,
	participantID, idempotencyKey string,
) (RailSubmission, error) {
	if g == nil || ctx == nil || !validToken(participantID, 64) || !validToken(idempotencyKey, 35) {
		return RailSubmission{}, ErrInvalidStatusQuery
	}
	record, err := g.idempotency.Get(participantID, idempotencyKey)
	if err != nil {
		return RailSubmission{}, err
	}
	request := PaymentRequest{
		Version: SDKVersion, Rail: record.Rail, IdempotencyKey: record.IdempotencyKey,
		ParticipantID: record.ParticipantID, AmountMinor: 1, Currency: "IDR",
		DebtorToken: "status-query", CreditorToken: "status-query",
		PayloadSHA256: record.DigestHex, ExpiresAt: g.now().Add(time.Minute),
	}
	adapter, err := g.authorize(ctx, identity, request, ActionPaymentStatusRead)
	if err != nil {
		return RailSubmission{}, err
	}
	var result RailSubmission
	err = g.resilience.Execute(ctx, participantID, record.Rail, func(callCtx context.Context) error {
		var queryErr error
		result, queryErr = adapter.QueryStatus(callCtx, StatusQuery{
			ParticipantID: participantID, IdempotencyKey: idempotencyKey, DigestHex: record.DigestHex,
		})
		if queryErr != nil {
			return queryErr
		}
		if result.Rail != record.Rail || result.DigestHex != record.DigestHex {
			return errors.New("status inquiry response does not match reserved payment")
		}
		_, queryErr = g.idempotency.UpdateOutcome(
			participantID, idempotencyKey, record.DigestHex, result.Reference, result.Status,
		)
		return queryErr
	})
	return result, err
}
