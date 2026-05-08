package validation

import (
	"accounting/internal/domain"
	"accounting/internal/errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Validator provides validation functionality
type Validator struct{}

// NewValidator creates a new validator instance
func NewValidator() *Validator {
	return &Validator{}
}

// ValidateCreateAccountRequest validates account creation request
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

	if len(validationErrors) > 0 {
		return errors.NewAppError(
			errors.ErrCodeValidation,
			"Account validation failed",
		).WithDetail("validation_errors", validationErrors)
	}

	return nil
}

// ValidateCreateJournalEntryRequest validates journal entry creation request
func (v *Validator) ValidateCreateJournalEntryRequest(req domain.CreateJournalEntryRequest) error {
	var validationErrors []string

	// Validate description
	if strings.TrimSpace(req.Description) == "" {
		validationErrors = append(validationErrors, "description is required")
	} else if len(req.Description) > 500 {
		validationErrors = append(validationErrors, "description must be 500 characters or less")
	}

	// Validate date
	if req.Date.IsZero() {
		req.Date = time.Now() // Set default date
	} else if req.Date.After(time.Now().AddDate(0, 0, 1)) {
		validationErrors = append(validationErrors, "date cannot be in the future")
	}

	// Validate lines
	if len(req.Lines) == 0 {
		validationErrors = append(validationErrors, "at least one entry line is required")
	} else if len(req.Lines) > 100 {
		validationErrors = append(validationErrors, "maximum 100 entry lines allowed")
	}

	// Validate each line
	var totalDebits, totalCredits float64
	for i, line := range req.Lines {
		lineErrors := v.validateEntryLine(line, i)
		validationErrors = append(validationErrors, lineErrors...)
		
		totalDebits += line.Debit
		totalCredits += line.Credit
	}

	// Validate balance
	if !isBalanced(totalDebits, totalCredits) {
		validationErrors = append(validationErrors, 
			fmt.Sprintf("entry is not balanced: debits=%.2f, credits=%.2f", totalDebits, totalCredits))
	}

	if len(validationErrors) > 0 {
		return errors.NewAppError(
			errors.ErrCodeValidation,
			"Journal entry validation failed",
		).WithDetail("validation_errors", validationErrors)
	}

	return nil
}

// validateEntryLine validates a single entry line
func (v *Validator) validateEntryLine(line domain.CreateEntryLine, index int) []string {
	var errors []string
	prefix := fmt.Sprintf("line[%d]", index)

	// Validate account reference
	if strings.TrimSpace(line.AccountID) == "" && strings.TrimSpace(line.AccountName) == "" {
		errors = append(errors, fmt.Sprintf("%s: either account_id or account_name is required", prefix))
	}

	// Validate amounts
	if line.Debit < 0 {
		errors = append(errors, fmt.Sprintf("%s: debit amount cannot be negative", prefix))
	}
	if line.Credit < 0 {
		errors = append(errors, fmt.Sprintf("%s: credit amount cannot be negative", prefix))
	}
	if line.Debit > 0 && line.Credit > 0 {
		errors = append(errors, fmt.Sprintf("%s: cannot have both debit and credit amounts", prefix))
	}
	if line.Debit == 0 && line.Credit == 0 {
		errors = append(errors, fmt.Sprintf("%s: either debit or credit amount is required", prefix))
	}

	// Validate precision (max 2 decimal places)
	if !isValidPrecision(line.Debit) {
		errors = append(errors, fmt.Sprintf("%s: debit amount has too many decimal places", prefix))
	}
	if !isValidPrecision(line.Credit) {
		errors = append(errors, fmt.Sprintf("%s: credit amount has too many decimal places", prefix))
	}

	// Validate maximum amount
	maxAmount := 999999999.99
	if line.Debit > maxAmount {
		errors = append(errors, fmt.Sprintf("%s: debit amount exceeds maximum allowed", prefix))
	}
	if line.Credit > maxAmount {
		errors = append(errors, fmt.Sprintf("%s: credit amount exceeds maximum allowed", prefix))
	}

	return errors
}

// ValidateAccountCode validates account code format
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

// ValidateAmount validates monetary amounts
func (v *Validator) ValidateAmount(amount float64, fieldName string) error {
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

// ValidateDate validates date fields
func (v *Validator) ValidateDate(date time.Time, fieldName string, allowFuture bool) error {
	if date.IsZero() {
		return errors.NewValidationError(fieldName, "date is required")
	}
	if !allowFuture && date.After(time.Now().AddDate(0, 0, 1)) {
		return errors.NewValidationError(fieldName, "date cannot be in the future")
	}
	// Don't allow dates too far in the past (e.g., before 1900)
	if date.Before(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)) {
		return errors.NewValidationError(fieldName, "date is too far in the past")
	}
	return nil
}

// Helper functions

func isValidAccountCode(code string) bool {
	// Allow alphanumeric characters and hyphens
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
	// Check if amount has more than 2 decimal places
	return fmt.Sprintf("%.2f", amount) == fmt.Sprintf("%g", amount) || 
		   fmt.Sprintf("%.2f", amount) == fmt.Sprintf("%.2f", amount)
}

func isBalanced(debits, credits float64) bool {
	// Use string comparison to avoid floating point precision issues
	return fmt.Sprintf("%.2f", debits) == fmt.Sprintf("%.2f", credits)
}

// Business rule validators

// ValidateAccountUniqueness validates that account code is unique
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

// ValidateAccountBalance validates account balance operations
func (v *Validator) ValidateAccountBalance(currentBalance, changeAmount float64, accountType domain.AccountType) error {
	newBalance := currentBalance + changeAmount
	
	// For asset accounts, balance should not go negative (unless explicitly allowed)
	if accountType == domain.Asset && newBalance < 0 {
		return errors.NewBusinessRuleError(
			"insufficient_balance",
			"Asset account balance cannot be negative",
		).WithDetail("current_balance", currentBalance).
		  WithDetail("change_amount", changeAmount).
		  WithDetail("resulting_balance", newBalance)
	}
	
	return nil
}

// ValidateFiscalPeriod validates that operations are within valid fiscal periods
func (v *Validator) ValidateFiscalPeriod(date time.Time) error {
	// Example: Don't allow entries more than 2 years old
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