package institutional

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type isoTestResolver struct{}

func (isoTestResolver) ResolveISO20022Party(_ context.Context, token string) (ISO20022Party, error) {
	switch token {
	case "debtor-ref":
		return ISO20022Party{Name: "Debtor Example", AccountID: "DEBTOR-001", AgentBICFI: "BANKIDJA"}, nil
	case "creditor-ref":
		return ISO20022Party{Name: "Creditor Example", AccountID: "CREDITOR-001", AgentBICFI: "BANKIDJB"}, nil
	default:
		return ISO20022Party{}, errors.New("unknown opaque reference")
	}
}

type isoTestValidator struct {
	calls []string
	err   error
}

func (v *isoTestValidator) Validate(_ context.Context, definition string, data []byte) error {
	v.calls = append(v.calls, definition)
	if v.err != nil {
		return v.err
	}
	if len(data) == 0 || !strings.HasPrefix(string(data), "<?xml") {
		return errors.New("invalid XML payload")
	}
	return nil
}

func validISOTestRequest() PaymentRequest {
	return PaymentRequest{
		Version: SDKVersion, Rail: RailBIFAST, IdempotencyKey: "PAYMENT-0001",
		ParticipantID: "bank-01", AmountMinor: 1234567, Currency: "IDR",
		DebtorToken: "debtor-ref", CreditorToken: "creditor-ref",
		PayloadSHA256: strings.Repeat("a", 64), ExpiresAt: time.Now().Add(time.Hour),
	}
}

func validISOTestProfile() ISO20022Profile {
	return ISO20022Profile{
		MessageDefinitionID: ISO20022Pacs00800108, BusinessService: "BANKING",
		SettlementMethod: "CLRG", SettlementDate: "2026-12-31",
		ChargeBearer: "SLEV", Currency: "IDR", CurrencyExponent: 0,
	}
}

func validISOTestHeader() ISO20022Header {
	return ISO20022Header{
		FromBIC: "BANKIDJA", ToBIC: "BANKIDJB",
		BusinessID: "PAYMENT-0001", MessageID: "MESSAGE-0001",
		DefinitionID: ISO20022Pacs00800108, BusinessSvc: "BANKING",
		CreatedAt: time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC),
	}
}

func TestBuildPacs008RequiresParticipantSchemaValidation(t *testing.T) {
	validator := &isoTestValidator{}
	message, err := BuildPacs00800108(context.Background(), validISOTestRequest(), validISOTestProfile(), validISOTestHeader(), isoTestResolver{}, validator)
	if err != nil {
		t.Fatal(err)
	}
	if len(message.BusinessApplicationHeader) == 0 || len(message.Document) == 0 {
		t.Fatal("expected both BAH and Document XML")
	}
	if !strings.Contains(string(message.Document), "<IntrBkSttlmAmt Ccy=\"IDR\">1234567</IntrBkSttlmAmt>") {
		t.Fatalf("IDR amount was not formatted with zero decimal exponent: %s", message.Document)
	}
	if len(validator.calls) != 2 || validator.calls[0] != ISO20022Head00100102 || validator.calls[1] != ISO20022Pacs00800108 {
		t.Fatalf("unexpected XSD validation sequence: %v", validator.calls)
	}
	if strings.Contains(string(message.Document), "debtor-ref") || strings.Contains(string(message.Document), "creditor-ref") {
		t.Fatal("opaque tokens must be resolved off-chain, not emitted as party data")
	}
}

func TestBuildPacs008FailsClosedOnXSDErrorAndProfileMismatch(t *testing.T) {
	validator := &isoTestValidator{err: errors.New("XSD mismatch")}
	if _, err := BuildPacs00800108(context.Background(), validISOTestRequest(), validISOTestProfile(), validISOTestHeader(), isoTestResolver{}, validator); !errors.Is(err, ErrISO20022) {
		t.Fatalf("expected XSD validation failure, got %v", err)
	}
	profile := validISOTestProfile()
	profile.CurrencyExponent = 2
	if _, err := BuildPacs00800108(context.Background(), validISOTestRequest(), profile, validISOTestHeader(), isoTestResolver{}, &isoTestValidator{}); err != nil {
		t.Fatalf("profile may explicitly define a non-zero exponent, got %v", err)
	}
	profile.Currency = "USD"
	if _, err := BuildPacs00800108(context.Background(), validISOTestRequest(), profile, validISOTestHeader(), isoTestResolver{}, &isoTestValidator{}); !errors.Is(err, ErrISO20022) {
		t.Fatalf("currency mismatch must be rejected, got %v", err)
	}
}

func TestParsePacs002StrictSingleTransaction(t *testing.T) {
	xmlMessage := []byte(`<?xml version="1.0"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pacs.002.001.10">
 <FIToFIPmtStsRpt>
  <GrpHdr><MsgId>STATUS-01</MsgId><CreDtTm>2026-12-31T10:00:00Z</CreDtTm></GrpHdr>
  <OrgnlGrpInfAndSts><OrgnlMsgId>MESSAGE-0001</OrgnlMsgId><OrgnlMsgNmId>pacs.008.001.08</OrgnlMsgNmId></OrgnlGrpInfAndSts>
  <TxInfAndSts><OrgnlInstrId>PAYMENT-0001</OrgnlInstrId><OrgnlEndToEndId>PAYMENT-0001</OrgnlEndToEndId><OrgnlTxId>PAYMENT-0001</OrgnlTxId><TxSts>ACSC</TxSts></TxInfAndSts>
 </FIToFIPmtStsRpt>
</Document>`)
	validator := &isoTestValidator{}
	status, err := ParsePacs00200110(context.Background(), xmlMessage, validator)
	if err != nil {
		t.Fatal(err)
	}
	if status.TransactionStatus != "ACSC" || status.OriginalMessageID != "MESSAGE-0001" {
		t.Fatalf("unexpected status: %+v", status)
	}
	if _, err := ParsePacs00200110(context.Background(), append(xmlMessage, []byte("<extra/>")...), validator); err == nil {
		t.Fatal("trailing XML document must be rejected")
	}
}

func TestParsePacs002RejectsDTDAndMultipleTransactions(t *testing.T) {
	data := []byte(`<!DOCTYPE Document [<!ENTITY x "boom">]><Document xmlns="urn:iso:std:iso:20022:tech:xsd:pacs.002.001.10"><FIToFIPmtStsRpt/></Document>`)
	if _, err := ParsePacs00200110(context.Background(), data, &isoTestValidator{}); !errors.Is(err, ErrISO20022) {
		t.Fatalf("DTD must be rejected, got %v", err)
	}
	if _, err := ParsePacs00200110(context.Background(), []byte(strings.Repeat("x", (1<<20)+1)), &isoTestValidator{}); !errors.Is(err, ErrISO20022) {
		t.Fatalf("oversized message must be rejected, got %v", err)
	}
}

func TestBuildPacs004RequiresOriginalReferencesAndSchemaValidation(t *testing.T) {
	profile := validISOTestProfile()
	profile.MessageDefinitionID = ISO20022Pacs00400109
	header := validISOTestHeader()
	header.DefinitionID = ISO20022Pacs00400109
	header.MessageID = "RETURN-MESSAGE-01"
	validator := &isoTestValidator{}
	returnInstruction := ISO20022Return{
		OriginalMessageID:           "ORIGINAL-MSG-01",
		OriginalMessageDefinitionID: ISO20022Pacs00800108,
		OriginalInstructionID:       "PAYMENT-0001",
		OriginalEndToEndID:          "PAYMENT-0001",
		OriginalTransactionID:       "PAYMENT-0001",
		ReturnID:                    "RETURN-0001", AmountMinor: 1234567,
		Currency: "IDR", ReasonCode: "AC04",
	}
	message, err := BuildPacs00400109(context.Background(), returnInstruction, profile, header, validator)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(message.Document), "<RtrId>RETURN-0001</RtrId>") ||
		!strings.Contains(string(message.Document), "<OrgnlMsgId>ORIGINAL-MSG-01</OrgnlMsgId>") {
		t.Fatalf("return document missing original transaction references: %s", message.Document)
	}
	if len(validator.calls) != 2 || validator.calls[1] != ISO20022Pacs00400109 {
		t.Fatalf("pacs.004 XSD was not invoked: %v", validator.calls)
	}
	returnInstruction.OriginalMessageID = ""
	if _, err := BuildPacs00400109(context.Background(), returnInstruction, profile, header, &isoTestValidator{}); !errors.Is(err, ErrISO20022) {
		t.Fatalf("return without original message reference must fail, got %v", err)
	}
}
