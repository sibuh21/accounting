package domain

import (
	"fmt"
	"time"
)

type JournalEntry struct {
	ID          string      `json:"id"`
	Date        time.Time   `json:"date"`
	Description string      `json:"description"`
	Reference   string      `json:"reference,omitempty"`   // External reference number
	Lines       []EntryLine `json:"lines"`
	Status      EntryStatus `json:"status"`                // Draft, Posted, Reversed
	CreatedBy   string      `json:"created_by,omitempty"`  // User who created the entry
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at,omitempty"`
}

type EntryStatus string

const (
	EntryStatusDraft    EntryStatus = "draft"
	EntryStatusPosted   EntryStatus = "posted"
	EntryStatusReversed EntryStatus = "reversed"
)

type EntryLine struct {
	ID          string  `json:"id,omitempty"`
	AccountID   string  `json:"account_id"`
	AccountName string  `json:"account_name"`
	Debit       float64 `json:"debit"`
	Credit      float64 `json:"credit"`
	Description string  `json:"description,omitempty"`    // Line-specific description
	Reference   string  `json:"reference,omitempty"`      // Line-specific reference
}

func (je *JournalEntry) Validate() error {
	if len(je.Lines) == 0 {
		return fmt.Errorf("journal entry must have at least one line")
	}

	var totalDebits, totalCredits float64

	for i, line := range je.Lines {
		if line.Debit < 0 || line.Credit < 0 {
			return fmt.Errorf("line %d: amounts cannot be negative", i+1)
		}
		
		if line.Debit > 0 && line.Credit > 0 {
			return fmt.Errorf("line %d: cannot have both debit and credit amounts", i+1)
		}
		
		if line.Debit == 0 && line.Credit == 0 {
			return fmt.Errorf("line %d: must have either debit or credit amount", i+1)
		}

		if line.AccountID == "" && line.AccountName == "" {
			return fmt.Errorf("line %d: must specify either account_id or account_name", i+1)
		}

		totalDebits += line.Debit
		totalCredits += line.Credit
	}

	// Use a small epsilon for float comparison
	if fmt.Sprintf("%.2f", totalDebits) != fmt.Sprintf("%.2f", totalCredits) {
		return fmt.Errorf("entry not balanced: debits=%.2f, credits=%.2f", totalDebits, totalCredits)
	}

	return nil
}

func (je *JournalEntry) GetTotalDebits() float64 {
	var total float64
	for _, line := range je.Lines {
		total += line.Debit
	}
	return total
}

func (je *JournalEntry) GetTotalCredits() float64 {
	var total float64
	for _, line := range je.Lines {
		total += line.Credit
	}
	return total
}

func (je *JournalEntry) IsBalanced() bool {
	return fmt.Sprintf("%.2f", je.GetTotalDebits()) == fmt.Sprintf("%.2f", je.GetTotalCredits())
}

func NewJournalEntry(date time.Time, description string) *JournalEntry {
	return &JournalEntry{
		ID:          fmt.Sprintf("je_%d", time.Now().UnixNano()),
		Date:        date,
		Description: description,
		Lines:       []EntryLine{},
		Status:      EntryStatusDraft,
		CreatedAt:   time.Now(),
	}
}

type CreateJournalEntryRequest struct {
	Date        time.Time          `json:"date"`
	Description string             `json:"description" validate:"required,max=500"`
	Reference   string             `json:"reference,omitempty" validate:"max=50"`
	Lines       []CreateEntryLine  `json:"lines" validate:"required,min=1,max=100"`
}

type CreateEntryLine struct {
	AccountID   string  `json:"account_id"`
	AccountName string  `json:"account_name"`
	Debit       float64 `json:"debit" validate:"min=0"`
	Credit      float64 `json:"credit" validate:"min=0"`
	Description string  `json:"description,omitempty" validate:"max=200"`
	Reference   string  `json:"reference,omitempty" validate:"max=50"`
}
