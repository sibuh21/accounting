package domain

import (
	"testing"
	"time"
)

func TestDefaultNormalBalanceAndContra(t *testing.T) {
	cases := []struct {
		accType  AccountType
		expected NormalBalance
	}{
		{Asset, Debit},
		{Expense, Debit},
		{Liability, Credit},
		{Equity, Credit},
		{Revenue, Credit},
	}
	for _, tc := range cases {
		if got := DefaultNormalBalance(tc.accType); got != tc.expected {
			t.Errorf("DefaultNormalBalance(%s) = %s, want %s", tc.accType, got, tc.expected)
		}
		if IsContraAccount(tc.accType, tc.expected) {
			t.Errorf("IsContraAccount(%s, %s) should be false", tc.accType, tc.expected)
		}
	}

	if !IsContraAccount(Asset, Credit) {
		t.Errorf("Asset with Credit normal balance should be contra account")
	}
	if !IsContraAccount(Equity, Debit) {
		t.Errorf("Equity with Debit normal balance should be contra account")
	}
}

func TestAccountDebitCredit(t *testing.T) {
	cash := NewAccount("1000", "Cash", Asset)
	cash.Debit(100.50)
	cash.Credit(25.25)
	if cash.Balance != 75.25 {
		t.Fatalf("Cash balance = %.2f, want 75.25", cash.Balance)
	}

	ap := NewAccount("2000", "Accounts Payable", Liability)
	ap.Credit(200.00)
	ap.Debit(50.00)
	if ap.Balance != 150.00 {
		t.Fatalf("AP balance = %.2f, want 150.00", ap.Balance)
	}
}

func TestJournalEntryValidate(t *testing.T) {
	now := time.Now()

	t.Run("valid two-line balanced entry", func(t *testing.T) {
		je := NewJournalEntry(now, "Cash sale")
		je.Lines = []EntryLine{
			{AccountCode: "1000", Debit: 150.75},
			{AccountCode: "4000", Credit: 150.75},
		}
		if err := je.Validate(); err != nil {
			t.Fatalf("expected valid entry, got error: %v", err)
		}
		if !je.IsBalanced() {
			t.Fatal("expected IsBalanced() to be true")
		}
	})

	t.Run("rejects single-line entry", func(t *testing.T) {
		je := NewJournalEntry(now, "Single line")
		je.Lines = []EntryLine{
			{AccountCode: "1000", Debit: 100},
		}
		if err := je.Validate(); err == nil {
			t.Fatal("expected error for single-line entry")
		}
	})

	t.Run("rejects unbalanced entry", func(t *testing.T) {
		je := NewJournalEntry(now, "Unbalanced")
		je.Lines = []EntryLine{
			{AccountCode: "1000", Debit: 100.00},
			{AccountCode: "4000", Credit: 99.99},
		}
		if err := je.Validate(); err == nil {
			t.Fatal("expected error for unbalanced entry")
		}
	})

	t.Run("rejects more than 2 decimal places", func(t *testing.T) {
		je := NewJournalEntry(now, "Sub-cent precision")
		je.Lines = []EntryLine{
			{AccountCode: "1000", Debit: 10.004},
			{AccountCode: "4000", Credit: 10.004},
		}
		if err := je.Validate(); err == nil {
			t.Fatal("expected error for >2 decimal places")
		}
	})

	t.Run("rejects both debit and credit on same line", func(t *testing.T) {
		je := NewJournalEntry(now, "Both sides")
		je.Lines = []EntryLine{
			{AccountCode: "1000", Debit: 50, Credit: 50},
			{AccountCode: "4000", Credit: 50},
		}
		if err := je.Validate(); err == nil {
			t.Fatal("expected error for line with both debit and credit")
		}
	})
}
