package bankingbridge

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const Pacs00800108 = "pacs.008.001.08"

type ISO20022Profile struct {
	MessageDefinitionID string
	SettlementMethod    string
	SettlementDate      string
	ChargeBearer        string
}

type PaymentParty struct {
	Name       string
	AccountID  string
	AgentBICFI string
}

type PaymentPartyResolver interface {
	ResolvePaymentParty(context.Context, string) (PaymentParty, error)
}

type isoAmount struct {
	Currency string `xml:"Ccy,attr"`
	Value    string `xml:",chardata"`
}

type isoSettlementInfo struct {
	Method string `xml:"SttlmMtd"`
}

type isoGroupHeader struct {
	MessageID             string            `xml:"MsgId"`
	CreationDateTime      string            `xml:"CreDtTm"`
	NumberOfTransactions  string            `xml:"NbOfTxs"`
	SettlementInformation isoSettlementInfo `xml:"SttlmInf"`
}

type isoPaymentID struct {
	InstructionID string `xml:"InstrId"`
	EndToEndID    string `xml:"EndToEndId"`
	TransactionID string `xml:"TxId"`
}

type isoParty struct {
	Name string `xml:"Nm"`
}

type isoOtherID struct {
	ID string `xml:"Id"`
}

type isoAccountID struct {
	Other isoOtherID `xml:"Othr"`
}

type isoAccount struct {
	ID isoAccountID `xml:"Id"`
}

type isoAgentID struct {
	BICFI string `xml:"BICFI"`
}

type isoAgent struct {
	FinancialInstitution isoAgentID `xml:"FinInstnId"`
}

type isoCreditTransfer struct {
	PaymentID                 isoPaymentID `xml:"PmtId"`
	InterbankSettlementAmount isoAmount    `xml:"IntrBkSttlmAmt"`
	InterbankSettlementDate   string       `xml:"IntrBkSttlmDt"`
	ChargeBearer              string       `xml:"ChrgBr"`
	Debtor                    isoParty     `xml:"Dbtr"`
	DebtorAccount             isoAccount   `xml:"DbtrAcct"`
	DebtorAgent               isoAgent     `xml:"DbtrAgt"`
	CreditorAgent             isoAgent     `xml:"CdtrAgt"`
	Creditor                  isoParty     `xml:"Cdtr"`
	CreditorAccount           isoAccount   `xml:"CdtrAcct"`
}

type isoCreditTransferMessage struct {
	GroupHeader     isoGroupHeader      `xml:"GrpHdr"`
	CreditTransfers []isoCreditTransfer `xml:"CdtTrfTxInf"`
}

type isoDocument struct {
	XMLName xml.Name                 `xml:"Document"`
	XMLNS   string                   `xml:"xmlns,attr"`
	Message isoCreditTransferMessage `xml:"FIToFICstmrCdtTrf"`
}

func validateBICFI(value string) bool {
	if len(value) != 8 && len(value) != 11 {
		return false
	}
	for i, r := range value {
		if i < 6 {
			if r < 'A' || r > 'Z' {
				return false
			}
			continue
		}
		if !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func validSettlementMethod(value string) bool {
	switch value {
	case "INDA", "INGA", "COVE", "CLRG":
		return true
	default:
		return false
	}
}

func validChargeBearer(value string) bool {
	switch value {
	case "SLEV", "SHAR", "DEBT", "CRED":
		return true
	default:
		return false
	}
}

// BuildPacs00800108 maps an approved participant-side instruction to the
// ISO 20022 FI-to-FI customer credit transfer message. Party details are
// resolved off-chain and must never be copied into public-chain metadata.
func BuildPacs00800108(ctx context.Context, instruction Instruction, profile ISO20022Profile, resolver PaymentPartyResolver, createdAt time.Time) ([]byte, error) {
	if err := instruction.Validate(); err != nil {
		return nil, err
	}
	if resolver == nil {
		return nil, errors.New("participant-side party resolver is required")
	}
	if profile.MessageDefinitionID != Pacs00800108 {
		return nil, fmt.Errorf("unsupported participant message definition %q", profile.MessageDefinitionID)
	}
	if !validSettlementMethod(profile.SettlementMethod) || !validChargeBearer(profile.ChargeBearer) {
		return nil, errors.New("participant settlement method or charge bearer is invalid")
	}
	if _, err := time.Parse("2006-01-02", profile.SettlementDate); err != nil {
		return nil, errors.New("participant settlement date must be an explicit ISO date")
	}
	if len(instruction.IdempotencyKey) > 35 {
		return nil, errors.New("idempotency key exceeds ISO 20022 identifier length")
	}
	debtor, err := resolver.ResolvePaymentParty(ctx, instruction.DebtorToken)
	if err != nil {
		return nil, fmt.Errorf("resolve debtor party: %w", err)
	}
	creditor, err := resolver.ResolvePaymentParty(ctx, instruction.CreditorToken)
	if err != nil {
		return nil, fmt.Errorf("resolve creditor party: %w", err)
	}
	for name, party := range map[string]PaymentParty{"debtor": debtor, "creditor": creditor} {
		if strings.TrimSpace(party.Name) == "" || len(party.Name) > 70 ||
			strings.TrimSpace(party.AccountID) == "" || len(party.AccountID) > 34 ||
			!validateBICFI(party.AgentBICFI) {
			return nil, fmt.Errorf("%s party data does not meet the configured pacs.008 profile", name)
		}
	}
	if createdAt.IsZero() {
		return nil, errors.New("message creation time is required")
	}
	// IDR has zero minor-unit decimal places; amount is an integer Rupiah value.
	document := isoDocument{
		XMLNS: "urn:iso:std:iso:20022:tech:xsd:pacs.008.001.08",
		Message: isoCreditTransferMessage{
			GroupHeader: isoGroupHeader{
				MessageID:             instruction.IdempotencyKey,
				CreationDateTime:      createdAt.UTC().Format(time.RFC3339),
				NumberOfTransactions:  "1",
				SettlementInformation: isoSettlementInfo{Method: profile.SettlementMethod},
			},
			CreditTransfers: []isoCreditTransfer{{
				PaymentID: isoPaymentID{
					InstructionID: instruction.IdempotencyKey,
					EndToEndID:    instruction.IdempotencyKey,
					TransactionID: instruction.IdempotencyKey,
				},
				InterbankSettlementAmount: isoAmount{Currency: "IDR", Value: strconv.FormatInt(instruction.AmountMinor, 10)},
				InterbankSettlementDate:   profile.SettlementDate,
				ChargeBearer:              profile.ChargeBearer,
				Debtor:                    isoParty{Name: debtor.Name},
				DebtorAccount:             isoAccount{ID: isoAccountID{Other: isoOtherID{ID: debtor.AccountID}}},
				DebtorAgent:               isoAgent{FinancialInstitution: isoAgentID{BICFI: debtor.AgentBICFI}},
				CreditorAgent:             isoAgent{FinancialInstitution: isoAgentID{BICFI: creditor.AgentBICFI}},
				Creditor:                  isoParty{Name: creditor.Name},
				CreditorAccount:           isoAccount{ID: isoAccountID{Other: isoOtherID{ID: creditor.AccountID}}},
			}},
		},
	}
	body, err := xml.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal pacs.008: %w", err)
	}
	var output bytes.Buffer
	output.WriteString(xml.Header)
	output.Write(body)
	return output.Bytes(), nil
}
