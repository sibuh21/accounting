package validation

import (
	"accounting/internal/domain"
	"math"
	"testing"
	"time"
)

func TestValidatorPrecisionAndAmounts(t *testing.T) {
	v := NewValidator()

	if err := v.ValidateAmount(123.45, "debit"); err != nil {
		t.Fatalf("expected 123.45 to be valid, got: %v", err)
	}
	if err := v.ValidateAmount(123.456, "debit"); err == nil {
		t.Fatal("expected 123.456 (>2 decimal places) to fail validation")
	}
	if err := v.ValidateAmount(-1.00, "debit"); err == nil {
		t.Fatal("expected negative amount to fail validation")
	}
	if err := v.ValidateAmount(math.NaN(), "debit"); err == nil {
		t.Fatal("expected NaN to fail validation")
	}
}

func TestValidateCreateJournalEntryRequest(t *testing.T) {
	v := NewValidator()

	validReq := domain.CreateJournalEntryRequest{
		Date:        time.Now(),
		Description: "Office rent",
		Lines: []domain.CreateEntryLine{
			{AccountCode: "6100", Debit: 1200.50},
			{AccountCode: "1000", Credit: 1200.50},
		},
	}
	if err := v.ValidateCreateJournalEntryRequest(validReq); err != nil {
		t.Fatalf("expected valid request, got: %v", err)
	}

	singleLineReq := domain.CreateJournalEntryRequest{
		Date:        time.Now(),
		Description: "Invalid single line",
		Lines: []domain.CreateEntryLine{
			{AccountCode: "6100", Debit: 100},
		},
	}
	if err := v.ValidateCreateJournalEntryRequest(singleLineReq); err == nil {
		t.Fatal("expected single-line request to fail")
	}

	unbalancedReq := domain.CreateJournalEntryRequest{
		Date:        time.Now(),
		Description: "Unbalanced",
		Lines: []domain.CreateEntryLine{
			{AccountCode: "6100", Debit: 100.00},
			{AccountCode: "1000", Credit: 99.00},
		},
	}
	if err := v.ValidateCreateJournalEntryRequest(unbalancedReq); err == nil {
		t.Fatal("expected unbalanced request to fail")
	}
}

func TestValidateAccountBalanceContraAssets(t *testing.T) {
	v := NewValidator()

	// Standard debit-normal asset cannot go negative
	if err := v.ValidateAccountBalance(50.00, -100.00, domain.Asset, domain.Debit); err == nil {
		t.Fatal("expected standard Asset account negative balance to fail")
	}

	// Contra-asset (Asset with Credit normal balance, e.g. Accumulated Depreciation)
	// increases positively on credit and is allowed.
	if err := v.ValidateAccountBalance(0.00, 250.00, domain.Asset, domain.Credit); err != nil {
		t.Fatalf("expected contra-asset credit balance to be allowed, got: %v", err)
	}
}
