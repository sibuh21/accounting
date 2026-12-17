package domain

import (
	"fmt"
	"time"
)

type AccountType string
type NormalBalance string

const (
	Asset     AccountType = "Asset"
	Liability AccountType = "Liability"
	Equity    AccountType = "Equity"
	Revenue   AccountType = "Revenue"
	Expense   AccountType = "Expense"
)

const (
	Debit  NormalBalance = "debit"
	Credit NormalBalance = "credit"
)

type Account struct {
	ID            string        `json:"id"`
	Code          string        `json:"code"`
	Name          string        `json:"name"`
	Type          AccountType   `json:"type"`
	NormalBalance NormalBalance `json:"normal_balance"`
	Balance       float64       `json:"balance"`
	ParentID      *string       `json:"parent_id,omitempty"`   // For account hierarchy
	IsActive      bool          `json:"is_active"`             // For soft deletion
	Description   string        `json:"description,omitempty"` // Additional account details
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

// DefaultNormalBalance returns the standard normal balance for an account type.
func DefaultNormalBalance(accountType AccountType) NormalBalance {
	if accountType == Liability || accountType == Equity || accountType == Revenue {
		return Credit
	}
	return Debit
}

// IsContraAccount reports whether an account has the opposite normal balance of its category
// (e.g. Accumulated Depreciation as Asset/credit, or Owner's Drawings as Equity/debit).
func IsContraAccount(accountType AccountType, normalBalance NormalBalance) bool {
	return DefaultNormalBalance(accountType) != normalBalance
}

func NewAccount(code, name string, accountType AccountType) *Account {
	return &Account{
		ID:            fmt.Sprintf("acc_%d", time.Now().UnixNano()),
		Code:          code,
		Name:          name,
		Type:          accountType,
		NormalBalance: DefaultNormalBalance(accountType),
		Balance:       0,
		IsActive:      true,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
}

func (a *Account) IsDebit() bool {
	return a.NormalBalance == Debit
}

func (a *Account) Debit(amount float64) {
	if a.IsDebit() {
		a.Balance += amount
	} else {
		a.Balance -= amount
	}
	a.UpdatedAt = time.Now()
}

func (a *Account) Credit(amount float64) {
	if a.IsDebit() {
		a.Balance -= amount
	} else {
		a.Balance += amount
	}
	a.UpdatedAt = time.Now()
}

type CreateAccountRequest struct {
	Code          string        `json:"code" validate:"required,max=20"`
	Name          string        `json:"name" validate:"required,max=100"`
	Type          AccountType   `json:"type" validate:"required"`
	NormalBalance NormalBalance `json:"normal_balance,omitempty"`
	ParentID      *string       `json:"parent_id,omitempty"`
	Description   string        `json:"description,omitempty" validate:"max=500"`
}
