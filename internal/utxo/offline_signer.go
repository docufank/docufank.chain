package utxo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/wallet"
)

const (
	OfflineSignedFormatVersion  uint32 = 1
	MaxOfflineSignedTransaction        = 1 << 20
)

// OfflineSigningApproval attests to the exact request digest and signed
// transaction. It is an off-chain envelope signature and does not alter V2 consensus.
type OfflineSigningApproval struct {
	InputIndex uint32 `json:"input_index"`
	PublicKey  string `json:"public_key"`
	Signature  string `json:"signature"`
}

// OfflineSignedTransaction carries only a signed public transaction and
// per-input approval attestations. It never contains wallet material.
type OfflineSignedTransaction struct {
	FormatVersion uint32                   `json:"format_version"`
	NetworkID     string                   `json:"network_id"`
	RequestDigest string                   `json:"request_digest"`
	SignedAt      time.Time                `json:"signed_at"`
	Transaction   Transaction              `json:"transaction"`
	Approvals     []OfflineSigningApproval `json:"approvals"`
}

// SignOfflineSigningRequest signs only inputs owned by accounts in the
// unlocked encrypted wallet. The caller must obtain explicit human approval
// after displaying all transaction outputs and fee.
func SignOfflineSigningRequest(
	request OfflineSigningRequest,
	trustedUTXOs *UTXOSet,
	unlockedWallet *wallet.Wallet,
	now time.Time,
) (OfflineSignedTransaction, OfflineSigningAmounts, error) {
	var result OfflineSignedTransaction
	if unlockedWallet == nil {
		return result, OfflineSigningAmounts{}, errors.New("unlocked wallet is required")
	}
	amounts, err := ValidateOfflineSigningRequestAgainstUTXO(request, trustedUTXOs, now)
	if err != nil {
		return result, OfflineSigningAmounts{}, err
	}
	if now.Before(request.CreatedAt) {
		return result, OfflineSigningAmounts{}, errors.New("cannot sign a request before its creation time")
	}
	digest, err := request.Digest()
	if err != nil {
		return result, OfflineSigningAmounts{}, fmt.Errorf("calculate request digest: %w", err)
	}

	transaction := request.Transaction
	// The transaction contains slices. Copy them before signing so this function
	// cannot mutate the caller's unsigned request or invalidate its digest.
	transaction.Inputs = append([]TxInput(nil), request.Transaction.Inputs...)
	transaction.Outputs = append([]TxOutput(nil), request.Transaction.Outputs...)
	for index, input := range transaction.Inputs {
		previous, exists := trustedUTXOs.Get(input.PreviousOutPoint)
		if !exists {
			return result, OfflineSigningAmounts{}, fmt.Errorf("input %d is no longer unspent", index)
		}
		account, ok := unlockedWallet.ByAddress(previous.Address)
		if !ok {
			return result, OfflineSigningAmounts{}, fmt.Errorf("input %d is not controlled by an account in the unlocked wallet", index)
		}
		if account.Private == "" || account.Public == "" ||
			wallet.AddressFromPublic(account.Public) != previous.Address {
			return result, OfflineSigningAmounts{}, fmt.Errorf("input %d wallet account integrity check failed", index)
		}

		// Bind the input to the public key stored in the selected wallet account.
		// Also derive the public key from the private key and reject inconsistent
		// wallet records before any signature is produced.
		keyPair, err := crypto.KeyPairFromPrivate(account.Private)
		if err != nil {
			return result, OfflineSigningAmounts{}, fmt.Errorf("input %d wallet private key is invalid: %w", index, err)
		}
		if keyPair.Public != account.Public {
			return result, OfflineSigningAmounts{}, fmt.Errorf("input %d wallet public/private key mismatch", index)
		}
		transaction.Inputs[index].PublicKey = account.Public
		message, err := transaction.SignatureHash(index)
		if err != nil {
			return result, OfflineSigningAmounts{}, fmt.Errorf("create signature hash for input %d: %w", index, err)
		}
		signature, err := crypto.Sign(account.Private, message)
		if err != nil {
			return result, OfflineSigningAmounts{}, fmt.Errorf("sign input %d: %w", index, err)
		}
		if !crypto.Verify(account.Public, message, signature) {
			return result, OfflineSigningAmounts{}, fmt.Errorf("input %d generated signature failed self-verification", index)
		}
		transaction.Inputs[index].Signature = signature
		account.Private = ""
	}

	if _, err := ValidateTransaction(trustedUTXOs, transaction); err != nil {
		return result, OfflineSigningAmounts{}, fmt.Errorf("self-verify signed transaction: %w", err)
	}
	txID, err := transaction.ID()
	if err != nil {
		return result, OfflineSigningAmounts{}, fmt.Errorf("calculate signed transaction ID: %w", err)
	}
	signedAt := now.UTC()
	approvals := make([]OfflineSigningApproval, 0, len(transaction.Inputs))
	for index, input := range transaction.Inputs {
		previous, exists := trustedUTXOs.Get(input.PreviousOutPoint)
		if !exists {
			return result, OfflineSigningAmounts{}, fmt.Errorf("input %d is no longer unspent", index)
		}
		account, ok := unlockedWallet.ByAddress(previous.Address)
		if !ok {
			return result, OfflineSigningAmounts{}, fmt.Errorf("input %d owner disappeared from unlocked wallet", index)
		}
		message := offlineApprovalMessage(OfflineSigningNetworkID, digest, txID, signedAt)
		approvalSignature, err := crypto.Sign(account.Private, message)
		account.Private = ""
		if err != nil {
			return result, OfflineSigningAmounts{}, fmt.Errorf("attest request for input %d: %w", index, err)
		}
		approvals = append(approvals, OfflineSigningApproval{
			InputIndex: uint32(index),
			PublicKey:  input.PublicKey,
			Signature:  approvalSignature,
		})
	}
	return OfflineSignedTransaction{
		FormatVersion: OfflineSignedFormatVersion,
		NetworkID:     OfflineSigningNetworkID,
		RequestDigest: digest,
		SignedAt:      signedAt,
		Transaction:   transaction,
		Approvals:     approvals,
	}, amounts, nil
}

// DecodeOfflineSignedTransaction verifies the signed response against the
// original request and the caller's current independently trusted UTXO view.
// It does not mutate the supplied UTXO set.
func DecodeOfflineSignedTransaction(
	data []byte,
	request OfflineSigningRequest,
	trustedUTXOs *UTXOSet,
	now time.Time,
) (OfflineSignedTransaction, error) {
	var signed OfflineSignedTransaction
	if len(data) == 0 || len(data) > MaxOfflineSignedTransaction {
		return signed, errors.New("offline signed transaction size is invalid")
	}
	if err := request.ValidateStructure(now); err != nil {
		return signed, fmt.Errorf("unsigned request is not valid: %w", err)
	}
	if err := rejectDuplicateJSONKeys(data); err != nil {
		return signed, fmt.Errorf("invalid signed transaction JSON: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&signed); err != nil {
		return signed, fmt.Errorf("decode signed transaction: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return signed, errors.New("multiple signed transaction JSON values are not allowed")
		}
		return signed, fmt.Errorf("trailing signed transaction data: %w", err)
	}
	if signed.FormatVersion != OfflineSignedFormatVersion {
		return signed, errors.New("unsupported signed transaction format")
	}
	if signed.NetworkID != OfflineSigningNetworkID {
		return signed, errors.New("signed transaction network mismatch")
	}
	if signed.SignedAt.IsZero() || signed.SignedAt.Before(request.CreatedAt) || signed.SignedAt.After(now.Add(5*time.Minute)) {
		return signed, errors.New("signed transaction timestamp is invalid")
	}
	digest, err := request.Digest()
	if err != nil {
		return signed, fmt.Errorf("calculate original request digest: %w", err)
	}
	if signed.RequestDigest != digest {
		return signed, errors.New("signed transaction does not match the original request digest")
	}

	unsignedShape := signed.Transaction
	// Inputs are a slice. Copy it before clearing signature fields for the
	// unsigned-shape comparison; otherwise this comparison erases the proofs
	// from signed.Transaction before cryptographic validation below.
	unsignedShape.Inputs = append([]TxInput(nil), signed.Transaction.Inputs...)
	unsignedShape.Outputs = append([]TxOutput(nil), signed.Transaction.Outputs...)
	for i := range unsignedShape.Inputs {
		unsignedShape.Inputs[i].PublicKey = ""
		unsignedShape.Inputs[i].Signature = ""
	}
	if !reflect.DeepEqual(unsignedShape, request.Transaction) {
		return signed, errors.New("signed transaction changed the approved inputs or outputs")
	}
	if trustedUTXOs == nil {
		return signed, errors.New("current trusted UTXO view is required")
	}
	if _, err := ValidateTransaction(trustedUTXOs, signed.Transaction); err != nil {
		return signed, fmt.Errorf("signed transaction validation failed: %w", err)
	}
	if len(signed.Approvals) != len(signed.Transaction.Inputs) {
		return signed, errors.New("signed response must contain one approval attestation per input")
	}
	txID, err := signed.Transaction.ID()
	if err != nil {
		return signed, fmt.Errorf("calculate imported transaction ID: %w", err)
	}
	message := offlineApprovalMessage(signed.NetworkID, signed.RequestDigest, txID, signed.SignedAt)
	for index, input := range signed.Transaction.Inputs {
		approval := signed.Approvals[index]
		if approval.InputIndex != uint32(index) || approval.PublicKey != input.PublicKey {
			return signed, fmt.Errorf("approval %d does not match its transaction input", index)
		}
		if !crypto.Verify(approval.PublicKey, message, approval.Signature) {
			return signed, fmt.Errorf("approval %d does not authenticate the request digest", index)
		}
	}
	return signed, nil
}

// offlineApprovalMessage binds the response attestation to this application,
// network, request digest, transaction ID, and signing time. It is deliberately
// outside the consensus transaction signature hash to preserve V2 compatibility.
func offlineApprovalMessage(networkID, requestDigest, txID string, signedAt time.Time) string {
	return strings.Join([]string{
		"docufank/offline-signed-response/v1",
		networkID,
		requestDigest,
		txID,
		signedAt.UTC().Format(time.RFC3339Nano),
	}, "\n")
}
