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
	auditSvc    *service.AuditService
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
	auditSvc ...*service.AuditService,
) {
	h := &AccountingHandler{
		accountSvc:  accountSvc,
		ledgerSvc:   ledgerSvc,
		closingSvc:  closingSvc,
		reporterSvc: reporterSvc,
		validator:   validator,
		logger:      logger,
	}
	if len(auditSvc) > 0 {
		h.auditSvc = auditSvc[0]
	}

	g.POST("/accounts", h.CreateAccount)
	g.GET("/accounts", h.ListAccounts)
	g.GET("/accounts/:id", h.GetAccount)
	g.PUT("/accounts/:id", h.UpdateAccount)
	g.DELETE("/accounts/:id", h.DeactivateAccount)

	g.POST("/entries", h.PostEntry)
	g.GET("/entries", h.ListEntries)
	g.POST("/entries/:id/post", h.PostDraftEntry)
	g.POST("/entries/:id/reverse", h.ReverseEntry)

	g.GET("/reports/trial-balance", h.GetTrialBalance)
	g.GET("/reports/income-statement", h.GetIncomeStatement)
	g.GET("/reports/balance-sheet", h.GetBalanceSheet)
	g.GET("/reports/cash-flow", h.GetCashFlowStatement)
	g.GET("/reports/account-ledger/:id", h.GetAccountLedger)

	g.POST("/closing", h.CloseMonth)
	g.POST("/closing/year", h.CloseYear)
	g.POST("/closing/reopen", h.ReopenPeriod)
	g.GET("/closing/history", h.GetClosingHistory)

	g.POST("/fiscal-periods", h.CreateFiscalPeriod)
	g.GET("/fiscal-periods", h.ListFiscalPeriods)
	g.POST("/fiscal-periods/:id/lock", h.LockFiscalPeriod)

	g.GET("/audit-logs", h.ListAuditLogs)
	g.GET("/audit-logs/:entity_type/:entity_id", h.GetAuditTrail)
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
		return err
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

	activeOnly := c.QueryParam("active_only") == "true"
	var (
		accounts interface{}
		count    int
		err      error
	)

	if activeOnly {
		res, e := h.accountSvc.ListActiveAccounts(ctx)
		err = e
		accounts = res
		count = len(res)
	} else {
		res, e := h.accountSvc.ListAccounts(ctx)
		err = e
		accounts = res
		count = len(res)
	}
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    accounts,
		"count":   count,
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

	if err := h.accountSvc.DeactivateAccount(ctx, accountID); err != nil {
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

	if err := h.validator.ValidateCreateJournalEntryRequest(req); err != nil {
		return err
	}

	entry := domain.NewJournalEntry(req.Date, req.Description)
	if req.Date.IsZero() {
		entry.Date = time.Now()
	}
	entry.Reference = req.Reference
	entry.CreatedBy = req.CreatedBy
	if req.EntryType != "" {
		entry.EntryType = req.EntryType
	}

	for _, l := range req.Lines {
		entry.Lines = append(entry.Lines, domain.EntryLine{
			AccountID:   l.AccountID,
			AccountCode: l.AccountCode,
			AccountName: l.AccountName,
			Debit:       l.Debit,
			Credit:      l.Credit,
			Description: l.Description,
			Reference:   l.Reference,
		})
	}

	var message string
	if req.IsDraft {
		if err := h.ledgerSvc.CreateDraftEntry(ctx, entry); err != nil {
			return err
		}
		message = "Draft journal entry saved successfully"
	} else {
		if err := h.ledgerSvc.PostEntry(ctx, entry); err != nil {
			return err
		}
		message = "Journal entry posted successfully"
	}

	h.logger.InfoWithFields(ctx, message, map[string]interface{}{
		"entry_id":    entry.ID,
		"status":      entry.Status,
		"description": entry.Description,
		"lines_count": len(entry.Lines),
	})

	return c.JSON(http.StatusCreated, map[string]interface{}{
		"success": true,
		"data":    entry,
		"message": message,
	})
}

func (h *AccountingHandler) PostDraftEntry(c echo.Context) error {
	ctx := c.Request().Context()
	entryID := c.Param("id")
	if entryID == "" {
		return errors.NewValidationError("id", "entry ID is required")
	}

	entry, err := h.ledgerSvc.PostDraftEntry(ctx, entryID)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    entry,
		"message": "Draft journal entry posted successfully",
	})
}

func (h *AccountingHandler) ListEntries(c echo.Context) error {
	ctx := c.Request().Context()

	limit := 50
	if limitStr := c.QueryParam("limit"); limitStr != "" {
		l, err := strconv.Atoi(limitStr)
		if err != nil || l < 1 || l > 1000 {
			return errors.NewValidationError("limit", "limit must be an integer between 1 and 1000")
		}
		limit = l
	}

	entries, err := h.accountSvc.GetEntries(ctx)
	if err != nil {
		return err
	}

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

func (h *AccountingHandler) GetTrialBalance(c echo.Context) error {
	ctx := c.Request().Context()

	if dateStr := c.QueryParam("as_of_date"); dateStr != "" {
		parsed, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			return errors.NewValidationError("as_of_date", "invalid date format, expected YYYY-MM-DD")
		}
		asOfEnd := endOfDay(parsed)
		if err := h.validator.ValidateDate(asOfEnd, "as_of_date", true); err != nil {
			return err
		}
		tb, err := h.reporterSvc.GenerateTrialBalance(ctx, asOfEnd)
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, map[string]interface{}{
			"success": true,
			"data":    tb,
		})
	}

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

	var startDate, endDate time.Time

	startStr := c.QueryParam("start_date")
	endStr := c.QueryParam("end_date")
	if startStr != "" || endStr != "" {
		now := time.Now()
		startDate = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
		endDate = endOfDay(now)
		if startStr != "" {
			parsed, err := time.Parse("2006-01-02", startStr)
			if err != nil {
				return errors.NewValidationError("start_date", "invalid date format, expected YYYY-MM-DD")
			}
			startDate = parsed
		}
		if endStr != "" {
			parsed, err := time.Parse("2006-01-02", endStr)
			if err != nil {
				return errors.NewValidationError("end_date", "invalid date format, expected YYYY-MM-DD")
			}
			endDate = endOfDay(parsed)
		}
	} else {
		year := time.Now().Year()
		month := int(time.Now().Month())

		if yearQuery := c.QueryParam("year"); yearQuery != "" {
			y, err := strconv.Atoi(yearQuery)
			if err != nil || y < 1900 || y > 2100 {
				return errors.NewValidationError("year", "year must be between 1900 and 2100")
			}
			year = y
		}

		if monthQuery := c.QueryParam("month"); monthQuery != "" {
			m, err := strconv.Atoi(monthQuery)
			if err != nil || m < 1 || m > 12 {
				return errors.NewValidationError("month", "month must be between 1 and 12")
			}
			month = m
		}

		startDate = time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.Local)
		endDate = endOfDay(time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.Local))
	}

	if err := h.validator.ValidateDate(startDate, "start_date", true); err != nil {
		return err
	}
	if err := h.validator.ValidateDate(endDate, "end_date", true); err != nil {
		return err
	}
	if startDate.After(endDate) {
		return errors.NewValidationError("date_range", "start date must be before end date")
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

	asOfDate := endOfDay(time.Now())
	if dateStr := c.QueryParam("as_of_date"); dateStr != "" {
		parsed, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			return errors.NewValidationError("as_of_date", "invalid date format, expected YYYY-MM-DD")
		}
		asOfDate = endOfDay(parsed)
	}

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

func (h *AccountingHandler) GetCashFlowStatement(c echo.Context) error {
	ctx := c.Request().Context()

	startDate := time.Date(time.Now().Year(), time.Now().Month(), 1, 0, 0, 0, 0, time.Local)
	endDate := endOfDay(time.Now())

	if startStr := c.QueryParam("start_date"); startStr != "" {
		parsed, err := time.Parse("2006-01-02", startStr)
		if err != nil {
			return errors.NewValidationError("start_date", "invalid date format, expected YYYY-MM-DD")
		}
		startDate = parsed
	}
	if endStr := c.QueryParam("end_date"); endStr != "" {
		parsed, err := time.Parse("2006-01-02", endStr)
		if err != nil {
			return errors.NewValidationError("end_date", "invalid date format, expected YYYY-MM-DD")
		}
		endDate = endOfDay(parsed)
	}

	if err := h.validator.ValidateDate(startDate, "start_date", true); err != nil {
		return err
	}
	if err := h.validator.ValidateDate(endDate, "end_date", true); err != nil {
		return err
	}
	if startDate.After(endDate) {
		return errors.NewValidationError("date_range", "start date must be before end date")
	}

	report, err := h.reporterSvc.GenerateCashFlowStatement(ctx, startDate, endDate)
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

	startDate := time.Now().AddDate(0, -1, 0)
	endDate := endOfDay(time.Now())

	if startStr := c.QueryParam("start_date"); startStr != "" {
		parsed, err := time.Parse("2006-01-02", startStr)
		if err != nil {
			return errors.NewValidationError("start_date", "invalid date format, expected YYYY-MM-DD")
		}
		startDate = parsed
	}

	if endStr := c.QueryParam("end_date"); endStr != "" {
		parsed, err := time.Parse("2006-01-02", endStr)
		if err != nil {
			return errors.NewValidationError("end_date", "invalid date format, expected YYYY-MM-DD")
		}
		endDate = endOfDay(parsed)
	}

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

	now := time.Now()
	monthEnd := endOfDay(time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, now.Location()))
	if dateStr := c.QueryParam("month_end"); dateStr != "" {
		parsed, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			return errors.NewValidationError("month_end", "invalid date format, expected YYYY-MM-DD")
		}
		monthEnd = endOfDay(parsed)
	}

	entries, err := h.closingSvc.CloseMonth(ctx, monthEnd)
	if err != nil {
		return err
	}

	h.logger.LogBusinessEvent(ctx, "month_closed", map[string]interface{}{
		"month_end":       monthEnd,
		"closing_entries": entries,
	})

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    entries,
		"message": "Month closed successfully",
	})
}

func (h *AccountingHandler) CloseYear(c echo.Context) error {
	ctx := c.Request().Context()

	now := time.Now()
	yearEnd := endOfDay(time.Date(now.Year(), 12, 31, 0, 0, 0, 0, now.Location()))
	if dateStr := c.QueryParam("year_end"); dateStr != "" {
		parsed, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			return errors.NewValidationError("year_end", "invalid date format, expected YYYY-MM-DD")
		}
		yearEnd = endOfDay(parsed)
	}

	entries, err := h.closingSvc.CloseYear(ctx, yearEnd)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    entries,
		"message": "Year closed successfully",
	})
}

func (h *AccountingHandler) ReopenPeriod(c echo.Context) error {
	ctx := c.Request().Context()

	var req struct {
		PeriodEnd string `json:"period_end"`
		Reason    string `json:"reason"`
	}
	if err := c.Bind(&req); err != nil {
		return errors.NewAppError(errors.ErrCodeInvalidInput, "Invalid request body")
	}

	periodEnd, err := time.Parse("2006-01-02", req.PeriodEnd)
	if err != nil {
		return errors.NewValidationError("period_end", "invalid date format, expected YYYY-MM-DD")
	}

	if err := h.closingSvc.ReopenPeriod(ctx, endOfDay(periodEnd), req.Reason); err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Fiscal period reopened successfully",
	})
}

func (h *AccountingHandler) GetClosingHistory(c echo.Context) error {
	ctx := c.Request().Context()

	startDate := time.Now().AddDate(-1, 0, 0)
	endDate := endOfDay(time.Now())

	if startStr := c.QueryParam("start_date"); startStr != "" {
		parsed, err := time.Parse("2006-01-02", startStr)
		if err != nil {
			return errors.NewValidationError("start_date", "invalid date format, expected YYYY-MM-DD")
		}
		startDate = parsed
	}
	if endStr := c.QueryParam("end_date"); endStr != "" {
		parsed, err := time.Parse("2006-01-02", endStr)
		if err != nil {
			return errors.NewValidationError("end_date", "invalid date format, expected YYYY-MM-DD")
		}
		endDate = endOfDay(parsed)
	}

	history, err := h.closingSvc.GetClosingHistory(ctx, startDate, endDate)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    history,
		"count":   len(history),
	})
}

func (h *AccountingHandler) CreateFiscalPeriod(c echo.Context) error {
	ctx := c.Request().Context()

	var req domain.CreateFiscalPeriodRequest
	if err := c.Bind(&req); err != nil {
		return errors.NewAppError(errors.ErrCodeInvalidInput, "Invalid request body")
	}

	fp, err := h.closingSvc.CreateFiscalPeriod(ctx, req)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusCreated, map[string]interface{}{
		"success": true,
		"data":    fp,
		"message": "Fiscal period created successfully",
	})
}

func (h *AccountingHandler) ListFiscalPeriods(c echo.Context) error {
	ctx := c.Request().Context()

	periods, err := h.closingSvc.ListFiscalPeriods(ctx)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    periods,
		"count":   len(periods),
	})
}

func (h *AccountingHandler) LockFiscalPeriod(c echo.Context) error {
	ctx := c.Request().Context()
	periodID := c.Param("id")
	if periodID == "" {
		return errors.NewValidationError("id", "fiscal period ID is required")
	}

	fp, err := h.closingSvc.LockFiscalPeriod(ctx, periodID)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    fp,
		"message": "Fiscal period locked successfully",
	})
}

func (h *AccountingHandler) ListAuditLogs(c echo.Context) error {
	if h.auditSvc == nil {
		return errors.NewAppError(errors.ErrCodeInternal, "Audit service not configured")
	}
	ctx := c.Request().Context()

	startDate := time.Now().AddDate(0, -1, 0)
	endDate := endOfDay(time.Now())

	if startStr := c.QueryParam("start_date"); startStr != "" {
		parsed, err := time.Parse("2006-01-02", startStr)
		if err != nil {
			return errors.NewValidationError("start_date", "invalid date format, expected YYYY-MM-DD")
		}
		startDate = parsed
	}
	if endStr := c.QueryParam("end_date"); endStr != "" {
		parsed, err := time.Parse("2006-01-02", endStr)
		if err != nil {
			return errors.NewValidationError("end_date", "invalid date format, expected YYYY-MM-DD")
		}
		endDate = endOfDay(parsed)
	}

	filters := map[string]interface{}{
		"entity_type": c.QueryParam("entity_type"),
		"action":      c.QueryParam("action"),
		"user_id":     c.QueryParam("user_id"),
	}
	if limitStr := c.QueryParam("limit"); limitStr != "" {
		l, err := strconv.Atoi(limitStr)
		if err != nil || l < 1 || l > 1000 {
			return errors.NewValidationError("limit", "limit must be an integer between 1 and 1000")
		}
		filters["limit"] = l
	}

	logs, err := h.auditSvc.GetAuditHistory(ctx, startDate, endDate, filters)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    logs,
		"count":   len(logs),
	})
}

func (h *AccountingHandler) GetAuditTrail(c echo.Context) error {
	if h.auditSvc == nil {
		return errors.NewAppError(errors.ErrCodeInternal, "Audit service not configured")
	}
	ctx := c.Request().Context()
	entityType := c.Param("entity_type")
	entityID := c.Param("entity_id")

	logs, err := h.auditSvc.GetAuditTrail(ctx, entityType, entityID)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    logs,
		"count":   len(logs),
	})
}

func endOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999999999, t.Location())
}
