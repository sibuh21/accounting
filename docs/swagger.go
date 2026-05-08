// Package docs contains the Swagger documentation for the Accounting API
//
// @title Accounting API
// @version 1.0.0
// @description A comprehensive double-entry bookkeeping system API
// @description
// @description This API provides endpoints for managing accounts, journal entries, and generating financial reports.
// @description It follows double-entry bookkeeping principles and includes features like:
// @description - Chart of accounts management
// @description - Journal entry posting with validation
// @description - Trial balance generation
// @description - Income statement and balance sheet reports
// @description - Month-end closing procedures
// @description - Comprehensive error handling and audit trails
//
// @contact.name API Support
// @contact.email support@accounting-api.com
//
// @license.name MIT
// @license.url https://opensource.org/licenses/MIT
//
// @host localhost:8080
// @BasePath /
//
// @schemes http https
//
// @securityDefinitions.apikey ApiKeyAuth
// @in header
// @name Authorization
// @description Enter the token with the `Bearer ` prefix, e.g. "Bearer abcde12345"
//
// @tag.name accounts
// @tag.description Account management operations
//
// @tag.name journal-entries
// @tag.description Journal entry operations
//
// @tag.name reports
// @tag.description Financial reporting operations
//
// @tag.name closing
// @tag.description Period closing operations
//
// @tag.name health
// @tag.description Health check operations
//
// @x-extension-openapi
// @x-logo {"url": "https://example.com/logo.png", "altText": "Accounting API Logo"}
package docs

import (
	_ "accounting/internal/docs"
)

// Common HTTP status codes used in responses
const (
	// Success responses
	StatusOK      = 200 // OK
	StatusCreated = 201 // Created

	// Client error responses
	StatusBadRequest          = 400 // Bad Request
	StatusUnauthorized        = 401 // Unauthorized
	StatusForbidden           = 403 // Forbidden
	StatusNotFound            = 404 // Not Found
	StatusUnprocessableEntity = 422 // Unprocessable Entity

	// Server error responses
	StatusInternalServerError = 500 // Internal Server Error
)

// Error codes used in the API
const (
	// Validation errors
	ErrCodeValidation    = "VALIDATION_ERROR"
	ErrCodeInvalidInput  = "INVALID_INPUT"
	ErrCodeMissingField  = "MISSING_FIELD"
	ErrCodeInvalidFormat = "INVALID_FORMAT"

	// Business logic errors
	ErrCodeBusinessRule      = "BUSINESS_RULE_VIOLATION"
	ErrCodeUnbalanced        = "UNBALANCED_ENTRY"
	ErrCodeAccountExists     = "ACCOUNT_EXISTS"
	ErrCodeAccountNotFound   = "ACCOUNT_NOT_FOUND"
	ErrCodeInsufficientFunds = "INSUFFICIENT_FUNDS"

	// System errors
	ErrCodeDatabase     = "DATABASE_ERROR"
	ErrCodeInternal     = "INTERNAL_ERROR"
	ErrCodeNotFound     = "NOT_FOUND"
	ErrCodeUnauthorized = "UNAUTHORIZED"
	ErrCodeForbidden    = "FORBIDDEN"
)

// Account types supported by the system
const (
	AccountTypeAsset     = "Asset"
	AccountTypeLiability = "Liability"
	AccountTypeEquity    = "Equity"
	AccountTypeRevenue   = "Revenue"
	AccountTypeExpense   = "Expense"
)

// Journal entry statuses
const (
	EntryStatusDraft    = "draft"
	EntryStatusPosted   = "posted"
	EntryStatusReversed = "reversed"
)

// Normal balance types
const (
	NormalBalanceDebit  = "debit"
	NormalBalanceCredit = "credit"
)