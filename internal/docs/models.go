package docs

import (
	"time"
)

// Swagger response models

// SuccessResponse represents a successful API response
type SuccessResponse struct {
	Success bool        `json:"success" example:"true"`
	Data    interface{} `json:"data,omitempty"`
	Message string      `json:"message,omitempty" example:"Operation completed successfully"`
	Count   int         `json:"count,omitempty" example:"10"`
} // @name SuccessResponse

// ErrorResponse represents an error API response
type ErrorResponse struct {
	Error   ErrorDetail `json:"error"`
	TraceID string      `json:"trace_id,omitempty" example:"1234567890"`
} // @name ErrorResponse

// ErrorDetail represents error details
type ErrorDetail struct {
	Code    string                 `json:"code" example:"VALIDATION_ERROR"`
	Message string                 `json:"message" example:"Validation failed"`
	Details map[string]interface{} `json:"details,omitempty"`
} // @name ErrorDetail

// Account response model
type AccountResponse struct {
	ID            string    `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Code          string    `json:"code" example:"1000"`
	Name          string    `json:"name" example:"Cash"`
	Type          string    `json:"type" example:"Asset"`
	NormalBalance string    `json:"normal_balance" example:"debit"`
	Balance       int64     `json:"balance" example:"100000"`
	CreatedAt     time.Time `json:"created_at" example:"2023-01-01T00:00:00Z"`
	UpdatedAt     time.Time `json:"updated_at" example:"2023-01-01T00:00:00Z"`
} // @name AccountResponse

// CreateAccountRequest represents account creation request
type CreateAccountRequest struct {
	Code        string `json:"code" example:"1000" validate:"required,max=20"`
	Name        string `json:"name" example:"Cash" validate:"required,max=100"`
	Type        string `json:"type" example:"Asset" validate:"required"`
	ParentID    string `json:"parent_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440001"`
	Description string `json:"description,omitempty" example:"Main cash account" validate:"max=500"`
} // @name CreateAccountRequest

// UpdateAccountRequest represents account update request
type UpdateAccountRequest struct {
	Name        string `json:"name,omitempty" example:"Updated Cash Account"`
	Description string `json:"description,omitempty" example:"Updated description"`
} // @name UpdateAccountRequest

// JournalEntryResponse represents journal entry response
type JournalEntryResponse struct {
	ID          string                `json:"id" example:"550e8400-e29b-41d4-a716-446655440002"`
	Date        time.Time             `json:"date" example:"2023-01-01T00:00:00Z"`
	Description string                `json:"description" example:"Sales transaction"`
	Reference   string                `json:"reference,omitempty" example:"INV-001"`
	Lines       []EntryLineResponse   `json:"lines"`
	Status      string                `json:"status" example:"posted"`
	CreatedBy   string                `json:"created_by,omitempty" example:"user123"`
	CreatedAt   time.Time             `json:"created_at" example:"2023-01-01T00:00:00Z"`
	UpdatedAt   time.Time             `json:"updated_at,omitempty" example:"2023-01-01T00:00:00Z"`
} // @name JournalEntryResponse

// EntryLineResponse represents journal entry line response
type EntryLineResponse struct {
	ID          string  `json:"id,omitempty" example:"550e8400-e29b-41d4-a716-446655440003"`
	AccountID   string  `json:"account_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	AccountName string  `json:"account_name" example:"Cash"`
	Debit       float64 `json:"debit" example:"1000.00"`
	Credit      float64 `json:"credit" example:"0.00"`
	Description string  `json:"description,omitempty" example:"Cash received"`
	Reference   string  `json:"reference,omitempty" example:"REF-001"`
} // @name EntryLineResponse

// CreateJournalEntryRequest represents journal entry creation request
type CreateJournalEntryRequest struct {
	Date        time.Time             `json:"date" example:"2023-01-01T00:00:00Z"`
	Description string                `json:"description" example:"Sales transaction" validate:"required,max=500"`
	Reference   string                `json:"reference,omitempty" example:"INV-001" validate:"max=50"`
	Lines       []CreateEntryLineRequest `json:"lines" validate:"required,min=1,max=100"`
} // @name CreateJournalEntryRequest

// CreateEntryLineRequest represents journal entry line creation request
type CreateEntryLineRequest struct {
	AccountID   string  `json:"account_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	AccountName string  `json:"account_name,omitempty" example:"Cash"`
	Debit       float64 `json:"debit" example:"1000.00" validate:"min=0"`
	Credit      float64 `json:"credit" example:"0.00" validate:"min=0"`
	Description string  `json:"description,omitempty" example:"Cash received" validate:"max=200"`
	Reference   string  `json:"reference,omitempty" example:"REF-001" validate:"max=50"`
} // @name CreateEntryLineRequest

// ReverseEntryRequest represents entry reversal request
type ReverseEntryRequest struct {
	Reason string `json:"reason" example:"Correction needed" validate:"required,max=500"`
} // @name ReverseEntryRequest

// TrialBalanceResponse represents trial balance report response
type TrialBalanceResponse struct {
	Accounts     []TrialBalanceAccount `json:"accounts"`
	TotalDebits  float64               `json:"total_debits" example:"50000.00"`
	TotalCredits float64               `json:"total_credits" example:"50000.00"`
	IsBalanced   bool                  `json:"is_balanced" example:"true"`
	GeneratedAt  time.Time             `json:"generated_at" example:"2023-01-01T00:00:00Z"`
} // @name TrialBalanceResponse

// TrialBalanceAccount represents account in trial balance
type TrialBalanceAccount struct {
	Code    string  `json:"code" example:"1000"`
	Name    string  `json:"name" example:"Cash"`
	Type    string  `json:"type" example:"Asset"`
	Balance float64 `json:"balance" example:"10000.00"`
} // @name TrialBalanceAccount

// IncomeStatementResponse represents income statement report response
type IncomeStatementResponse struct {
	ReportType    string                    `json:"report_type" example:"income_statement"`
	PeriodStart   time.Time                 `json:"period_start" example:"2023-01-01T00:00:00Z"`
	PeriodEnd     time.Time                 `json:"period_end" example:"2023-01-31T23:59:59Z"`
	GeneratedAt   time.Time                 `json:"generated_at" example:"2023-02-01T00:00:00Z"`
	Revenues      []IncomeStatementAccount  `json:"revenues"`
	TotalRevenue  float64                   `json:"total_revenue" example:"25000.00"`
	Expenses      []IncomeStatementAccount  `json:"expenses"`
	TotalExpenses float64                   `json:"total_expenses" example:"15000.00"`
	NetIncome     float64                   `json:"net_income" example:"10000.00"`
	Summary       IncomeStatementSummary    `json:"summary"`
} // @name IncomeStatementResponse

// IncomeStatementAccount represents account in income statement
type IncomeStatementAccount struct {
	AccountCode string  `json:"account_code" example:"4000"`
	AccountName string  `json:"account_name" example:"Sales Revenue"`
	Amount      float64 `json:"amount" example:"25000.00"`
} // @name IncomeStatementAccount

// IncomeStatementSummary represents income statement summary
type IncomeStatementSummary struct {
	IsProfitable   bool    `json:"is_profitable" example:"true"`
	RevenueCount   int     `json:"revenue_count" example:"3"`
	ExpenseCount   int     `json:"expense_count" example:"5"`
	ProfitMargin   float64 `json:"profit_margin" example:"40.00"`
} // @name IncomeStatementSummary

// BalanceSheetResponse represents balance sheet report response
type BalanceSheetResponse struct {
	ReportType       string                `json:"report_type" example:"balance_sheet"`
	AsOfDate         time.Time             `json:"as_of_date" example:"2023-01-31T23:59:59Z"`
	GeneratedAt      time.Time             `json:"generated_at" example:"2023-02-01T00:00:00Z"`
	Assets           []BalanceSheetAccount `json:"assets"`
	TotalAssets      float64               `json:"total_assets" example:"75000.00"`
	Liabilities      []BalanceSheetAccount `json:"liabilities"`
	TotalLiabilities float64               `json:"total_liabilities" example:"25000.00"`
	Equity           []BalanceSheetAccount `json:"equity"`
	TotalEquity      float64               `json:"total_equity" example:"50000.00"`
	IsBalanced       bool                  `json:"is_balanced" example:"true"`
	Difference       float64               `json:"difference" example:"0.00"`
	Summary          BalanceSheetSummary   `json:"summary"`
} // @name BalanceSheetResponse

// BalanceSheetAccount represents account in balance sheet
type BalanceSheetAccount struct {
	AccountCode string  `json:"account_code" example:"1000"`
	AccountName string  `json:"account_name" example:"Cash"`
	Balance     float64 `json:"balance" example:"10000.00"`
} // @name BalanceSheetAccount

// BalanceSheetSummary represents balance sheet summary
type BalanceSheetSummary struct {
	AssetCount      int     `json:"asset_count" example:"5"`
	LiabilityCount  int     `json:"liability_count" example:"3"`
	EquityCount     int     `json:"equity_count" example:"2"`
	DebtToEquity    float64 `json:"debt_to_equity" example:"0.50"`
	EquityRatio     float64 `json:"equity_ratio" example:"66.67"`
} // @name BalanceSheetSummary

// HealthResponse represents health check response
type HealthResponse struct {
	Status    string    `json:"status" example:"healthy"`
	Timestamp time.Time `json:"timestamp" example:"2023-01-01T00:00:00Z"`
	Version   string    `json:"version" example:"1.0.0"`
} // @name HealthResponse

// ValidationError represents validation error details
type ValidationError struct {
	Field   string `json:"field" example:"account_code"`
	Message string `json:"message" example:"Account code is required"`
} // @name ValidationError