package p2p_utxo

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// SetPeerCertificatePolicy restricts TLS peers to an explicit SHA-256
// certificate-fingerprint allowlist and rejects every fingerprint on the
// revocation list. Fingerprints are 64 hexadecimal characters, with or
// without colon separators. Updates are safe while the node is running and
// apply to new TLS handshakes; existing connections should be recycled after
// a policy change.
func (n *Node) SetPeerCertificatePolicy(allowed, revoked []string) error {
	allowSet, err := normalizeFingerprintSet(allowed)
	if err != nil {
		return fmt.Errorf("peer allowlist: %w", err)
	}
	if len(allowSet) == 0 {
		return errors.New("peer certificate allowlist must not be empty")
	}
	revokeSet, err := normalizeFingerprintSet(revoked)
	if err != nil {
		return fmt.Errorf("peer revocation list: %w", err)
	}
	n.peerPolicyMu.Lock()
	n.allowedPeerCerts = allowSet
	n.revokedPeerCerts = revokeSet
	n.peerPolicyMu.Unlock()
	return nil
}

func normalizeFingerprintSet(values []string) (map[string]struct{}, error) {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), ":", ""))
		if len(value) != sha256.Size*2 {
			return nil, fmt.Errorf("invalid SHA-256 fingerprint %q", value)
		}
		if _, err := hex.DecodeString(value); err != nil {
			return nil, fmt.Errorf("invalid SHA-256 fingerprint %q", value)
		}
		result[value] = struct{}{}
	}
	return result, nil
}

func certificateFingerprint(certDER []byte) string {
	sum := sha256.Sum256(certDER)
	return hex.EncodeToString(sum[:])
}

func (n *Node) verifyPeerCertificate(state tls.ConnectionState) error {
	if len(state.PeerCertificates) == 0 {
		return errors.New("TLS peer did not present a certificate")
	}
	fingerprint := certificateFingerprint(state.PeerCertificates[0].Raw)
	n.peerPolicyMu.RLock()
	defer n.peerPolicyMu.RUnlock()
	if _, revoked := n.revokedPeerCerts[fingerprint]; revoked {
		return errors.New("TLS peer certificate has been revoked")
	}
	if len(n.allowedPeerCerts) > 0 {
		if _, allowed := n.allowedPeerCerts[fingerprint]; !allowed {
			// Constant-time comparison is not required for map lookup, but
			// avoid exposing certificate material in error messages.
			_ = subtle.ConstantTimeCompare([]byte(fingerprint), []byte(fingerprint))
			return errors.New("TLS peer certificate is not on the allowlist")
		}
	}
	return nil
}
