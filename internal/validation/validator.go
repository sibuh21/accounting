package validation

import (
	"accounting/internal/domain"
	"accounting/internal/errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

// Validator provides validation functionality.
type Validator struct{}

// NewValidator creates a new validator instance.
func NewValidator() *Validator {
	return &Validator{}
}

// ValidateCreateAccountRequest validates account creation request.
func (v *Validator) ValidateCreateAccountRequest(req domain.CreateAccountRequest) error {
	var validationErrors []string

	// Validate code
	if strings.TrimSpace(req.Code) == "" {
		validationErrors = append(validationErrors, "account code is required")
	} else if len(req.Code) > 20 {
		validationErrors = append(validationErrors, "account code must be 20 characters or less")
	} else if !isValidAccountCode(req.Code) {
		validationErrors = append(validationErrors, "account code must contain only alphanumeric characters and hyphens")
	}

	// Validate name
	if strings.TrimSpace(req.Name) == "" {
		validationErrors = append(validationErrors, "account name is required")
	} else if len(req.Name) > 100 {
		validationErrors = append(validationErrors, "account name must be 100 characters or less")
	}

	// Validate type
	if !isValidAccountType(req.Type) {
		validationErrors = append(validationErrors, "invalid account type")
	}

	// Validate optional normal balance override
	if req.NormalBalance != "" && req.NormalBalance != domain.Debit && req.NormalBalance != domain.Credit {
		validationErrors = append(validationErrors, "normal_balance must be 'debit' or 'credit'")
	}

	if len(validationErrors) > 0 {
		return errors.NewAppError(
			errors.ErrCodeValidation,
			"Account validation failed",
		).WithDetail("validation_errors", validationErrors)
	}

	return nil
}

// ValidateCreateJournalEntryRequest validates journal entry creation request.
func (v *Validator) ValidateCreateJournalEntryRequest(req domain.CreateJournalEntryRequest) error {
	var validationErrors []string

	// Validate description
	if strings.TrimSpace(req.Description) == "" {
		validationErrors = append(validationErrors, "description is required")
	} else if len(req.Description) > 500 {
		validationErrors = append(validationErrors, "description must be 500 characters or less")
	}

	// Validate date
	if !req.Date.IsZero() {
		if req.Date.After(time.Now().AddDate(0, 0, 1)) {
			validationErrors = append(validationErrors, "date cannot be in the future")
		}
		if req.Date.Before(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)) {
			validationErrors = append(validationErrors, "date is too far in the past")
		}
	}

	// Validate entry_type if provided
	if req.EntryType != "" && !domain.IsValidEntryType(req.EntryType) {
		validationErrors = append(validationErrors, fmt.Sprintf("invalid entry_type: %s", req.EntryType))
	}

	// Validate lines (double-entry requires at least 2 lines)
	if len(req.Lines) < 2 {
		validationErrors = append(validationErrors, "at least two entry lines are required for double-entry bookkeeping")
	} else if len(req.Lines) > 100 {
		validationErrors = append(validationErrors, "maximum 100 entry lines allowed")
	}

	// Validate each line and compute exact cent totals
	var totalDebitCents, totalCreditCents int64
	for i, line := range req.Lines {
		lineErrors := v.validateEntryLine(line, i)
		validationErrors = append(validationErrors, lineErrors...)

		if isValidPrecision(line.Debit) && line.Debit >= 0 {
			totalDebitCents += toCents(line.Debit)
		}
		if isValidPrecision(line.Credit) && line.Credit >= 0 {
			totalCreditCents += toCents(line.Credit)
		}
	}

	// Validate balance using exact cent comparison
	if len(req.Lines) >= 2 && totalDebitCents != totalCreditCents {
		validationErrors = append(validationErrors,
			fmt.Sprintf("entry is not balanced: debits=%.2f, credits=%.2f",
				float64(totalDebitCents)/100.0, float64(totalCreditCents)/100.0))
	} else if len(req.Lines) >= 2 && totalDebitCents <= 0 {
		validationErrors = append(validationErrors, "journal entry total must be greater than zero")
	}

	if len(validationErrors) > 0 {
		return errors.NewAppError(
			errors.ErrCodeValidation,
			"Journal entry validation failed",
		).WithDetail("validation_errors", validationErrors)
	}

	return nil
}

// validateEntryLine validates a single entry line.
func (v *Validator) validateEntryLine(line domain.CreateEntryLine, index int) []string {
	var errs []string
	prefix := fmt.Sprintf("line[%d]", index)

	// Validate account reference
	if strings.TrimSpace(line.AccountID) == "" &&
		strings.TrimSpace(line.AccountCode) == "" &&
		strings.TrimSpace(line.AccountName) == "" {
		errs = append(errs, fmt.Sprintf("%s: account_id, account_code, or account_name is required", prefix))
	}

	if math.IsNaN(line.Debit) || math.IsInf(line.Debit, 0) || math.IsNaN(line.Credit) || math.IsInf(line.Credit, 0) {
		errs = append(errs, fmt.Sprintf("%s: amounts must be finite numbers", prefix))
		return errs
	}

	// Validate amounts
	if line.Debit < 0 {
		errs = append(errs, fmt.Sprintf("%s: debit amount cannot be negative", prefix))
	}
	if line.Credit < 0 {
		errs = append(errs, fmt.Sprintf("%s: credit amount cannot be negative", prefix))
	}
	if line.Debit > 0 && line.Credit > 0 {
		errs = append(errs, fmt.Sprintf("%s: cannot have both debit and credit amounts", prefix))
	}
	if line.Debit == 0 && line.Credit == 0 {
		errs = append(errs, fmt.Sprintf("%s: either debit or credit amount is required", prefix))
	}

	// Validate precision (max 2 decimal places)
	if !isValidPrecision(line.Debit) {
		errs = append(errs, fmt.Sprintf("%s: debit amount has too many decimal places", prefix))
	}
	if !isValidPrecision(line.Credit) {
		errs = append(errs, fmt.Sprintf("%s: credit amount has too many decimal places", prefix))
	}

	// Validate maximum amount
	maxAmount := 999999999.99
	if line.Debit > maxAmount {
		errs = append(errs, fmt.Sprintf("%s: debit amount exceeds maximum allowed", prefix))
	}
	if line.Credit > maxAmount {
		errs = append(errs, fmt.Sprintf("%s: credit amount exceeds maximum allowed", prefix))
	}

	return errs
}

// ValidateAccountCode validates account code format.
func (v *Validator) ValidateAccountCode(code string) error {
	if strings.TrimSpace(code) == "" {
		return errors.NewValidationError("code", "account code is required")
	}
	if len(code) > 20 {
		return errors.NewValidationError("code", "account code must be 20 characters or less")
	}
	if !isValidAccountCode(code) {
		return errors.NewValidationError("code", "account code must contain only alphanumeric characters and hyphens")
	}
	return nil
}

// ValidateAmount validates monetary amounts.
func (v *Validator) ValidateAmount(amount float64, fieldName string) error {
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return errors.NewValidationError(fieldName, "amount must be a valid number")
	}
	if amount < 0 {
		return errors.NewValidationError(fieldName, "amount cannot be negative")
	}
	if !isValidPrecision(amount) {
		return errors.NewValidationError(fieldName, "amount has too many decimal places")
	}
	maxAmount := 999999999.99
	if amount > maxAmount {
		return errors.NewValidationError(fieldName, "amount exceeds maximum allowed")
	}
	return nil
}

// ValidateDate validates date fields.
func (v *Validator) ValidateDate(date time.Time, fieldName string, allowFuture bool) error {
	if date.IsZero() {
		return errors.NewValidationError(fieldName, "date is required")
	}
	if !allowFuture && date.After(time.Now().AddDate(0, 0, 1)) {
		return errors.NewValidationError(fieldName, "date cannot be in the future")
	}
	if date.Before(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)) {
		return errors.NewValidationError(fieldName, "date is too far in the past")
	}
	return nil
}

// Helper functions

func isValidAccountCode(code string) bool {
	matched, _ := regexp.MatchString(`^[a-zA-Z0-9-]+$`, code)
	return matched
}

func isValidAccountType(accountType domain.AccountType) bool {
	switch accountType {
	case domain.Asset, domain.Liability, domain.Equity, domain.Revenue, domain.Expense:
		return true
	default:
		return false
	}
}

func isValidPrecision(amount float64) bool {
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return false
	}
	scaled := amount * 100
	return math.Abs(scaled-math.Round(scaled)) < 1e-6
}

func toCents(amount float64) int64 {
	return int64(math.Round(amount * 100))
}

// Business rule validators

// ValidateAccountUniqueness validates that account code is unique.
func (v *Validator) ValidateAccountUniqueness(code string, existingCodes []string) error {
	for _, existing := range existingCodes {
		if strings.EqualFold(code, existing) {
			return errors.NewBusinessRuleError(
				"account_uniqueness",
				fmt.Sprintf("Account with code '%s' already exists", code),
			)
		}
	}
	return nil
}

// ValidateAccountBalance validates account balance operations.
// Standard (debit-normal) asset accounts cannot go negative; contra-asset accounts (credit-normal) are allowed.
func (v *Validator) ValidateAccountBalance(currentBalance, changeAmount float64, accountType domain.AccountType, normalBalance ...domain.NormalBalance) error {
	nb := domain.DefaultNormalBalance(accountType)
	if len(normalBalance) > 0 && normalBalance[0] != "" {
		nb = normalBalance[0]
	}

	newBalance := currentBalance + changeAmount

	if accountType == domain.Asset && nb == domain.Debit && toCents(newBalance) < 0 {
		return errors.NewBusinessRuleError(
			"insufficient_balance",
			"Asset account balance cannot be negative",
		).WithDetail("current_balance", currentBalance).
			WithDetail("change_amount", changeAmount).
			WithDetail("resulting_balance", newBalance)
	}

	return nil
}

// ValidateFiscalPeriod validates that operations are within valid fiscal date bounds.
func (v *Validator) ValidateFiscalPeriod(date time.Time) error {
	twoYearsAgo := time.Now().AddDate(-2, 0, 0)
	if date.Before(twoYearsAgo) {
		return errors.NewBusinessRuleError(
			"fiscal_period",
			"Cannot create entries more than 2 years old",
		).WithDetail("entry_date", date).
			WithDetail("cutoff_date", twoYearsAgo)
	}

	return nil
}
