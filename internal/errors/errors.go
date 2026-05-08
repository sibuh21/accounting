package errors

import (
	"fmt"
	"net/http"
)

// ErrorCode represents different types of application errors
type ErrorCode string

const (
	// Validation errors
	ErrCodeValidation     ErrorCode = "VALIDATION_ERROR"
	ErrCodeInvalidInput   ErrorCode = "INVALID_INPUT"
	ErrCodeMissingField   ErrorCode = "MISSING_FIELD"
	ErrCodeInvalidFormat  ErrorCode = "INVALID_FORMAT"

	// Business logic errors
	ErrCodeBusinessRule   ErrorCode = "BUSINESS_RULE_VIOLATION"
	ErrCodeUnbalanced     ErrorCode = "UNBALANCED_ENTRY"
	ErrCodeAccountExists  ErrorCode = "ACCOUNT_EXISTS"
	ErrCodeAccountNotFound ErrorCode = "ACCOUNT_NOT_FOUND"
	ErrCodeInsufficientFunds ErrorCode = "INSUFFICIENT_FUNDS"

	// System errors
	ErrCodeDatabase       ErrorCode = "DATABASE_ERROR"
	ErrCodeInternal       ErrorCode = "INTERNAL_ERROR"
	ErrCodeNotFound       ErrorCode = "NOT_FOUND"
	ErrCodeUnauthorized   ErrorCode = "UNAUTHORIZED"
	ErrCodeForbidden      ErrorCode = "FORBIDDEN"
)

// AppError represents a structured application error
type AppError struct {
	Code       ErrorCode              `json:"code"`
	Message    string                 `json:"message"`
	Details    map[string]interface{} `json:"details,omitempty"`
	Cause      error                  `json:"-"`
	HTTPStatus int                    `json:"-"`
}

func (e *AppError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s (caused by: %v)", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error {
	return e.Cause
}

// NewAppError creates a new application error
func NewAppError(code ErrorCode, message string) *AppError {
	return &AppError{
		Code:       code,
		Message:    message,
		HTTPStatus: getHTTPStatus(code),
	}
}

// NewAppErrorWithCause creates a new application error with a cause
func NewAppErrorWithCause(code ErrorCode, message string, cause error) *AppError {
	return &AppError{
		Code:       code,
		Message:    message,
		Cause:      cause,
		HTTPStatus: getHTTPStatus(code),
	}
}

// WithDetails adds details to the error
func (e *AppError) WithDetails(details map[string]interface{}) *AppError {
	e.Details = details
	return e
}

// WithDetail adds a single detail to the error
func (e *AppError) WithDetail(key string, value interface{}) *AppError {
	if e.Details == nil {
		e.Details = make(map[string]interface{})
	}
	e.Details[key] = value
	return e
}

// getHTTPStatus maps error codes to HTTP status codes
func getHTTPStatus(code ErrorCode) int {
	switch code {
	case ErrCodeValidation, ErrCodeInvalidInput, ErrCodeMissingField, ErrCodeInvalidFormat:
		return http.StatusBadRequest
	case ErrCodeBusinessRule, ErrCodeUnbalanced, ErrCodeAccountExists, ErrCodeInsufficientFunds:
		return http.StatusUnprocessableEntity
	case ErrCodeNotFound, ErrCodeAccountNotFound:
		return http.StatusNotFound
	case ErrCodeUnauthorized:
		return http.StatusUnauthorized
	case ErrCodeForbidden:
		return http.StatusForbidden
	case ErrCodeDatabase, ErrCodeInternal:
		return http.StatusInternalServerError
	default:
		return http.StatusInternalServerError
	}
}

// Predefined common errors
var (
	ErrAccountNotFound = NewAppError(ErrCodeAccountNotFound, "Account not found")
	ErrUnbalancedEntry = NewAppError(ErrCodeUnbalanced, "Journal entry is not balanced")
	ErrInvalidInput    = NewAppError(ErrCodeInvalidInput, "Invalid input provided")
	ErrInternalError   = NewAppError(ErrCodeInternal, "Internal server error")
)

// Validation error helpers
func NewValidationError(field, message string) *AppError {
	return NewAppError(ErrCodeValidation, fmt.Sprintf("Validation failed for field '%s': %s", field, message)).
		WithDetail("field", field).
		WithDetail("validation_message", message)
}

func NewBusinessRuleError(rule, message string) *AppError {
	return NewAppError(ErrCodeBusinessRule, message).
		WithDetail("rule", rule)
}

// IsAppError checks if an error is an AppError
func IsAppError(err error) bool {
	_, ok := err.(*AppError)
	return ok
}

// GetAppError extracts AppError from error chain
func GetAppError(err error) *AppError {
	if appErr, ok := err.(*AppError); ok {
		return appErr
	}
	return nil
}