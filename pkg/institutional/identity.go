package institutional

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"time"
)

var (
	ErrUnauthenticated              = errors.New("institutional service identity is not authenticated")
	ErrCertificateRevoked           = errors.New("institutional client certificate is revoked")
	ErrCertificateStatusUnavailable = errors.New("institutional client certificate status is unavailable")
)

// ServiceIdentity is sealed: callers can inspect its fields through getters
// but cannot construct an authenticated identity outside this package.
type ServiceIdentity struct {
	participantID     string
	serviceID         string
	trustDomain       string
	certificateSHA256 string
	notAfter          time.Time
}

func (i ServiceIdentity) ParticipantID() string     { return i.participantID }
func (i ServiceIdentity) ServiceID() string         { return i.serviceID }
func (i ServiceIdentity) TrustDomain() string        { return i.trustDomain }
func (i ServiceIdentity) CertificateSHA256() string { return i.certificateSHA256 }
func (i ServiceIdentity) NotAfter() time.Time       { return i.notAfter }

// CertificateRevocationChecker must consult the institution's current CRL,
// OCSP, or equivalent revocation source. A nil checker is rejected.
type CertificateRevocationChecker interface {
	CheckCertificate(context.Context, *x509.Certificate) (bool, error)
}

type TLSIdentityProfile struct {
	TrustDomain string
	Revocation  CertificateRevocationChecker
	Now         func() time.Time
}

// AuthenticateTLSClient maps an already completed, chain-verified mutual TLS
// handshake to a narrowly scoped SPIFFE-style service identity. The TLS server
// must independently require and verify client certificates using its
// institution-approved ClientCAs and ClientAuth policy.
func AuthenticateTLSClient(ctx context.Context, state tls.ConnectionState, profile TLSIdentityProfile) (ServiceIdentity, error) {
	if ctx == nil || profile.Revocation == nil || !validTrustDomain(profile.TrustDomain) {
		return ServiceIdentity{}, ErrUnauthenticated
	}
	if err := ctx.Err(); err != nil {
		return ServiceIdentity{}, err
	}
	if !state.HandshakeComplete || len(state.PeerCertificates) == 0 || len(state.VerifiedChains) == 0 {
		return ServiceIdentity{}, ErrUnauthenticated
	}
	leaf := state.PeerCertificates[0]
	if leaf == nil || len(state.VerifiedChains[0]) == 0 || state.VerifiedChains[0][0] == nil ||
		!equalBytes(leaf.Raw, state.VerifiedChains[0][0].Raw) {
		return ServiceIdentity{}, ErrUnauthenticated
	}
	now := time.Now()
	if profile.Now != nil {
		now = profile.Now()
	}
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) || !allowsClientAuth(leaf) {
		return ServiceIdentity{}, ErrUnauthenticated
	}
	participant, service, err := parseServiceURI(leaf, profile.TrustDomain)
	if err != nil {
		return ServiceIdentity{}, err
	}
	revoked, err := profile.Revocation.CheckCertificate(ctx, leaf)
	if err != nil {
		return ServiceIdentity{}, ErrCertificateStatusUnavailable
	}
	if revoked {
		return ServiceIdentity{}, ErrCertificateRevoked
	}
	if err := ctx.Err(); err != nil {
		return ServiceIdentity{}, err
	}
	fingerprint := sha256.Sum256(leaf.Raw)
	return ServiceIdentity{
		participantID:     participant,
		serviceID:         service,
		trustDomain:       profile.TrustDomain,
		certificateSHA256: hex.EncodeToString(fingerprint[:]),
		notAfter:          leaf.NotAfter.UTC(),
	}, nil
}

func parseServiceURI(cert *x509.Certificate, trustDomain string) (string, string, error) {
	if len(cert.URIs) != 1 {
		return "", "", ErrUnauthenticated
	}
	var identity *url.URL
	for _, candidate := range cert.URIs {
		if candidate == nil || candidate.Scheme != "spiffe" || candidate.Host != trustDomain ||
			candidate.User != nil || candidate.RawQuery != "" || candidate.Fragment != "" || candidate.Opaque != "" {
			continue
		}
		if identity != nil {
			return "", "", ErrUnauthenticated
		}
		identity = candidate
	}
	if identity == nil {
		return "", "", ErrUnauthenticated
	}
	parts := strings.Split(strings.Trim(identity.Path, "/"), "/")
	if len(parts) != 4 || parts[0] != "participants" || parts[2] != "services" ||
		!validToken(parts[1], 64) || !validToken(parts[3], 64) {
		return "", "", ErrUnauthenticated
	}
	return parts[1], parts[3], nil
}

func validTrustDomain(value string) bool {
	if value == "" || strings.ContainsAny(value, "/:@?#") || value != strings.ToLower(value) {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-') {
			return false
		}
	}
	return true
}

func allowsClientAuth(cert *x509.Certificate) bool {
	if len(cert.ExtKeyUsage) == 0 {
		return true
	}
	for _, usage := range cert.ExtKeyUsage {
		if usage == x509.ExtKeyUsageClientAuth || usage == x509.ExtKeyUsageAny {
			return true
		}
	}
	return false
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := range a {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}
