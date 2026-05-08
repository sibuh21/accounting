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

type AccountingHandler struct {
	accountSvc  *service.AccountService
	ledgerSvc   *service.LedgerService
	closingSvc  *service.ClosingService
	reporterSvc *service.ReporterService
	validator   *validation.Validator
	logger      *logger.Logger
}

func NewAccountingHandler(
	g *echo.Group,
	accountSvc *service.AccountService,
	ledgerSvc *service.LedgerService,
	closingSvc *service.ClosingService,
	reporterSvc *service.ReporterService,
	validator *validation.Validator,
	logger *logger.Logger,
) {
	h := &AccountingHandler{
		accountSvc:  accountSvc,
		ledgerSvc:   ledgerSvc,
		closingSvc:  closingSvc,
		reporterSvc: reporterSvc,
		validator:   validator,
		logger:      logger,
	}

	g.POST("/accounts", h.CreateAccount)
	g.GET("/accounts", h.ListAccounts)
	g.GET("/accounts/:id", h.GetAccount)
	g.PUT("/accounts/:id", h.UpdateAccount)
	g.DELETE("/accounts/:id", h.DeactivateAccount)
	
	g.POST("/entries", h.PostEntry)
	g.GET("/entries", h.ListEntries)
	g.POST("/entries/:id/reverse", h.ReverseEntry)
	
	g.GET("/reports/trial-balance", h.GetTrialBalance)
	g.GET("/reports/income-statement", h.GetIncomeStatement)
	g.GET("/reports/balance-sheet", h.GetBalanceSheet)
	g.GET("/reports/account-ledger/:id", h.GetAccountLedger)
	
	g.POST("/closing", h.CloseMonth)
}

func (h *AccountingHandler) CreateAccount(c echo.Context) error {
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

func (h *AccountingHandler) ListAccounts(c echo.Context) error {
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

func (h *AccountingHandler) GetAccount(c echo.Context) error {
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

func (h *AccountingHandler) UpdateAccount(c echo.Context) error {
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

func (h *AccountingHandler) DeactivateAccount(c echo.Context) error {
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

func (h *AccountingHandler) PostEntry(c echo.Context) error {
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

func (h *AccountingHandler) ListEntries(c echo.Context) error {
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

func (h *AccountingHandler) ReverseEntry(c echo.Context) error {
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

	err := h.ledgerSvc.ReverseEntry(ctx, entryID, req.Reason)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Journal entry reversed successfully",
	})
}

func (h *AccountingHandler) GetTrialBalance(c echo.Context) error {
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

func (h *AccountingHandler) GetIncomeStatement(c echo.Context) error {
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

func (h *AccountingHandler) GetBalanceSheet(c echo.Context) error {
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

func (h *AccountingHandler) GetAccountLedger(c echo.Context) error {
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

func (h *AccountingHandler) CloseMonth(c echo.Context) error {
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
