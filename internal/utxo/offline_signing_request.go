package utxo

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	OfflineSigningFormatVersion = 1
	OfflineSigningNetworkID     = "docufank-utxo-v2-mainnet"
	MaxOfflineSigningRequest    = 1 << 20
	MaxOfflineSigningInputs     = 100
	MaxOfflineSigningOutputs    = 100
)

// PreviousOutputClaim is untrusted metadata supplied with an offline request.
// It is NOT a proof that the referenced output exists or is spendable.
type PreviousOutputClaim struct {
	OutPoint OutPoint `json:"outpoint"`
	Value    int64    `json:"value"`
	Address  string   `json:"address"`
}

// OfflineSigningRequest is a transport envelope for an unsigned V2 transaction.
// Chain context and previous-output claims are informational until authenticated
// against a trusted chain/UTXO view by a future signer implementation.
type OfflineSigningRequest struct {
	FormatVersion uint32                `json:"format_version"`
	NetworkID     string                `json:"network_id"`
	CreatedAt     time.Time             `json:"created_at"`
	ExpiresAt     *time.Time            `json:"expires_at,omitempty"`
	ChainHeight   uint64                `json:"chain_height"`
	ChainTip      string                `json:"chain_tip"`
	Transaction   Transaction           `json:"transaction"`
	Previous      []PreviousOutputClaim `json:"previous_outputs"`
}

// DecodeOfflineSigningRequest strictly decodes and structurally validates a
// bounded request. It does not authenticate chain state or authorize signing.
func DecodeOfflineSigningRequest(data []byte, now time.Time) (OfflineSigningRequest, error) {
	var request OfflineSigningRequest
	if len(data) == 0 || len(data) > MaxOfflineSigningRequest {
		return request, fmt.Errorf("offline signing request size is invalid")
	}

	if err := rejectDuplicateJSONKeys(data); err != nil {
		return request, fmt.Errorf("invalid offline signing JSON: %w", err)
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return request, fmt.Errorf("decode offline signing request: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return request, fmt.Errorf("multiple JSON values are not allowed")
		}
		return request, fmt.Errorf("trailing request data: %w", err)
	}

	if err := request.ValidateStructure(now); err != nil {
		return OfflineSigningRequest{}, err
	}
	return request, nil
}

// ValidateStructure checks only the envelope and transaction's unsigned shape.
// Previous-output claims remain untrusted and must be independently authenticated.
func (r OfflineSigningRequest) ValidateStructure(now time.Time) error {
	if r.FormatVersion != OfflineSigningFormatVersion {
		return fmt.Errorf("unsupported offline signing format version")
	}
	if r.NetworkID != OfflineSigningNetworkID {
		return fmt.Errorf("offline signing network ID mismatch")
	}
	if r.CreatedAt.IsZero() {
		return fmt.Errorf("request creation time is required")
	}
	if r.CreatedAt.After(now.Add(5 * time.Minute)) {
		return fmt.Errorf("request creation time is in the future")
	}
	if r.ExpiresAt != nil && !r.ExpiresAt.After(r.CreatedAt) {
		return fmt.Errorf("request expiry must be after creation time")
	}
	if r.ExpiresAt != nil && !now.Before(*r.ExpiresAt) {
		return fmt.Errorf("offline signing request has expired")
	}
	if len(r.ChainTip) != 64 {
		return fmt.Errorf("chain tip must be a 32-byte hex hash")
	}
	if _, err := hex.DecodeString(r.ChainTip); err != nil {
		return fmt.Errorf("chain tip must be a 32-byte hex hash")
	}

	t := r.Transaction
	if t.Version == 0 || t.Coinbase || t.ExtraNonce != 0 {
		return fmt.Errorf("request must contain a regular non-coinbase transaction")
	}
	if len(t.Inputs) == 0 || len(t.Inputs) > MaxOfflineSigningInputs {
		return fmt.Errorf("transaction input count is outside allowed limits")
	}
	if len(t.Outputs) == 0 || len(t.Outputs) > MaxOfflineSigningOutputs {
		return fmt.Errorf("transaction output count is outside allowed limits")
	}
	if len(r.Previous) != len(t.Inputs) {
		return fmt.Errorf("previous-output claim count does not match input count")
	}

	claims := make(map[OutPoint]PreviousOutputClaim, len(r.Previous))
	for i, claim := range r.Previous {
		if err := claim.OutPoint.Validate(); err != nil {
			return fmt.Errorf("previous-output claim %d: %w", i, err)
		}
		if claim.Value <= 0 {
			return fmt.Errorf("previous-output claim %d has invalid value", i)
		}
		if !validOfflineAddress(claim.Address) {
			return fmt.Errorf("previous-output claim %d has invalid address", i)
		}
		if _, exists := claims[claim.OutPoint]; exists {
			return fmt.Errorf("duplicate previous-output claim")
		}
		claims[claim.OutPoint] = claim
	}

	seen := make(map[OutPoint]bool, len(t.Inputs))
	for i, input := range t.Inputs {
		if err := input.PreviousOutPoint.Validate(); err != nil {
			return fmt.Errorf("transaction input %d: %w", i, err)
		}
		if seen[input.PreviousOutPoint] {
			return fmt.Errorf("duplicate transaction input")
		}
		seen[input.PreviousOutPoint] = true
		if _, exists := claims[input.PreviousOutPoint]; !exists {
			return fmt.Errorf("transaction input %d has no previous-output claim", i)
		}
		if input.PublicKey != "" || input.Signature != "" {
			return fmt.Errorf("offline signing request must not contain existing input signatures")
		}
	}
	for i, output := range t.Outputs {
		if err := output.Validate(); err != nil {
			return fmt.Errorf("transaction output %d: %w", i, err)
		}
	}
	return nil
}

func validOfflineAddress(address string) bool {
	return strings.HasPrefix(address, "df1") && len(address) == 43 && isLowerHex(address[3:])
}

func isLowerHex(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// Digest returns a SHA-256 digest of the deterministic Go JSON encoding.
// This digest detects accidental/request-file changes; it is not a signature
// and does not authenticate the chain context or previous-output claims.
func (r OfflineSigningRequest) Digest() (string, error) {
	data, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}


// rejectDuplicateJSONKeys rejects duplicate object members at every nesting level.
// encoding/json otherwise accepts duplicate keys and silently keeps a later value.
func rejectDuplicateJSONKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := consumeJSONValue(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple JSON values are not allowed")
		}
		return err
	}
	return nil
}

func consumeJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, isDelimiter := token.(json.Delim)
	if !isDelimiter {
		return nil
	}

	switch delimiter {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return fmt.Errorf("object member name is not a string")
			}
			if _, exists := seen[key]; exists {
				return fmt.Errorf("duplicate JSON object member %q", key)
			}
			seen[key] = struct{}{}
			if err := consumeJSONValue(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim('}') {
			return fmt.Errorf("malformed JSON object")
		}
	case '[':
		for decoder.More() {
			if err := consumeJSONValue(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim(']') {
			return fmt.Errorf("malformed JSON array")
		}
	default:
		return fmt.Errorf("unexpected JSON delimiter")
	}
	return nil
}
