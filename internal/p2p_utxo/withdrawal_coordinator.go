package p2p_utxo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/docufank/docufank.chain/internal/wallet"
)

var (
	ErrWithdrawalPaused       = errors.New("withdrawals are paused")
	ErrWithdrawalNotFound     = errors.New("withdrawal not found")
	ErrWithdrawalConflict     = errors.New("withdrawal idempotency conflict")
	ErrWithdrawalInvalid      = errors.New("invalid withdrawal request")
	ErrWithdrawalUnauthorized = errors.New("withdrawal approval actor is not eligible")
	ErrWithdrawalDuplicate    = errors.New("actor has already approved this withdrawal")
	ErrWithdrawalNotPending   = errors.New("withdrawal is not pending approval")
	ErrWithdrawalNotReady     = errors.New("withdrawal is not ready for signing")
)

type WithdrawalStatus string

const (
	WithdrawalPending  WithdrawalStatus = "pending_approval"
	WithdrawalApproved WithdrawalStatus = "approved"
	WithdrawalRejected WithdrawalStatus = "rejected"
)

type WithdrawalRequest struct {
	ID             string           `json:"id"`
	IdempotencyKey string           `json:"idempotency_key"`
	NetworkID      string           `json:"network_id"`
	Destination    string           `json:"destination"`
	AmountDUF      int64            `json:"amount_duf"`
	RequestedBy    string           `json:"requested_by"`
	Approvals      []string         `json:"approvals"`
	Status         WithdrawalStatus `json:"status"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

type withdrawalFingerprint struct {
	NetworkID   string `json:"network_id"`
	Destination string `json:"destination"`
	AmountDUF   int64  `json:"amount_duf"`
	RequestedBy string `json:"requested_by"`
}

type WithdrawalCoordinator struct {
	mu                sync.Mutex
	networkID         string
	maxAmountDUF      int64
	requiredApprovals int
	paused            bool
	requests          map[string]WithdrawalRequest
	idempotency       map[string]string
	now               func() time.Time
}

func NewWithdrawalCoordinator(networkID string, maxAmountDUF int64, requiredApprovals int) (*WithdrawalCoordinator, error) {
	if networkID == "" || maxAmountDUF <= 0 || requiredApprovals < 2 {
		return nil, fmt.Errorf("%w: invalid coordinator policy", ErrWithdrawalInvalid)
	}
	return &WithdrawalCoordinator{
		networkID: networkID, maxAmountDUF: maxAmountDUF,
		requiredApprovals: requiredApprovals,
		requests:          make(map[string]WithdrawalRequest),
		idempotency:       make(map[string]string), now: time.Now,
	}, nil
}

func (c *WithdrawalCoordinator) SetPaused(paused bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paused = paused
}

func (c *WithdrawalCoordinator) Paused() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused
}

func (c *WithdrawalCoordinator) Request(idempotencyKey, destination string, amountDUF int64, requestedBy string) (WithdrawalRequest, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused {
		return WithdrawalRequest{}, ErrWithdrawalPaused
	}
	if idempotencyKey == "" || len(idempotencyKey) > 128 || requestedBy == "" || destination == "" ||
		amountDUF <= 0 || amountDUF > c.maxAmountDUF || !wallet.IsValidAddress(destination) {
		return WithdrawalRequest{}, ErrWithdrawalInvalid
	}
	fingerprint, err := json.Marshal(withdrawalFingerprint{
		NetworkID: c.networkID, Destination: destination,
		AmountDUF: amountDUF, RequestedBy: requestedBy,
	})
	if err != nil {
		return WithdrawalRequest{}, err
	}
	sum := sha256.Sum256(fingerprint)
	fingerprintHex := hex.EncodeToString(sum[:])
	if existingID, ok := c.idempotency[idempotencyKey]; ok {
		existing := c.requests[existingID]
		existingFingerprint, _ := json.Marshal(withdrawalFingerprint{
			NetworkID: existing.NetworkID, Destination: existing.Destination,
			AmountDUF: existing.AmountDUF, RequestedBy: existing.RequestedBy,
		})
		existingSum := sha256.Sum256(existingFingerprint)
		if hex.EncodeToString(existingSum[:]) != fingerprintHex {
			return WithdrawalRequest{}, ErrWithdrawalConflict
		}
		return cloneWithdrawal(existing), nil
	}
	now := c.now().UTC()
	idMaterial := append([]byte(idempotencyKey+"\x00"), fingerprint...)
	idSum := sha256.Sum256(idMaterial)
	id := hex.EncodeToString(idSum[:])
	request := WithdrawalRequest{
		ID: id, IdempotencyKey: idempotencyKey, NetworkID: c.networkID,
		Destination: destination, AmountDUF: amountDUF, RequestedBy: requestedBy,
		Approvals: []string{}, Status: WithdrawalPending,
		CreatedAt: now, UpdatedAt: now,
	}
	c.requests[id] = request
	c.idempotency[idempotencyKey] = id
	return cloneWithdrawal(request), nil
}

func (c *WithdrawalCoordinator) Approve(id, actor string) (WithdrawalRequest, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused {
		return WithdrawalRequest{}, ErrWithdrawalPaused
	}
	request, ok := c.requests[id]
	if !ok {
		return WithdrawalRequest{}, ErrWithdrawalNotFound
	}
	if request.Status != WithdrawalPending {
		return WithdrawalRequest{}, ErrWithdrawalNotPending
	}
	if actor == "" || actor == request.RequestedBy {
		return WithdrawalRequest{}, ErrWithdrawalUnauthorized
	}
	for _, approver := range request.Approvals {
		if approver == actor {
			return WithdrawalRequest{}, ErrWithdrawalDuplicate
		}
	}
	request.Approvals = append(request.Approvals, actor)
	if len(request.Approvals) >= c.requiredApprovals {
		request.Status = WithdrawalApproved
	}
	request.UpdatedAt = c.now().UTC()
	c.requests[id] = request
	return cloneWithdrawal(request), nil
}

func (c *WithdrawalCoordinator) Reject(id, actor string) (WithdrawalRequest, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused {
		return WithdrawalRequest{}, ErrWithdrawalPaused
	}
	request, ok := c.requests[id]
	if !ok {
		return WithdrawalRequest{}, ErrWithdrawalNotFound
	}
	if request.Status != WithdrawalPending {
		return WithdrawalRequest{}, ErrWithdrawalNotPending
	}
	if actor == "" || actor == request.RequestedBy {
		return WithdrawalRequest{}, ErrWithdrawalUnauthorized
	}
	request.Status = WithdrawalRejected
	request.UpdatedAt = c.now().UTC()
	c.requests[id] = request
	return cloneWithdrawal(request), nil
}

func (c *WithdrawalCoordinator) Get(id string) (WithdrawalRequest, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	request, ok := c.requests[id]
	if !ok {
		return WithdrawalRequest{}, false
	}
	return cloneWithdrawal(request), true
}

// ReadyForSigning is a policy gate only. It never signs or broadcasts a
// transaction; a separately audited HSM-backed service is required for that.
func (c *WithdrawalCoordinator) ReadyForSigning(id string) (WithdrawalRequest, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused {
		return WithdrawalRequest{}, ErrWithdrawalPaused
	}
	request, ok := c.requests[id]
	if !ok {
		return WithdrawalRequest{}, ErrWithdrawalNotFound
	}
	if request.Status != WithdrawalApproved || len(request.Approvals) < c.requiredApprovals {
		return WithdrawalRequest{}, ErrWithdrawalNotReady
	}
	return cloneWithdrawal(request), nil
}

func cloneWithdrawal(request WithdrawalRequest) WithdrawalRequest {
	request.Approvals = append([]string(nil), request.Approvals...)
	return request
}
