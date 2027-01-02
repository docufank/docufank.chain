package institutional

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

var (
	ErrReceiptInvalid   = errors.New("invalid settlement receipt")
	ErrReceiptUntrusted = errors.New("settlement receipt signing key is not trusted")
	ErrReceiptSignature = errors.New("settlement receipt signature verification failed")
)

type SettlementReceipt struct {
	ParticipantID  string    `json:"participant_id"`
	Rail           Rail      `json:"rail"`
	IdempotencyKey string    `json:"idempotency_key"`
	DigestHex      string    `json:"digest_sha256"`
	Reference      string    `json:"reference"`
	ReceiptID      string    `json:"receipt_id"`
	AmountMinor    int64     `json:"amount_minor"`
	Currency       string    `json:"currency"`
	SettledAt      time.Time `json:"settled_at"`
	KeyID          string    `json:"key_id"`
	Signature      []byte    `json:"signature"`
}

type ReceiptKeyResolver interface {
	ResolveReceiptKey(participantID, keyID string, at time.Time) (ed25519.PublicKey, bool)
}

type SettlementReceiptVerifier struct {
	keys ReceiptKeyResolver
}

func NewSettlementReceiptVerifier(keys ReceiptKeyResolver) (*SettlementReceiptVerifier, error) {
	if keys == nil {
		return nil, errors.New("receipt key resolver is required")
	}
	return &SettlementReceiptVerifier{keys: keys}, nil
}

func (v *SettlementReceiptVerifier) Verify(receipt SettlementReceipt) error {
	if v == nil || v.keys == nil || !validToken(receipt.ParticipantID, 64) ||
		!validToken(receipt.IdempotencyKey, 35) || !validToken(receipt.Reference, 128) ||
		!validToken(receipt.ReceiptID, 128) || !validToken(receipt.KeyID, 128) ||
		(receipt.Rail != RailBIFAST && receipt.Rail != RailBIRTGS && receipt.Rail != RailOther) ||
		receipt.AmountMinor <= 0 || !validCurrency(receipt.Currency) ||
		receipt.SettledAt.IsZero() || len(receipt.DigestHex) != 64 ||
		len(receipt.Signature) != ed25519.SignatureSize {
		return ErrReceiptInvalid
	}
	if _, err := hex.DecodeString(receipt.DigestHex); err != nil {
		return ErrReceiptInvalid
	}
	key, ok := v.keys.ResolveReceiptKey(receipt.ParticipantID, receipt.KeyID, receipt.SettledAt)
	if !ok || len(key) != ed25519.PublicKeySize {
		return ErrReceiptUntrusted
	}
	digest := receiptDigest(receipt)
	if !ed25519.Verify(key, digest[:], receipt.Signature) {
		return ErrReceiptSignature
	}
	return nil
}

func receiptDigest(receipt SettlementReceipt) [32]byte {
	buf := []byte("DOCUFANK/SETTLEMENT-RECEIPT/V1\x00")
	buf = appendReceiptString(buf, receipt.ParticipantID)
	buf = appendReceiptString(buf, string(receipt.Rail))
	buf = appendReceiptString(buf, receipt.IdempotencyKey)
	buf = appendReceiptString(buf, receipt.DigestHex)
	buf = appendReceiptString(buf, receipt.Reference)
	buf = appendReceiptString(buf, receipt.ReceiptID)
	var amount [8]byte
	binary.BigEndian.PutUint64(amount[:], uint64(receipt.AmountMinor))
	buf = append(buf, amount[:]...)
	buf = appendReceiptString(buf, receipt.Currency)
	var settled [12]byte
	binary.BigEndian.PutUint64(settled[:8], uint64(receipt.SettledAt.UTC().Unix()))
	binary.BigEndian.PutUint32(settled[8:], uint32(receipt.SettledAt.UTC().Nanosecond()))
	buf = append(buf, settled[:]...)
	buf = appendReceiptString(buf, receipt.KeyID)
	return sha256.Sum256(buf)
}

func appendReceiptString(dst []byte, value string) []byte {
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(value)))
	dst = append(dst, n[:]...)
	return append(dst, value...)
}

type ReconciliationMatch struct {
	Record  IdempotencyRecord
	Receipt SettlementReceipt
}

type ReconciliationIssue struct {
	ParticipantID  string
	IdempotencyKey string
	Reason         string
}

type ReconciliationReport struct {
	Matched    []ReconciliationMatch
	Missing    []ReconciliationIssue
	Unexpected []SettlementReceipt
	Mismatched []ReconciliationIssue
}

// ReconcileSettlementReceipts compares reserved local payments against
// authenticated participant receipts. It is read-only: callers must review
// and persist the report through their audited operational workflow.
func ReconcileSettlementReceipts(records []IdempotencyRecord, receipts []SettlementReceipt, verifier *SettlementReceiptVerifier) (ReconciliationReport, error) {
	if verifier == nil {
		return ReconciliationReport{}, errors.New("settlement receipt verifier is required")
	}
	report := ReconciliationReport{}
	expected := make(map[string]IdempotencyRecord, len(records))
	for _, record := range records {
		if err := validateIdempotencyRecord(record); err != nil {
			return ReconciliationReport{}, fmt.Errorf("invalid local payment record: %w", err)
		}
		key := idempotencyMapKey(record.ParticipantID, record.IdempotencyKey)
		if _, exists := expected[key]; exists {
			return ReconciliationReport{}, errors.New("duplicate local idempotency record")
		}
		expected[key] = record
	}
	seen := make(map[string]struct{}, len(receipts))
	for _, receipt := range receipts {
		if err := verifier.Verify(receipt); err != nil {
			return ReconciliationReport{}, err
		}
		key := idempotencyMapKey(receipt.ParticipantID, receipt.IdempotencyKey)
		if _, duplicate := seen[key]; duplicate {
			return ReconciliationReport{}, errors.New("duplicate settlement receipt for idempotency key")
		}
		seen[key] = struct{}{}
		record, ok := expected[key]
		if !ok {
			report.Unexpected = append(report.Unexpected, receipt)
			continue
		}
		if record.Rail != receipt.Rail || record.DigestHex != receipt.DigestHex ||
			record.Reference != "" && record.Reference != receipt.Reference {
			report.Mismatched = append(report.Mismatched, ReconciliationIssue{
				ParticipantID: receipt.ParticipantID, IdempotencyKey: receipt.IdempotencyKey,
				Reason: "rail, digest, or reference does not match local payment",
			})
			delete(expected, key)
			continue
		}
		report.Matched = append(report.Matched, ReconciliationMatch{Record: record, Receipt: receipt})
		delete(expected, key)
	}
	for _, record := range expected {
		report.Missing = append(report.Missing, ReconciliationIssue{
			ParticipantID: record.ParticipantID, IdempotencyKey: record.IdempotencyKey,
			Reason: "no authenticated settlement receipt was supplied",
		})
	}
	return report, nil
}
