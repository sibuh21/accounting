package domain

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type EntryStatus string

const (
	EntryStatusDraft    EntryStatus = "draft"
	EntryStatusPosted   EntryStatus = "posted"
	EntryStatusReversed EntryStatus = "reversed"
)

type EntryType string

const (
	EntryTypeStandard  EntryType = "standard"
	EntryTypeAdjusting EntryType = "adjusting"
	EntryTypeClosing   EntryType = "closing"
	EntryTypeReversing EntryType = "reversing"
)

type JournalEntry struct {
	ID                string      `json:"id"`
	Date              time.Time   `json:"date"`
	Description       string      `json:"description"`
	Reference         string      `json:"reference,omitempty"`
	Lines             []EntryLine `json:"lines"`
	Status            EntryStatus `json:"status"`
	EntryType         EntryType   `json:"entry_type"`
	CreatedBy         string      `json:"created_by,omitempty"`
	ReversedEntryID   *string     `json:"reversed_entry_id,omitempty"`
	ReversedByEntryID *string     `json:"reversed_by_entry_id,omitempty"`
	ReversalReason    string      `json:"reversal_reason,omitempty"`
	PostedAt          *time.Time  `json:"posted_at,omitempty"`
	CreatedAt         time.Time   `json:"created_at"`
	UpdatedAt         time.Time   `json:"updated_at,omitempty"`
}

type EntryLine struct {
	ID          string  `json:"id,omitempty"`
	AccountID   string  `json:"account_id"`
	AccountCode string  `json:"account_code,omitempty"`
	AccountName string  `json:"account_name"`
	Debit       float64 `json:"debit"`
	Credit      float64 `json:"credit"`
	Description string  `json:"description,omitempty"`
	Reference   string  `json:"reference,omitempty"`
}

func (je *JournalEntry) Validate() error {
	if strings.TrimSpace(je.Description) == "" {
		return fmt.Errorf("journal entry description is required")
	}

	if len(je.Lines) < 2 {
		return fmt.Errorf("double-entry journal entry must have at least two lines")
	}

	if je.EntryType != "" && !IsValidEntryType(je.EntryType) {
		return fmt.Errorf("invalid entry_type: %s", je.EntryType)
	}

	var totalDebitCents, totalCreditCents int64

	for i, line := range je.Lines {
		if math.IsNaN(line.Debit) || math.IsInf(line.Debit, 0) || math.IsNaN(line.Credit) || math.IsInf(line.Credit, 0) {
			return fmt.Errorf("line %d: amounts must be valid finite numbers", i+1)
		}

		if line.Debit < 0 || line.Credit < 0 {
			return fmt.Errorf("line %d: amounts cannot be negative", i+1)
		}

		if line.Debit > 0 && line.Credit > 0 {
			return fmt.Errorf("line %d: cannot have both debit and credit amounts", i+1)
		}

		if line.Debit == 0 && line.Credit == 0 {
			return fmt.Errorf("line %d: must have either debit or credit amount", i+1)
		}

		if math.Abs(line.Debit*100-math.Round(line.Debit*100)) > 1e-6 ||
			math.Abs(line.Credit*100-math.Round(line.Credit*100)) > 1e-6 {
			return fmt.Errorf("line %d: amounts cannot have more than 2 decimal places", i+1)
		}

		if strings.TrimSpace(line.AccountID) == "" &&
			strings.TrimSpace(line.AccountCode) == "" &&
			strings.TrimSpace(line.AccountName) == "" {
			return fmt.Errorf("line %d: must specify account_id, account_code, or account_name", i+1)
		}

		totalDebitCents += int64(math.Round(line.Debit * 100))
		totalCreditCents += int64(math.Round(line.Credit * 100))
	}

	if totalDebitCents <= 0 {
		return fmt.Errorf("journal entry total amount must be greater than zero")
	}

	if totalDebitCents != totalCreditCents {
		return fmt.Errorf("entry not balanced: debits=%.2f, credits=%.2f",
			float64(totalDebitCents)/100.0, float64(totalCreditCents)/100.0)
	}

	return nil
}

func IsValidEntryType(et EntryType) bool {
	switch et {
	case EntryTypeStandard, EntryTypeAdjusting, EntryTypeClosing, EntryTypeReversing:
		return true
	default:
		return false
	}
}

func (je *JournalEntry) GetTotalDebits() float64 {
	var totalCents int64
	for _, line := range je.Lines {
		totalCents += int64(math.Round(line.Debit * 100))
	}
	return float64(totalCents) / 100.0
}

func (je *JournalEntry) GetTotalCredits() float64 {
	var totalCents int64
	for _, line := range je.Lines {
		totalCents += int64(math.Round(line.Credit * 100))
	}
	return float64(totalCents) / 100.0
}

func (je *JournalEntry) IsBalanced() bool {
	var debitCents, creditCents int64
	for _, line := range je.Lines {
		debitCents += int64(math.Round(line.Debit * 100))
		creditCents += int64(math.Round(line.Credit * 100))
	}
	return debitCents > 0 && debitCents == creditCents
}

func NewJournalEntry(date time.Time, description string) *JournalEntry {
	return &JournalEntry{
		ID:          fmt.Sprintf("je_%d", time.Now().UnixNano()),
		Date:        date,
		Description: description,
		Lines:       []EntryLine{},
		Status:      EntryStatusDraft,
		EntryType:   EntryTypeStandard,
		CreatedAt:   time.Now(),
	}
}

type CreateJournalEntryRequest struct {
	Date        time.Time         `json:"date"`
	Description string            `json:"description" validate:"required,max=500"`
	Reference   string            `json:"reference,omitempty" validate:"max=50"`
	EntryType   EntryType         `json:"entry_type,omitempty"`
	CreatedBy   string            `json:"created_by,omitempty" validate:"max=100"`
	IsDraft     bool              `json:"is_draft,omitempty"`
	Lines       []CreateEntryLine `json:"lines" validate:"required,min=2,max=100"`
}

type CreateEntryLine struct {
	AccountID   string  `json:"account_id"`
	AccountCode string  `json:"account_code"`
	AccountName string  `json:"account_name"`
	Debit       float64 `json:"debit" validate:"min=0"`
	Credit      float64 `json:"credit" validate:"min=0"`
	Description string  `json:"description,omitempty" validate:"max=200"`
	Reference   string  `json:"reference,omitempty" validate:"max=50"`
}
