package institutional

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"sync"
	"time"
)

var (
	ErrLeaseHeld               = errors.New("high-availability lease is held by another node")
	ErrLeaseLost               = errors.New("high-availability lease is expired or no longer owned")
	ErrFencingTokenRejected    = errors.New("stale fencing token rejected")
	ErrFencedOperationConflict = errors.New("operation identifier is already bound to another payload")
	ErrRecoverySnapshotInvalid = errors.New("coordinated recovery snapshot is invalid")
)

const (
	recoveryBackupVersion     = 1
	maxRecoveryBackupBytes    = 128 << 20
	maxRecoveryComponentBytes = 64 << 20
)

type HALease struct {
	Resource  string    `json:"resource"`
	Owner     string    `json:"owner"`
	Token     uint64    `json:"fencing_token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Production implementations must use a linearizable shared store and issue
// a strictly increasing token for every new lease epoch.
type LeaseCoordinator interface {
	Acquire(context.Context, string, string, time.Duration) (HALease, error)
	Renew(context.Context, HALease, time.Duration) (HALease, error)
	Release(context.Context, HALease) error
	Validate(context.Context, HALease) error
}

// The backend MUST atomically compare the token with its authoritative current
// lease epoch and apply/deduplicate the operation in the same transaction.
type FencedOperationStore interface {
	ApplyFenced(context.Context, HALease, string, []byte) (duplicate bool, err error)
}

type HAController struct {
	leases LeaseCoordinator
	ops    FencedOperationStore
}

func NewHAController(leases LeaseCoordinator, ops FencedOperationStore) (*HAController, error) {
	if leases == nil || ops == nil {
		return nil, errors.New("lease coordinator and fenced operation store are required")
	}
	return &HAController{leases: leases, ops: ops}, nil
}

func (c *HAController) Acquire(ctx context.Context, resource, owner string, ttl time.Duration) (HALease, error) {
	if c == nil || c.leases == nil || ctx == nil || !validToken(resource, 128) ||
		!validToken(owner, 128) || ttl < time.Second || ttl > 5*time.Minute {
		return HALease{}, errors.New("invalid high-availability lease request")
	}
	return c.leases.Acquire(ctx, resource, owner, ttl)
}

func (c *HAController) Renew(ctx context.Context, lease HALease, ttl time.Duration) (HALease, error) {
	if c == nil || c.leases == nil || ctx == nil || ttl < time.Second || ttl > 5*time.Minute {
		return HALease{}, errors.New("invalid high-availability lease renewal")
	}
	return c.leases.Renew(ctx, lease, ttl)
}

func (c *HAController) Release(ctx context.Context, lease HALease) error {
	if c == nil || c.leases == nil || ctx == nil {
		return errors.New("high-availability controller is not initialized")
	}
	return c.leases.Release(ctx, lease)
}

func (c *HAController) Execute(ctx context.Context, lease HALease, operationID string, payload []byte) (bool, error) {
	if c == nil || c.leases == nil || c.ops == nil || ctx == nil ||
		!validToken(operationID, 128) || len(payload) == 0 || len(payload) > 1<<20 {
		return false, errors.New("invalid fenced operation")
	}
	if err := c.leases.Validate(ctx, lease); err != nil {
		return false, err
	}
	return c.ops.ApplyFenced(ctx, lease, operationID, append([]byte(nil), payload...))
}

// MemoryHAStore is a single-process reference implementation for tests and
// local simulations. It is NOT a distributed production coordinator.
type MemoryHAStore struct {
	mu         sync.Mutex
	now        func() time.Time
	leases     map[string]HALease
	epochs     map[string]uint64
	operations map[string][32]byte
}

func NewMemoryHAStore() *MemoryHAStore {
	return &MemoryHAStore{
		now: time.Now, leases: make(map[string]HALease),
		epochs: make(map[string]uint64), operations: make(map[string][32]byte),
	}
}

func (s *MemoryHAStore) Acquire(ctx context.Context, resource, owner string, ttl time.Duration) (HALease, error) {
	if s == nil || ctx == nil || !validToken(resource, 128) || !validToken(owner, 128) ||
		ttl < time.Second || ttl > 5*time.Minute {
		return HALease{}, errors.New("invalid lease acquisition")
	}
	if err := ctx.Err(); err != nil {
		return HALease{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	if current, ok := s.leases[resource]; ok && now.Before(current.ExpiresAt) {
		return HALease{}, ErrLeaseHeld
	}
	if s.epochs[resource] == ^uint64(0) {
		return HALease{}, errors.New("fencing token exhausted")
	}
	s.epochs[resource]++
	lease := HALease{Resource: resource, Owner: owner, Token: s.epochs[resource], ExpiresAt: now.Add(ttl)}
	s.leases[resource] = lease
	return lease, nil
}

func (s *MemoryHAStore) Renew(ctx context.Context, lease HALease, ttl time.Duration) (HALease, error) {
	if s == nil || ctx == nil || ttl < time.Second || ttl > 5*time.Minute {
		return HALease{}, errors.New("invalid lease renewal")
	}
	if err := ctx.Err(); err != nil {
		return HALease{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.leases[lease.Resource]
	now := s.now().UTC()
	if !ok || current.Owner != lease.Owner || current.Token != lease.Token ||
		!now.Before(current.ExpiresAt) || !now.Before(lease.ExpiresAt) {
		return HALease{}, ErrLeaseLost
	}
	current.ExpiresAt = now.Add(ttl)
	s.leases[lease.Resource] = current
	return current, nil
}

func (s *MemoryHAStore) Release(ctx context.Context, lease HALease) error {
	if s == nil || ctx == nil {
		return errors.New("lease store and context are required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.leases[lease.Resource]
	if !ok || current.Owner != lease.Owner || current.Token != lease.Token {
		return ErrLeaseLost
	}
	delete(s.leases, lease.Resource)
	return nil
}

func (s *MemoryHAStore) Validate(ctx context.Context, lease HALease) error {
	if s == nil || ctx == nil {
		return errors.New("lease store and context are required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.leases[lease.Resource]
	now := s.now().UTC()
	if !ok || current.Owner != lease.Owner || current.Token != lease.Token ||
		!now.Before(current.ExpiresAt) || !now.Before(lease.ExpiresAt) {
		return ErrLeaseLost
	}
	return nil
}

func (s *MemoryHAStore) ApplyFenced(ctx context.Context, lease HALease, operationID string, payload []byte) (bool, error) {
	if s == nil || ctx == nil || !validToken(operationID, 128) || len(payload) == 0 {
		return false, errors.New("invalid fenced operation")
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.leases[lease.Resource]
	now := s.now().UTC()
	if !ok || current.Owner != lease.Owner || current.Token != lease.Token ||
		!now.Before(current.ExpiresAt) || !now.Before(lease.ExpiresAt) {
		return false, ErrFencingTokenRejected
	}
	digest := sha256.Sum256(payload)
	key := lease.Resource + "\x00" + operationID
	if previous, exists := s.operations[key]; exists {
		if previous != digest {
			return false, ErrFencedOperationConflict
		}
		return true, nil
	}
	s.operations[key] = digest
	return false, nil
}

type RecoveryComponent interface {
	Name() string
	Snapshot(context.Context) ([]byte, error)
	ValidateSnapshot(context.Context, []byte) error
}

// Quiesce must stop new writes and wait for in-flight writes to drain.
type SnapshotBarrier interface {
	Quiesce(context.Context) (release func(), err error)
}

type recoveryComponentBlob struct {
	Name   string `json:"name"`
	Data   []byte `json:"data"`
	SHA256 string `json:"sha256"`
}

type coordinatedRecoverySnapshot struct {
	Version    int                     `json:"version"`
	CreatedAt  time.Time               `json:"created_at"`
	Components []recoveryComponentBlob `json:"components"`
}

type coordinatedBackupEnvelope struct {
	Version        int    `json:"version"`
	Nonce          []byte `json:"nonce"`
	Ciphertext     []byte `json:"ciphertext"`
	CiphertextHash string `json:"ciphertext_sha256"`
	Signature      []byte `json:"signature"`
}

type AuditLogRecoveryComponent struct {
	ID  string
	Log *AuditLog
}

func (c AuditLogRecoveryComponent) Name() string { return c.ID }

func (c AuditLogRecoveryComponent) Snapshot(ctx context.Context) ([]byte, error) {
	if c.Log == nil || ctx == nil {
		return nil, ErrRecoverySnapshotInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.Log.mu.Lock()
	defer c.Log.mu.Unlock()
	if c.Log.poisoned {
		return nil, ErrAuditLogPoisoned
	}
	file, err := os.Open(c.Log.path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxAuditFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxAuditFileBytes {
		return nil, ErrAuditLogCorrupt
	}
	if _, _, err := verifyAuditBytes(data, c.Log.publicKey); err != nil {
		return nil, err
	}
	return data, nil
}

func (c AuditLogRecoveryComponent) ValidateSnapshot(ctx context.Context, data []byte) error {
	if c.Log == nil || ctx == nil || len(data) == 0 || len(data) > maxAuditFileBytes {
		return ErrRecoverySnapshotInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, _, err := verifyAuditBytes(data, c.Log.publicKey)
	return err
}

type IdempotencyRecoveryComponent struct {
	ID    string
	Store *DurableIdempotencyStore
}

func (c IdempotencyRecoveryComponent) Name() string { return c.ID }

func (c IdempotencyRecoveryComponent) Snapshot(ctx context.Context) ([]byte, error) {
	if c.Store == nil || ctx == nil {
		return nil, ErrRecoverySnapshotInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.Store.mu.Lock()
	defer c.Store.mu.Unlock()
	records := make([]IdempotencyRecord, 0, len(c.Store.records))
	for _, record := range c.Store.records {
		records = append(records, record)
	}
	sortIdempotencyRecords(records)
	checksum, err := snapshotChecksum(records)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(idempotencySnapshot{Version: 1, Records: records, Checksum: checksum})
	if err != nil || len(data) == 0 || len(data) > 32<<20 {
		return nil, ErrRecoverySnapshotInvalid
	}
	return data, nil
}

func (c IdempotencyRecoveryComponent) ValidateSnapshot(ctx context.Context, data []byte) error {
	if c.Store == nil || ctx == nil || len(data) == 0 || len(data) > 32<<20 {
		return ErrRecoverySnapshotInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var snapshot idempotencySnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrRecoverySnapshotInvalid
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return ErrRecoverySnapshotInvalid
	}
	if snapshot.Version != 1 {
		return ErrRecoverySnapshotInvalid
	}
	checksum, err := snapshotChecksum(snapshot.Records)
	if err != nil || checksum != snapshot.Checksum {
		return ErrRecoverySnapshotInvalid
	}
	seen := make(map[string]struct{}, len(snapshot.Records))
	for _, record := range snapshot.Records {
		if err := validateIdempotencyRecord(record); err != nil {
			return err
		}
		key := idempotencyMapKey(record.ParticipantID, record.IdempotencyKey)
		if _, exists := seen[key]; exists {
			return ErrRecoverySnapshotInvalid
		}
		seen[key] = struct{}{}
	}
	return nil
}

type VerifiedRecoverySnapshot struct {
	createdAt  time.Time
	components map[string][]byte
}

func (s *VerifiedRecoverySnapshot) CreatedAt() time.Time {
	if s == nil {
		return time.Time{}
	}
	return s.createdAt
}

func (s *VerifiedRecoverySnapshot) ComponentNames() []string {
	if s == nil {
		return nil
	}
	names := make([]string, 0, len(s.components))
	for name := range s.components {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (s *VerifiedRecoverySnapshot) Component(name string) ([]byte, bool) {
	if s == nil {
		return nil, false
	}
	data, ok := s.components[name]
	return append([]byte(nil), data...), ok
}

func CreateCoordinatedBackup(ctx context.Context, barrier SnapshotBarrier, components []RecoveryComponent, signer AuditSigner, encryptionKey []byte) ([]byte, error) {
	if ctx == nil || barrier == nil || signer == nil || len(encryptionKey) != 32 || len(components) == 0 {
		return nil, ErrRecoverySnapshotInvalid
	}
	publicKey := signer.PublicKey()
	if len(publicKey) != ed25519.PublicKeySize {
		return nil, ErrRecoverySnapshotInvalid
	}
	release, err := barrier.Quiesce(ctx)
	if err != nil {
		return nil, err
	}
	if release == nil {
		return nil, errors.New("snapshot barrier returned no release function")
	}
	defer release()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	ordered := append([]RecoveryComponent(nil), components...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Name() < ordered[j].Name() })
	snapshot := coordinatedRecoverySnapshot{Version: recoveryBackupVersion, CreatedAt: time.Now().UTC()}
	seen := make(map[string]struct{}, len(ordered))
	total := 0
	for _, component := range ordered {
		if component == nil || !validToken(component.Name(), 128) {
			return nil, ErrRecoverySnapshotInvalid
		}
		name := component.Name()
		if _, exists := seen[name]; exists {
			return nil, ErrRecoverySnapshotInvalid
		}
		seen[name] = struct{}{}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := component.Snapshot(ctx)
		if err != nil {
			return nil, fmt.Errorf("snapshot %s: %w", name, err)
		}
		if len(data) == 0 || len(data) > maxRecoveryComponentBytes {
			return nil, ErrRecoverySnapshotInvalid
		}
		total += len(data)
		if total > maxRecoveryBackupBytes {
			return nil, ErrRecoverySnapshotInvalid
		}
		digest := sha256.Sum256(data)
		snapshot.Components = append(snapshot.Components, recoveryComponentBlob{
			Name: name, Data: append([]byte(nil), data...), SHA256: hex.EncodeToString(digest[:]),
		})
	}
	plain, err := json.Marshal(snapshot)
	if err != nil || len(plain) > maxRecoveryBackupBytes {
		return nil, ErrRecoverySnapshotInvalid
	}
	block, err := aes.NewCipher(encryptionKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	ciphertext := aead.Seal(nil, nonce, plain, []byte("DOCUFANK/INSTITUTIONAL/COORDINATED-BACKUP/V1"))
	hash := sha256.Sum256(ciphertext)
	envelope := coordinatedBackupEnvelope{
		Version: recoveryBackupVersion, Nonce: nonce, Ciphertext: ciphertext,
		CiphertextHash: hex.EncodeToString(hash[:]),
	}
	message, err := coordinatedBackupSigningMessage(envelope)
	if err != nil {
		return nil, err
	}
	signature, err := signer.SignAudit(ctx, message)
	if err != nil {
		return nil, err
	}
	if len(signature) != ed25519.SignatureSize || !ed25519.Verify(publicKey, message, signature) {
		return nil, errors.New("backup signer returned an invalid signature")
	}
	envelope.Signature = signature
	encoded, err := json.Marshal(envelope)
	if err != nil || len(encoded) > maxRecoveryBackupBytes {
		return nil, ErrRecoverySnapshotInvalid
	}
	return encoded, nil
}

func VerifyCoordinatedBackup(ctx context.Context, encoded, encryptionKey []byte, publicKey ed25519.PublicKey, components []RecoveryComponent) (*VerifiedRecoverySnapshot, error) {
	if ctx == nil || len(encoded) == 0 || len(encoded) > maxRecoveryBackupBytes ||
		len(encryptionKey) != 32 || len(publicKey) != ed25519.PublicKeySize || len(components) == 0 {
		return nil, ErrRecoverySnapshotInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var envelope coordinatedBackupEnvelope
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return nil, ErrRecoverySnapshotInvalid
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, ErrRecoverySnapshotInvalid
	}
	if envelope.Version != recoveryBackupVersion || len(envelope.Signature) != ed25519.SignatureSize {
		return nil, ErrRecoverySnapshotInvalid
	}
	hash := sha256.Sum256(envelope.Ciphertext)
	if hex.EncodeToString(hash[:]) != envelope.CiphertextHash {
		return nil, ErrRecoverySnapshotInvalid
	}
	message, err := coordinatedBackupSigningMessage(envelope)
	if err != nil || !ed25519.Verify(publicKey, message, envelope.Signature) {
		return nil, ErrRecoverySnapshotInvalid
	}
	block, err := aes.NewCipher(encryptionKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(envelope.Nonce) != aead.NonceSize() {
		return nil, ErrRecoverySnapshotInvalid
	}
	plain, err := aead.Open(nil, envelope.Nonce, envelope.Ciphertext, []byte("DOCUFANK/INSTITUTIONAL/COORDINATED-BACKUP/V1"))
	if err != nil {
		return nil, ErrRecoverySnapshotInvalid
	}
	if len(plain) > maxRecoveryBackupBytes {
		return nil, ErrRecoverySnapshotInvalid
	}
	var snapshot coordinatedRecoverySnapshot
	decoder = json.NewDecoder(bytes.NewReader(plain))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return nil, ErrRecoverySnapshotInvalid
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, ErrRecoverySnapshotInvalid
	}
	if snapshot.Version != recoveryBackupVersion || snapshot.CreatedAt.IsZero() {
		return nil, ErrRecoverySnapshotInvalid
	}

	expected := make(map[string]RecoveryComponent, len(components))
	for _, component := range components {
		if component == nil || !validToken(component.Name(), 128) {
			return nil, ErrRecoverySnapshotInvalid
		}
		if _, exists := expected[component.Name()]; exists {
			return nil, ErrRecoverySnapshotInvalid
		}
		expected[component.Name()] = component
	}
	if len(snapshot.Components) != len(expected) {
		return nil, ErrRecoverySnapshotInvalid
	}
	verified := &VerifiedRecoverySnapshot{createdAt: snapshot.CreatedAt, components: make(map[string][]byte, len(expected))}
	previousName := ""
	for _, blob := range snapshot.Components {
		if blob.Name <= previousName {
			return nil, ErrRecoverySnapshotInvalid
		}
		previousName = blob.Name
		component, ok := expected[blob.Name]
		if !ok || len(blob.Data) == 0 || len(blob.Data) > maxRecoveryComponentBytes {
			return nil, ErrRecoverySnapshotInvalid
		}
		digest := sha256.Sum256(blob.Data)
		if hex.EncodeToString(digest[:]) != blob.SHA256 {
			return nil, ErrRecoverySnapshotInvalid
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := component.ValidateSnapshot(ctx, blob.Data); err != nil {
			return nil, fmt.Errorf("validate recovery component %s: %w", blob.Name, err)
		}
		verified.components[blob.Name] = append([]byte(nil), blob.Data...)
	}
	return verified, nil
}

func coordinatedBackupSigningMessage(envelope coordinatedBackupEnvelope) ([]byte, error) {
	if envelope.Version != recoveryBackupVersion || len(envelope.Nonce) == 0 || len(envelope.Ciphertext) == 0 {
		return nil, ErrRecoverySnapshotInvalid
	}
	hash, err := hex.DecodeString(envelope.CiphertextHash)
	if err != nil || len(hash) != sha256.Size {
		return nil, ErrRecoverySnapshotInvalid
	}
	message := append([]byte("DOCUFANK/INSTITUTIONAL/COORDINATED-BACKUP-SIGNATURE/V1\x00"), byte(envelope.Version))
	message = append(message, envelope.Nonce...)
	message = append(message, hash...)
	return message, nil
}
