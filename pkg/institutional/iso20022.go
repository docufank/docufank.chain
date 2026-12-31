package institutional

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const (
	ISO20022Pacs00800108 = "pacs.008.001.08"
	ISO20022Pacs00200110 = "pacs.002.001.10"
	ISO20022Pacs00400109 = "pacs.004.001.09"
	ISO20022Head00100102 = "head.001.001.02"

	isoPacs008Namespace = "urn:iso:std:iso:20022:tech:xsd:pacs.008.001.08"
	isoPacs002Namespace = "urn:iso:std:iso:20022:tech:xsd:pacs.002.001.10"
	isoPacs004Namespace = "urn:iso:std:iso:20022:tech:xsd:pacs.004.001.09"
	isoHeadNamespace    = "urn:iso:std:iso:20022:tech:xsd:head.001.001.02"
)

var ErrISO20022 = errors.New("ISO 20022 message validation failed")

type ISO20022Profile struct {
	MessageDefinitionID string
	BusinessService     string
	SettlementMethod    string
	SettlementDate      string
	ChargeBearer        string
	Currency            string
	CurrencyExponent    int
}

type ISO20022Party struct {
	Name       string
	AccountID  string
	AgentBICFI string
}

type ISO20022PartyResolver interface {
	ResolveISO20022Party(context.Context, string) (ISO20022Party, error)
}

// ISO20022SchemaValidator must validate against the exact participant-approved
// XSD set and profile. This SDK intentionally does not claim XSD conformance
// without a concrete, version-pinned validator implementation.
type ISO20022SchemaValidator interface {
	Validate(context.Context, string, []byte) error
}

type ISO20022Header struct {
	FromBIC      string
	ToBIC        string
	BusinessID   string
	MessageID    string
	DefinitionID string
	BusinessSvc  string
	CreatedAt    time.Time
}

type isoHeaderParty struct {
	FinancialInstitution struct {
		FinancialInstitutionID struct {
			BICFI string `xml:"BICFI"`
		} `xml:"FinInstnId"`
	} `xml:"Fr>FIId"`
}

type isoHeader struct {
	XMLName xml.Name `xml:"AppHdr"`
	XMLNS   string   `xml:"xmlns,attr"`
	From    struct {
		FI struct {
			ID struct {
				BICFI string `xml:"BICFI"`
			} `xml:"FinInstnId"`
		} `xml:"FIId"`
	} `xml:"Fr"`
	To struct {
		FI struct {
			ID struct {
				BICFI string `xml:"BICFI"`
			} `xml:"FinInstnId"`
		} `xml:"FIId"`
	} `xml:"To"`
	BusinessID  string `xml:"BizMsgIdr"`
	MessageID   string `xml:"MsgDefIdr"`
	BusinessSvc string `xml:"BizSvc,omitempty"`
	CreatedAt   string `xml:"CreDt"`
}

type isoAmount struct {
	Currency string `xml:"Ccy,attr"`
	Value    string `xml:",chardata"`
}

type isoAccount struct {
	ID struct {
		Other struct {
			ID string `xml:"Id"`
		} `xml:"Othr"`
	} `xml:"Id"`
}

type isoAgent struct {
	FinancialInstitution struct {
		BICFI string `xml:"BICFI"`
	} `xml:"FinInstnId"`
}

type isoParty struct {
	Name string `xml:"Nm"`
}

type isoPacs008Transaction struct {
	PaymentID struct {
		InstructionID string `xml:"InstrId"`
		EndToEndID    string `xml:"EndToEndId"`
		TransactionID string `xml:"TxId"`
	} `xml:"PmtId"`
	Amount        isoAmount  `xml:"IntrBkSttlmAmt"`
	SettleDate    string     `xml:"IntrBkSttlmDt"`
	ChargeBearer  string     `xml:"ChrgBr"`
	Debtor        isoParty   `xml:"Dbtr"`
	DebtorAcct    isoAccount `xml:"DbtrAcct"`
	DebtorAgent   isoAgent   `xml:"DbtrAgt"`
	CreditorAgent isoAgent   `xml:"CdtrAgt"`
	Creditor      isoParty   `xml:"Cdtr"`
	CreditorAcct  isoAccount `xml:"CdtrAcct"`
}

type isoPacs008Document struct {
	XMLName  xml.Name `xml:"Document"`
	XMLNS    string   `xml:"xmlns,attr"`
	Transfer struct {
		GroupHeader struct {
			MessageID  string `xml:"MsgId"`
			CreatedAt  string `xml:"CreDtTm"`
			Count      string `xml:"NbOfTxs"`
			Settlement struct {
				Method string `xml:"SttlmMtd"`
			} `xml:"SttlmInf"`
		} `xml:"GrpHdr"`
		Transactions []isoPacs008Transaction `xml:"CdtTrfTxInf"`
	} `xml:"FIToFICstmrCdtTrf"`
}

type ISO20022Message struct {
	BusinessApplicationHeader []byte
	Document                  []byte
}

func validateISOHeader(header ISO20022Header, expectedDefinition string) error {
	if !validBICFI(header.FromBIC) || !validBICFI(header.ToBIC) ||
		!validToken(header.BusinessID, 35) || !validToken(header.MessageID, 35) ||
		header.DefinitionID != expectedDefinition || header.CreatedAt.IsZero() {
		return fmt.Errorf("%w: invalid business application header", ErrISO20022)
	}
	if header.BusinessSvc != "" && !validToken(header.BusinessSvc, 35) {
		return fmt.Errorf("%w: invalid business service", ErrISO20022)
	}
	return nil
}

func validBICFI(value string) bool {
	if len(value) != 8 && len(value) != 11 {
		return false
	}
	for i, r := range value {
		if i < 6 {
			if r < 'A' || r > 'Z' {
				return false
			}
		} else if !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func validISOProfile(profile ISO20022Profile, definition string) error {
	if profile.MessageDefinitionID != definition || !validToken(profile.Currency, 3) ||
		profile.CurrencyExponent < 0 || profile.CurrencyExponent > 4 ||
		!validSettlementMethod(profile.SettlementMethod) ||
		!validChargeBearer(profile.ChargeBearer) {
		return fmt.Errorf("%w: invalid participant profile", ErrISO20022)
	}
	if len(profile.Currency) != 3 {
		return fmt.Errorf("%w: invalid currency", ErrISO20022)
	}
	for _, r := range profile.Currency {
		if r < 'A' || r > 'Z' {
			return fmt.Errorf("%w: currency must be uppercase ISO code", ErrISO20022)
		}
	}
	if _, err := time.Parse("2006-01-02", profile.SettlementDate); err != nil {
		return fmt.Errorf("%w: settlement date must be explicit", ErrISO20022)
	}
	return nil
}

func validSettlementMethod(value string) bool {
	switch value {
	case "INDA", "INGA", "COVE", "CLRG":
		return true
	}
	return false
}

func validChargeBearer(value string) bool {
	switch value {
	case "SLEV", "SHAR", "DEBT", "CRED":
		return true
	}
	return false
}

func formatISOAmount(minor int64, exponent int) string {
	if exponent == 0 {
		return strconv.FormatInt(minor, 10)
	}
	divisor := int64(1)
	for i := 0; i < exponent; i++ {
		divisor *= 10
	}
	whole, fraction := minor/divisor, minor%divisor
	return fmt.Sprintf("%d.%0*d", whole, exponent, fraction)
}

func setAccount(account *isoAccount, id string) {
	account.ID.Other.ID = id
}

func setAgent(agent *isoAgent, bic string) { agent.FinancialInstitution.BICFI = bic }

func buildISOHeader(header ISO20022Header) ([]byte, error) {
	if err := validateISOHeader(header, header.DefinitionID); err != nil {
		return nil, err
	}
	var h isoHeader
	h.XMLNS = isoHeadNamespace
	h.From.FI.ID.BICFI = header.FromBIC
	h.To.FI.ID.BICFI = header.ToBIC
	h.BusinessID, h.MessageID, h.BusinessSvc = header.BusinessID, header.DefinitionID, header.BusinessSvc
	h.CreatedAt = header.CreatedAt.UTC().Format(time.RFC3339Nano)
	return marshalISO(h)
}

func marshalISO(value any) ([]byte, error) {
	body, err := xml.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("%w: XML encode: %v", ErrISO20022, err)
	}
	return append([]byte(xml.Header), body...), nil
}

// BuildPacs00800108 returns the BAH and Document as separate ISO 20022 XML
// payloads. Account/name data is resolved off-chain and never placed on-chain.
func BuildPacs00800108(ctx context.Context, request PaymentRequest, profile ISO20022Profile, header ISO20022Header, resolver ISO20022PartyResolver, validator ISO20022SchemaValidator) (ISO20022Message, error) {
	if ctx == nil || resolver == nil || validator == nil {
		return ISO20022Message{}, fmt.Errorf("%w: context, resolver and participant XSD validator are required", ErrISO20022)
	}
	if err := request.validateFields(); err != nil {
		return ISO20022Message{}, err
	}
	if request.Currency != profile.Currency || request.AmountMinor <= 0 {
		return ISO20022Message{}, ErrISO20022
	}
	if err := validISOProfile(profile, ISO20022Pacs00800108); err != nil {
		return ISO20022Message{}, err
	}
	if err := validateISOHeader(header, ISO20022Pacs00800108); err != nil {
		return ISO20022Message{}, err
	}
	if header.BusinessID != request.IdempotencyKey || header.FromBIC == header.ToBIC || header.BusinessSvc != profile.BusinessService {
		return ISO20022Message{}, fmt.Errorf("%w: BAH identity does not match payment instruction", ErrISO20022)
	}
	debtor, err := resolver.ResolveISO20022Party(ctx, request.DebtorToken)
	if err != nil {
		return ISO20022Message{}, fmt.Errorf("%w: debtor party resolution: %v", ErrISO20022, err)
	}
	creditor, err := resolver.ResolveISO20022Party(ctx, request.CreditorToken)
	if err != nil {
		return ISO20022Message{}, fmt.Errorf("%w: creditor party resolution: %v", ErrISO20022, err)
	}
	for label, party := range map[string]ISO20022Party{"debtor": debtor, "creditor": creditor} {
		if strings.TrimSpace(party.Name) == "" || len(party.Name) > 70 ||
			strings.TrimSpace(party.AccountID) == "" || len(party.AccountID) > 34 || !validBICFI(party.AgentBICFI) {
			return ISO20022Message{}, fmt.Errorf("%w: %s party does not match profile constraints", ErrISO20022, label)
		}
	}
	var doc isoPacs008Document
	doc.XMLNS = isoPacs008Namespace
	doc.Transfer.GroupHeader.MessageID = header.MessageID
	doc.Transfer.GroupHeader.CreatedAt = header.CreatedAt.UTC().Format(time.RFC3339Nano)
	doc.Transfer.GroupHeader.Count = "1"
	doc.Transfer.GroupHeader.Settlement.Method = profile.SettlementMethod
	var tx isoPacs008Transaction
	tx.PaymentID.InstructionID, tx.PaymentID.EndToEndID, tx.PaymentID.TransactionID = request.IdempotencyKey, request.IdempotencyKey, request.IdempotencyKey
	tx.Amount = isoAmount{Currency: profile.Currency, Value: formatISOAmount(request.AmountMinor, profile.CurrencyExponent)}
	tx.SettleDate, tx.ChargeBearer = profile.SettlementDate, profile.ChargeBearer
	tx.Debtor.Name, tx.Creditor.Name = debtor.Name, creditor.Name
	setAccount(&tx.DebtorAcct, debtor.AccountID)
	setAccount(&tx.CreditorAcct, creditor.AccountID)
	setAgent(&tx.DebtorAgent, debtor.AgentBICFI)
	setAgent(&tx.CreditorAgent, creditor.AgentBICFI)
	doc.Transfer.Transactions = []isoPacs008Transaction{tx}
	bah, err := buildISOHeader(header)
	if err != nil {
		return ISO20022Message{}, err
	}
	document, err := marshalISO(doc)
	if err != nil {
		return ISO20022Message{}, err
	}
	if err := validator.Validate(ctx, ISO20022Head00100102, bah); err != nil {
		return ISO20022Message{}, fmt.Errorf("%w: BAH XSD: %v", ErrISO20022, err)
	}
	if err := validator.Validate(ctx, ISO20022Pacs00800108, document); err != nil {
		return ISO20022Message{}, fmt.Errorf("%w: pacs.008 XSD: %v", ErrISO20022, err)
	}
	return ISO20022Message{BusinessApplicationHeader: bah, Document: document}, nil
}

type ISO20022Status struct {
	OriginalMessageID           string
	OriginalMessageDefinitionID string
	OriginalInstructionID       string
	OriginalEndToEndID          string
	OriginalTransactionID       string
	TransactionStatus           string
	ReasonCode                  string
}

type isoPacs002Document struct {
	XMLName      xml.Name `xml:"Document"`
	XMLNS        string   `xml:"xmlns,attr"`
	StatusReport struct {
		GroupHeader struct {
			MessageID string `xml:"MsgId"`
			CreatedAt string `xml:"CreDtTm"`
		} `xml:"GrpHdr"`
		OriginalGroup struct {
			MessageID    string `xml:"OrgnlMsgId"`
			DefinitionID string `xml:"OrgnlMsgNmId"`
		} `xml:"OrgnlGrpInfAndSts"`
		Transactions []struct {
			OriginalInstructionID string `xml:"OrgnlInstrId"`
			OriginalEndToEndID    string `xml:"OrgnlEndToEndId"`
			OriginalTransactionID string `xml:"OrgnlTxId"`
			Status                string `xml:"TxSts"`
			Reason                struct {
				Code string `xml:"Cd"`
			} `xml:"StsRsnInf>Rsn"`
		} `xml:"TxInfAndSts"`
	} `xml:"FIToFIPmtStsRpt"`
}

// ParsePacs00200110 accepts a bounded, single-transaction status report. XML
// DTD/directives and trailing documents are rejected; the participant XSD
// validator must enforce the exact published schema/profile before parsing.
func ParsePacs00200110(ctx context.Context, data []byte, validator ISO20022SchemaValidator) (ISO20022Status, error) {
	if ctx == nil || validator == nil || len(data) == 0 || len(data) > 1<<20 {
		return ISO20022Status{}, ErrISO20022
	}
	upperXML := strings.ToUpper(string(data))
	if strings.Contains(upperXML, "<!DOCTYPE") || strings.Contains(upperXML, "<!ENTITY") {
		return ISO20022Status{}, ErrISO20022
	}
	if err := validator.Validate(ctx, ISO20022Pacs00200110, data); err != nil {
		return ISO20022Status{}, fmt.Errorf("%w: pacs.002 XSD: %v", ErrISO20022, err)
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = true
	decoder.Entity = map[string]string{}
	var doc isoPacs002Document
	if err := decoder.Decode(&doc); err != nil {
		return ISO20022Status{}, fmt.Errorf("%w: parse pacs.002: %v", ErrISO20022, err)
	}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ISO20022Status{}, ErrISO20022
		}
		switch token.(type) {
		case xml.Directive, xml.StartElement, xml.EndElement:
			return ISO20022Status{}, ErrISO20022
		case xml.CharData:
			if strings.TrimSpace(string(token.(xml.CharData))) != "" {
				return ISO20022Status{}, ErrISO20022
			}
		}
	}
	if doc.XMLName.Space != isoPacs002Namespace || len(doc.StatusReport.Transactions) != 1 {
		return ISO20022Status{}, ErrISO20022
	}
	tx := doc.StatusReport.Transactions[0]
	switch tx.Status {
	case "ACTC", "ACCP", "ACSP", "ACSC", "ACCC", "RJCT", "PDNG":
	default:
		return ISO20022Status{}, fmt.Errorf("%w: unsupported transaction status", ErrISO20022)
	}
	if !validToken(doc.StatusReport.OriginalGroup.MessageID, 35) ||
		doc.StatusReport.OriginalGroup.DefinitionID == "" ||
		!validToken(tx.OriginalEndToEndID, 35) {
		return ISO20022Status{}, ErrISO20022
	}
	return ISO20022Status{
		OriginalMessageID:           doc.StatusReport.OriginalGroup.MessageID,
		OriginalMessageDefinitionID: doc.StatusReport.OriginalGroup.DefinitionID,
		OriginalInstructionID:       tx.OriginalInstructionID,
		OriginalEndToEndID:          tx.OriginalEndToEndID,
		OriginalTransactionID:       tx.OriginalTransactionID,
		TransactionStatus:           tx.Status,
		ReasonCode:                  tx.Reason.Code,
	}, nil
}

type ISO20022Return struct {
	OriginalMessageID           string
	OriginalMessageDefinitionID string
	OriginalInstructionID       string
	OriginalEndToEndID          string
	OriginalTransactionID       string
	ReturnID                    string
	AmountMinor                 int64
	Currency                    string
	ReasonCode                  string
}

type isoPacs004Transaction struct {
	ReturnID      string `xml:"RtrId"`
	OriginalGroup struct {
		MessageID    string `xml:"OrgnlMsgId"`
		DefinitionID string `xml:"OrgnlMsgNmId"`
	} `xml:"OrgnlGrpInf"`
	OriginalTransaction struct {
		OriginalInstructionID string `xml:"OrgnlInstrId,omitempty"`
		OriginalEndToEndID    string `xml:"OrgnlEndToEndId"`
		OriginalTransactionID string `xml:"OrgnlTxId,omitempty"`
	} `xml:"OrgnlTx"`
	Amount isoAmount `xml:"RtrdIntrBkSttlmAmt"`
	Reason struct {
		Code string `xml:"Rsn>Cd"`
	} `xml:"RtrRsnInf"`
}

type isoPacs004Document struct {
	XMLName xml.Name `xml:"Document"`
	XMLNS   string   `xml:"xmlns,attr"`
	Return  struct {
		GroupHeader struct {
			MessageID string `xml:"MsgId"`
			CreatedAt string `xml:"CreDtTm"`
			Count     string `xml:"NbOfTxs"`
		} `xml:"GrpHdr"`
		Transactions []isoPacs004Transaction `xml:"TxInf"`
	} `xml:"PmtRtr"`
}

// BuildPacs00400109 creates a single-transaction payment return. The caller
// must supply the original bank message references and participant-approved
// return reason; this function never infers a return from a blockchain event.
func BuildPacs00400109(ctx context.Context, paymentReturn ISO20022Return, profile ISO20022Profile, header ISO20022Header, validator ISO20022SchemaValidator) (ISO20022Message, error) {
	if ctx == nil || validator == nil {
		return ISO20022Message{}, fmt.Errorf("%w: context and participant XSD validator are required", ErrISO20022)
	}
	if err := validISOProfile(profile, ISO20022Pacs00400109); err != nil {
		return ISO20022Message{}, err
	}
	if err := validateISOHeader(header, ISO20022Pacs00400109); err != nil {
		return ISO20022Message{}, err
	}
	if header.BusinessSvc != profile.BusinessService {
		return ISO20022Message{}, fmt.Errorf("%w: BAH business service does not match participant profile", ErrISO20022)
	}
	if !validToken(paymentReturn.OriginalMessageID, 35) ||
		!validToken(paymentReturn.OriginalMessageDefinitionID, 35) ||
		!validToken(paymentReturn.OriginalEndToEndID, 35) ||
		!validToken(paymentReturn.ReturnID, 35) ||
		paymentReturn.AmountMinor <= 0 || paymentReturn.Currency != profile.Currency ||
		!validToken(paymentReturn.ReasonCode, 4) {
		return ISO20022Message{}, fmt.Errorf("%w: incomplete original references, amount, currency or return reason", ErrISO20022)
	}
	if paymentReturn.OriginalInstructionID != "" && !validToken(paymentReturn.OriginalInstructionID, 35) {
		return ISO20022Message{}, ErrISO20022
	}
	if paymentReturn.OriginalTransactionID != "" && !validToken(paymentReturn.OriginalTransactionID, 35) {
		return ISO20022Message{}, ErrISO20022
	}
	var doc isoPacs004Document
	doc.XMLNS = isoPacs004Namespace
	doc.Return.GroupHeader.MessageID = header.MessageID
	doc.Return.GroupHeader.CreatedAt = header.CreatedAt.UTC().Format(time.RFC3339Nano)
	doc.Return.GroupHeader.Count = "1"
	var tx isoPacs004Transaction
	tx.ReturnID = paymentReturn.ReturnID
	tx.OriginalGroup.MessageID = paymentReturn.OriginalMessageID
	tx.OriginalGroup.DefinitionID = paymentReturn.OriginalMessageDefinitionID
	tx.OriginalTransaction.OriginalInstructionID = paymentReturn.OriginalInstructionID
	tx.OriginalTransaction.OriginalEndToEndID = paymentReturn.OriginalEndToEndID
	tx.OriginalTransaction.OriginalTransactionID = paymentReturn.OriginalTransactionID
	tx.Amount = isoAmount{Currency: profile.Currency, Value: formatISOAmount(paymentReturn.AmountMinor, profile.CurrencyExponent)}
	tx.Reason.Code = paymentReturn.ReasonCode
	doc.Return.Transactions = append(doc.Return.Transactions, tx)
	bah, err := buildISOHeader(header)
	if err != nil {
		return ISO20022Message{}, err
	}
	document, err := marshalISO(doc)
	if err != nil {
		return ISO20022Message{}, err
	}
	if err := validator.Validate(ctx, ISO20022Head00100102, bah); err != nil {
		return ISO20022Message{}, fmt.Errorf("%w: BAH XSD: %v", ErrISO20022, err)
	}
	if err := validator.Validate(ctx, ISO20022Pacs00400109, document); err != nil {
		return ISO20022Message{}, fmt.Errorf("%w: pacs.004 XSD: %v", ErrISO20022, err)
	}
	return ISO20022Message{BusinessApplicationHeader: bah, Document: document}, nil
}
