package handler

import (
	"accounting/internal/domain"
	"accounting/internal/errors"
	"accounting/internal/logger"
	"accounting/internal/service"
	"accounting/internal/validation"
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
)

// AccountingHandler handles accounting-related HTTP requests
type AccountingHandlerSwagger struct {
	accountSvc  *service.AccountService
	ledgerSvc   *service.LedgerService
	closingSvc  *service.ClosingService
	reporterSvc *service.ReporterService
	validator   *validation.Validator
	logger      *logger.Logger
}

// CreateAccount creates a new account
// @Summary Create a new account
// @Description Create a new account in the chart of accounts
// @Tags accounts
// @Accept json
// @Produce json
// @Param account body docs.CreateAccountRequest true "Account creation request"
// @Success 201 {object} docs.SuccessResponse{data=docs.AccountResponse} "Account created successfully"
// @Failure 400 {object} docs.ErrorResponse "Invalid request body or validation error"
// @Failure 422 {object} docs.ErrorResponse "Business rule violation (e.g., duplicate account code)"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/accounts [post]
func (h *AccountingHandlerSwagger) CreateAccount(c echo.Context) error {
	ctx := c.Request().Context()
	
	var req domain.CreateAccountRequest
	if err := c.Bind(&req); err != nil {
		h.logger.WarnWithFields(ctx, "Invalid request body for account creation", map[string]interface{}{
			"error": err.Error(),
		})
		return errors.NewAppError(errors.ErrCodeInvalidInput, "Invalid request body")
	}

	acc, err := h.accountSvc.CreateAccount(ctx, req)
	if err != nil {
		return err // Error handling is done by middleware
	}

	h.logger.InfoWithFields(ctx, "Account created successfully", map[string]interface{}{
		"account_id":   acc.ID,
		"account_code": acc.Code,
	})

	return c.JSON(http.StatusCreated, map[string]interface{}{
		"success": true,
		"data":    acc,
		"message": "Account created successfully",
	})
}

// ListAccounts retrieves all accounts
// @Summary List all accounts
// @Description Retrieve a list of all accounts in the chart of accounts
// @Tags accounts
// @Produce json
// @Success 200 {object} docs.SuccessResponse{data=[]docs.AccountResponse} "List of accounts"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/accounts [get]
func (h *AccountingHandlerSwagger) ListAccounts(c echo.Context) error {
	ctx := c.Request().Context()
	
	accounts, err := h.accountSvc.ListAccounts(ctx)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    accounts,
		"count":   len(accounts),
	})
}

// GetAccount retrieves a specific account by ID
// @Summary Get account by ID
// @Description Retrieve a specific account by its ID
// @Tags accounts
// @Produce json
// @Param id path string true "Account ID" format(uuid)
// @Success 200 {object} docs.SuccessResponse{data=docs.AccountResponse} "Account details"
// @Failure 400 {object} docs.ErrorResponse "Invalid account ID"
// @Failure 404 {object} docs.ErrorResponse "Account not found"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/accounts/{id} [get]
func (h *AccountingHandlerSwagger) GetAccount(c echo.Context) error {
	ctx := c.Request().Context()
	accountID := c.Param("id")
	
	if accountID == "" {
		return errors.NewValidationError("id", "account ID is required")
	}

	acc, err := h.accountSvc.GetAccount(ctx, accountID)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    acc,
	})
}

// UpdateAccount updates an existing account
// @Summary Update account
// @Description Update an existing account's information
// @Tags accounts
// @Accept json
// @Produce json
// @Param id path string true "Account ID" format(uuid)
// @Param account body docs.UpdateAccountRequest true "Account update request"
// @Success 200 {object} docs.SuccessResponse{data=docs.AccountResponse} "Account updated successfully"
// @Failure 400 {object} docs.ErrorResponse "Invalid request body or account ID"
// @Failure 404 {object} docs.ErrorResponse "Account not found"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/accounts/{id} [put]
func (h *AccountingHandlerSwagger) UpdateAccount(c echo.Context) error {
	ctx := c.Request().Context()
	accountID := c.Param("id")
	
	if accountID == "" {
		return errors.NewValidationError("id", "account ID is required")
	}

	var updates map[string]interface{}
	if err := c.Bind(&updates); err != nil {
		return errors.NewAppError(errors.ErrCodeInvalidInput, "Invalid request body")
	}

	acc, err := h.accountSvc.UpdateAccount(ctx, accountID, updates)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    acc,
		"message": "Account updated successfully",
	})
}

// DeactivateAccount deactivates an account
// @Summary Deactivate account
// @Description Deactivate an account (soft delete)
// @Tags accounts
// @Produce json
// @Param id path string true "Account ID" format(uuid)
// @Success 200 {object} docs.SuccessResponse "Account deactivated successfully"
// @Failure 400 {object} docs.ErrorResponse "Invalid account ID"
// @Failure 404 {object} docs.ErrorResponse "Account not found"
// @Failure 422 {object} docs.ErrorResponse "Cannot deactivate account with non-zero balance"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/accounts/{id} [delete]
func (h *AccountingHandlerSwagger) DeactivateAccount(c echo.Context) error {
	ctx := c.Request().Context()
	accountID := c.Param("id")
	
	if accountID == "" {
		return errors.NewValidationError("id", "account ID is required")
	}

	err := h.accountSvc.DeactivateAccount(ctx, accountID)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Account deactivated successfully",
	})
}

// PostEntry creates and posts a journal entry
// @Summary Create journal entry
// @Description Create and post a new journal entry
// @Tags journal-entries
// @Accept json
// @Produce json
// @Param entry body docs.CreateJournalEntryRequest true "Journal entry creation request"
// @Success 201 {object} docs.SuccessResponse{data=docs.JournalEntryResponse} "Journal entry posted successfully"
// @Failure 400 {object} docs.ErrorResponse "Invalid request body or validation error"
// @Failure 422 {object} docs.ErrorResponse "Business rule violation (e.g., unbalanced entry)"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/entries [post]
func (h *AccountingHandlerSwagger) PostEntry(c echo.Context) error {
	ctx := c.Request().Context()
	
	var req domain.CreateJournalEntryRequest
	if err := c.Bind(&req); err != nil {
		h.logger.WarnWithFields(ctx, "Invalid request body for journal entry", map[string]interface{}{
			"error": err.Error(),
		})
		return errors.NewAppError(errors.ErrCodeInvalidInput, "Invalid request body")
	}

	// Validate the request
	if err := h.validator.ValidateCreateJournalEntryRequest(req); err != nil {
		return err
	}

	// Create journal entry
	entry := domain.NewJournalEntry(req.Date, req.Description)
	if req.Date.IsZero() {
		entry.Date = time.Now()
	}
	entry.Reference = req.Reference

	// Add lines
	for _, l := range req.Lines {
		entry.Lines = append(entry.Lines, domain.EntryLine{
			AccountID:   l.AccountID,
			AccountName: l.AccountName,
			Debit:       l.Debit,
			Credit:      l.Credit,
			Description: l.Description,
			Reference:   l.Reference,
		})
	}

	if err := h.ledgerSvc.PostEntry(ctx, entry); err != nil {
		return err
	}

	h.logger.InfoWithFields(ctx, "Journal entry posted successfully", map[string]interface{}{
		"entry_id":    entry.ID,
		"description": entry.Description,
		"lines_count": len(entry.Lines),
	})

	return c.JSON(http.StatusCreated, map[string]interface{}{
		"success": true,
		"data":    entry,
		"message": "Journal entry posted successfully",
	})
}

// ListEntries retrieves journal entries
// @Summary List journal entries
// @Description Retrieve a list of journal entries with optional pagination
// @Tags journal-entries
// @Produce json
// @Param limit query int false "Maximum number of entries to return (default: 50, max: 1000)" minimum(1) maximum(1000)
// @Success 200 {object} docs.SuccessResponse{data=[]docs.JournalEntryResponse} "List of journal entries"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/entries [get]
func (h *AccountingHandlerSwagger) ListEntries(c echo.Context) error {
	ctx := c.Request().Context()
	
	// Parse query parameters for filtering
	limit := 50 // default limit
	if limitStr := c.QueryParam("limit"); limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 1000 {
			limit = l
		}
	}

	entries, err := h.accountSvc.GetEntries(ctx)
	if err != nil {
		return err
	}

	// Apply limit
	if len(entries) > limit {
		entries = entries[:limit]
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    entries,
		"count":   len(entries),
		"limit":   limit,
	})
}

// ReverseEntry reverses a journal entry
// @Summary Reverse journal entry
// @Description Create a reversing entry for the specified journal entry
// @Tags journal-entries
// @Accept json
// @Produce json
// @Param id path string true "Journal Entry ID" format(uuid)
// @Param reversal body docs.ReverseEntryRequest true "Entry reversal request"
// @Success 200 {object} docs.SuccessResponse "Journal entry reversed successfully"
// @Failure 400 {object} docs.ErrorResponse "Invalid request body or entry ID"
// @Failure 404 {object} docs.ErrorResponse "Journal entry not found"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/entries/{id}/reverse [post]
func (h *AccountingHandlerSwagger) ReverseEntry(c echo.Context) error {
	ctx := c.Request().Context()
	entryID := c.Param("id")
	
	if entryID == "" {
		return errors.NewValidationError("id", "entry ID is required")
	}

	var req struct {
		Reason string `json:"reason" validate:"required,max=500"`
	}
	if err := c.Bind(&req); err != nil {
		return errors.NewAppError(errors.ErrCodeInvalidInput, "Invalid request body")
	}

	if req.Reason == "" {
		return errors.NewValidationError("reason", "reversal reason is required")
	}

	reversingEntry, err := h.ledgerSvc.ReverseEntry(ctx, entryID, req.Reason)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    reversingEntry,
		"message": "Journal entry reversed successfully",
	})
}

// GetTrialBalance generates a trial balance report
// @Summary Generate trial balance
// @Description Generate a trial balance report showing all account balances
// @Tags reports
// @Produce json
// @Success 200 {object} docs.SuccessResponse{data=docs.TrialBalanceResponse} "Trial balance report"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/reports/trial-balance [get]
func (h *AccountingHandlerSwagger) GetTrialBalance(c echo.Context) error {
	ctx := c.Request().Context()
	
	tb, err := h.ledgerSvc.GetTrialBalance(ctx)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    tb,
	})
}

// GetIncomeStatement generates an income statement
// @Summary Generate income statement
// @Description Generate an income statement (P&L) for a specified period
// @Tags reports
// @Produce json
// @Param month query int false "Month (1-12)" minimum(1) maximum(12)
// @Param year query int false "Year" minimum(1900) maximum(2100)
// @Success 200 {object} docs.SuccessResponse{data=docs.IncomeStatementResponse} "Income statement report"
// @Failure 400 {object} docs.ErrorResponse "Invalid date parameters"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/reports/income-statement [get]
func (h *AccountingHandlerSwagger) GetIncomeStatement(c echo.Context) error {
	ctx := c.Request().Context()
	
	// Parse query parameters
	monthQuery := c.QueryParam("month")
	yearQuery := c.QueryParam("year")
	
	year := time.Now().Year()
	month := int(time.Now().Month())
	
	if yearQuery != "" {
		if y, err := strconv.Atoi(yearQuery); err == nil && y >= 1900 && y <= 2100 {
			year = y
		}
	}
	
	if monthQuery != "" {
		if m, err := strconv.Atoi(monthQuery); err == nil && m >= 1 && m <= 12 {
			month = m
		}
	}

	startDate := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.Local)
	endDate := startDate.AddDate(0, 1, -1)

	// Validate date range
	if err := h.validator.ValidateDate(startDate, "start_date", true); err != nil {
		return err
	}

	report, err := h.reporterSvc.GenerateIncomeStatement(ctx, startDate, endDate)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    report,
	})
}

// GetBalanceSheet generates a balance sheet
// @Summary Generate balance sheet
// @Description Generate a balance sheet as of a specified date
// @Tags reports
// @Produce json
// @Param as_of_date query string false "As-of date (YYYY-MM-DD format)" format(date)
// @Success 200 {object} docs.SuccessResponse{data=docs.BalanceSheetResponse} "Balance sheet report"
// @Failure 400 {object} docs.ErrorResponse "Invalid date parameter"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/reports/balance-sheet [get]
func (h *AccountingHandlerSwagger) GetBalanceSheet(c echo.Context) error {
	ctx := c.Request().Context()
	
	// Parse as-of date
	asOfDate := time.Now()
	if dateStr := c.QueryParam("as_of_date"); dateStr != "" {
		if parsed, err := time.Parse("2006-01-02", dateStr); err == nil {
			asOfDate = parsed
		}
	}

	// Validate date
	if err := h.validator.ValidateDate(asOfDate, "as_of_date", true); err != nil {
		return err
	}

	report, err := h.reporterSvc.GenerateBalanceSheet(ctx, asOfDate)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    report,
	})
}

// GetAccountLedger generates an account ledger report
// @Summary Generate account ledger
// @Description Generate a ledger report for a specific account showing all transactions
// @Tags reports
// @Produce json
// @Param id path string true "Account ID" format(uuid)
// @Param start_date query string false "Start date (YYYY-MM-DD format)" format(date)
// @Param end_date query string false "End date (YYYY-MM-DD format)" format(date)
// @Success 200 {object} docs.SuccessResponse "Account ledger report"
// @Failure 400 {object} docs.ErrorResponse "Invalid account ID or date parameters"
// @Failure 404 {object} docs.ErrorResponse "Account not found"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/reports/account-ledger/{id} [get]
func (h *AccountingHandlerSwagger) GetAccountLedger(c echo.Context) error {
	ctx := c.Request().Context()
	accountID := c.Param("id")
	
	if accountID == "" {
		return errors.NewValidationError("id", "account ID is required")
	}

	// Parse date range
	startDate := time.Now().AddDate(0, -1, 0) // Default: last month
	endDate := time.Now()
	
	if startStr := c.QueryParam("start_date"); startStr != "" {
		if parsed, err := time.Parse("2006-01-02", startStr); err == nil {
			startDate = parsed
		}
	}
	
	if endStr := c.QueryParam("end_date"); endStr != "" {
		if parsed, err := time.Parse("2006-01-02", endStr); err == nil {
			endDate = parsed
		}
	}

	// Validate dates
	if err := h.validator.ValidateDate(startDate, "start_date", true); err != nil {
		return err
	}
	if err := h.validator.ValidateDate(endDate, "end_date", true); err != nil {
		return err
	}
	
	if startDate.After(endDate) {
		return errors.NewValidationError("date_range", "start date must be before end date")
	}

	ledger, err := h.ledgerSvc.GetAccountLedger(ctx, accountID, startDate, endDate)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    ledger,
	})
}

// CloseMonth performs month-end closing
// @Summary Close month
// @Description Perform month-end closing by creating closing entries for revenue and expense accounts
// @Tags closing
// @Produce json
// @Param month_end query string false "Month-end date (YYYY-MM-DD format)" format(date)
// @Success 200 {object} docs.SuccessResponse "Month closed successfully"
// @Failure 400 {object} docs.ErrorResponse "Invalid date parameter"
// @Failure 422 {object} docs.ErrorResponse "Business rule violation (e.g., future period close)"
// @Failure 500 {object} docs.ErrorResponse "Internal server error"
// @Router /v1/closing [post]
func (h *AccountingHandlerSwagger) CloseMonth(c echo.Context) error {
	ctx := c.Request().Context()
	
	// Parse month-end date
	monthEnd := time.Now().AddDate(0, 0, -time.Now().Day()).AddDate(0, 1, -1)
	if dateStr := c.QueryParam("month_end"); dateStr != "" {
		if parsed, err := time.Parse("2006-01-02", dateStr); err == nil {
			monthEnd = parsed
		}
	}

	// Validate that we're not closing future periods
	if monthEnd.After(time.Now()) {
		return errors.NewBusinessRuleError(
			"future_period_close",
			"Cannot close future periods",
		).WithDetail("month_end", monthEnd)
	}

	entry, err := h.closingSvc.CloseMonth(ctx, monthEnd)
	if err != nil {
		return err
	}

	h.logger.LogBusinessEvent(ctx, "month_closed", map[string]interface{}{
		"month_end":     monthEnd,
		"closing_entry": entry,
	})

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    entry,
		"message": "Month closed successfully",
	})
}