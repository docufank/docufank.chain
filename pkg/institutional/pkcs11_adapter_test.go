package institutional

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type pkcs11FakeFactory struct {
	mu      sync.Mutex
	session *pkcs11FakeSession
	openErr error
}

func (f *pkcs11FakeFactory) OpenSession(context.Context) (PKCS11Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.openErr != nil {
		return nil, f.openErr
	}
	return f.session, nil
}

type pkcs11FakeSession struct {
	mu          sync.Mutex
	supported   map[PKCS11Mechanism]bool
	publicKeys  map[string][]byte
	enabled     map[string]bool
	generateErr error
	signErr     error
	healthErr   error
	closed      int
	template    PKCS11KeyTemplate
	signCalls   int
}

func (s *pkcs11FakeSession) Health(context.Context) error { return s.healthErr }
func (s *pkcs11FakeSession) SupportsMechanism(_ context.Context, mechanism PKCS11Mechanism) (bool, error) {
	return s.supported[mechanism], nil
}
func (s *pkcs11FakeSession) GenerateKeyPair(_ context.Context, template PKCS11KeyTemplate) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.template = template
	if s.generateErr != nil {
		return nil, s.generateErr
	}
	if existing, ok := s.publicKeys[template.Label]; ok {
		if template.OperationID == "" {
			return nil, ErrKeyOperationInput
		}
		return append([]byte(nil), existing...), nil
	}
	publicKey := []byte("registered-public-key")
	s.publicKeys[template.Label] = publicKey
	s.enabled[template.Label] = template.SignEnabled
	return append([]byte(nil), publicKey...), nil
}
func (s *pkcs11FakeSession) SetSignEnabled(_ context.Context, label string, _ KeyAlgorithm, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.publicKeys[label]; !ok {
		return ErrKeyNotFound
	}
	s.enabled[label] = enabled
	return nil
}
func (s *pkcs11FakeSession) PublicKey(_ context.Context, label string, _ KeyAlgorithm) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, ok := s.publicKeys[label]
	if !ok {
		return nil, ErrKeyNotFound
	}
	return append([]byte(nil), key...), nil
}
func (s *pkcs11FakeSession) Sign(_ context.Context, label string, _ KeyAlgorithm, mechanism PKCS11Mechanism, message []byte) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.signCalls++
	if s.signErr != nil {
		return nil, s.signErr
	}
	if !s.supported[mechanism] || !s.enabled[label] {
		return nil, ErrKeyNotActive
	}
	if len(message) == 0 {
		return nil, ErrKeyOperationInput
	}
	return []byte("fake-hsm-signature"), nil
}
func (s *pkcs11FakeSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed++
	return nil
}

func newPKCS11TestBackend(t *testing.T, session *pkcs11FakeSession) *PKCS11HSMBackend {
	t.Helper()
	backend, err := NewPKCS11HSMBackend(&pkcs11FakeFactory{session: session}, 2, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return backend
}

func TestPKCS11AdapterGeneratesNonExportableKeyAndSignsOnlyWhenEnabled(t *testing.T) {
	session := &pkcs11FakeSession{
		supported:  map[PKCS11Mechanism]bool{PKCS11MechanismDOCUBIP340: true},
		publicKeys: make(map[string][]byte), enabled: make(map[string]bool),
	}
	backend := newPKCS11TestBackend(t, session)
	generated, err := backend.GenerateKey(context.Background(), HSMGenerateRequest{
		ParticipantID: "bank-01", KeyID: "signing-key-01", Algorithm: KeyAlgorithmBIP340,
		OperationID: "provision-01", Enabled: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if generated.KeyID != "signing-key-01" || string(generated.PublicKey) != "registered-public-key" {
		t.Fatalf("unexpected generated public metadata: %+v", generated)
	}
	if !session.template.Private || !session.template.Sensitive || session.template.Extractable || session.template.SignEnabled {
		t.Fatalf("unsafe HSM key template: %+v", session.template)
	}
	if _, err := backend.Sign(context.Background(), generated.KeyID, KeyAlgorithmBIP340, []byte("digest")); !errors.Is(err, ErrHSMOperation) {
		t.Fatalf("disabled key must not sign: %v", err)
	}
	if err := backend.SetKeyEnabled(context.Background(), generated.KeyID, KeyAlgorithmBIP340, true); err != nil {
		t.Fatal(err)
	}
	signature, err := backend.Sign(context.Background(), generated.KeyID, KeyAlgorithmBIP340, []byte("digest"))
	if err != nil || string(signature) != "fake-hsm-signature" {
		t.Fatalf("HSM signing failed: signature=%q err=%v", signature, err)
	}
	publicKey, err := backend.PublicKey(context.Background(), generated.KeyID, KeyAlgorithmBIP340)
	if err != nil || string(publicKey) != string(generated.PublicKey) {
		t.Fatalf("public-key retrieval failed: %q %v", publicKey, err)
	}
	if session.closed != 5 {
		t.Fatalf("each HSM operation must close its session, got %d closes", session.closed)
	}
}

func TestPKCS11AdapterRejectsUnsupportedExactMechanism(t *testing.T) {
	session := &pkcs11FakeSession{
		supported:  map[PKCS11Mechanism]bool{},
		publicKeys: make(map[string][]byte), enabled: make(map[string]bool),
	}
	backend := newPKCS11TestBackend(t, session)
	_, err := backend.GenerateKey(context.Background(), HSMGenerateRequest{
		ParticipantID: "bank-01", KeyID: "key-01", Algorithm: KeyAlgorithmBIP340, OperationID: "op-01",
	})
	if !errors.Is(err, ErrPKCS11MechanismUnsupported) {
		t.Fatalf("generic/unsupported mechanism must fail closed, got %v", err)
	}
	if len(session.publicKeys) != 0 {
		t.Fatal("unsupported mechanism must not generate a key")
	}
}

func TestPKCS11AdapterBoundsConcurrencyAndRejectsInvalidConfiguration(t *testing.T) {
	if _, err := NewPKCS11HSMBackend(nil, 1, time.Second); !errors.Is(err, ErrKeyOperationInput) {
		t.Fatalf("nil factory must fail: %v", err)
	}
	if _, err := NewPKCS11HSMBackend(&pkcs11FakeFactory{}, 0, time.Second); !errors.Is(err, ErrKeyOperationInput) {
		t.Fatalf("zero concurrency must fail: %v", err)
	}
	if _, err := NewPKCS11HSMBackend(&pkcs11FakeFactory{}, 1, time.Millisecond); !errors.Is(err, ErrKeyOperationInput) {
		t.Fatalf("unbounded/too short timeout must fail: %v", err)
	}
	backend, err := NewPKCS11HSMBackend(&pkcs11FakeFactory{}, 1, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	backend.slots <- struct{}{}
	if err := backend.Health(context.Background()); !errors.Is(err, ErrPKCS11ConcurrencyLimit) {
		t.Fatalf("concurrency saturation must fail boundedly, got %v", err)
	}
}

func TestPKCS11AdapterFailsClosedOnHealthAndSessionErrors(t *testing.T) {
	healthFailure := &pkcs11FakeSession{healthErr: errors.New("vendor detail")}
	backend := newPKCS11TestBackend(t, healthFailure)
	if err := backend.Health(context.Background()); !errors.Is(err, ErrHSMUnavailable) {
		t.Fatalf("health failure must be fail-closed: %v", err)
	}
	openFailure, err := NewPKCS11HSMBackend(&pkcs11FakeFactory{openErr: errors.New("PIN detail")}, 1, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := openFailure.Health(context.Background()); !errors.Is(err, ErrHSMUnavailable) {
		t.Fatalf("session open failure must be sanitized and fail-closed: %v", err)
	}
}
