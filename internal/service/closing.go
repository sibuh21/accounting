package service

import (
	"accounting/internal/domain"
	"accounting/internal/errors"
	"accounting/internal/logger"
	"accounting/internal/repo"
	"accounting/internal/repo/db"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type ClosingService struct {
	store         repo.DataStore
	ledgerService *LedgerService
	logger        *logger.Logger
	auditSvc      *AuditService
}

func NewClosingService(store repo.DataStore, ledgerService *LedgerService, logger *logger.Logger, auditSvc ...*AuditService) *ClosingService {
	cs := &ClosingService{
		store:         store,
		ledgerService: ledgerService,
		logger:        logger,
	}
	if len(auditSvc) > 0 {
		cs.auditSvc = auditSvc[0]
	}
	return cs
}

func (cs *ClosingService) CloseMonth(ctx context.Context, monthEnd time.Time) ([]*domain.JournalEntry, error) {
	return cs.closePeriod(ctx, monthEnd, domain.PeriodTypeMonth, false)
}

// CloseYear performs year-end closing: closes all revenue, expense, and drawing/dividend
// temporary accounts into Retained Earnings and marks the fiscal year as closed.
func (cs *ClosingService) CloseYear(ctx context.Context, yearEnd time.Time) ([]*domain.JournalEntry, error) {
	return cs.closePeriod(ctx, yearEnd, domain.PeriodTypeYear, true)
}

func (cs *ClosingService) closePeriod(ctx context.Context, periodEnd time.Time, periodType domain.FiscalPeriodType, closeDrawings bool) ([]*domain.JournalEntry, error) {
	startTime := time.Now()

	cs.logger.InfoWithFields(ctx, "Starting period closing process", map[string]interface{}{
		"period_end":  periodEnd,
		"period_type": periodType,
	})

	if periodEnd.After(time.Now().AddDate(0, 0, 1)) {
		return nil, errors.NewBusinessRuleError(
			"future_period_close",
			"Cannot close future periods",
		).WithDetail("period_end", periodEnd)
	}

	// Prevent double-closing if a closed/locked fiscal period already covers periodEnd
	if existingPeriod, err := cs.store.Queries().GetFiscalPeriodForDate(ctx, toPgTimestamptz(periodEnd)); err == nil {
		if existingPeriod.Status == string(domain.PeriodStatusClosed) || existingPeriod.Status == string(domain.PeriodStatusLocked) {
			return nil, errors.NewBusinessRuleError(
				"period_already_closed",
				fmt.Sprintf("Fiscal period '%s' is already %s", existingPeriod.Name, existingPeriod.Status),
			).WithDetail("period_id", existingPeriod.ID.String()).
				WithDetail("status", existingPeriod.Status)
		}
	}

	// Calculate balances strictly as of periodEnd (respecting earlier entries only)
	asOfBalances, err := cs.store.Queries().GetAccountBalancesAsOfDate(ctx, toPgTimestamptz(periodEnd))
	if err != nil {
		cs.logger.LogError(ctx, err, "Failed to retrieve account balances for closing")
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to retrieve accounts for closing", err)
	}

	var retainedEarnings *db.GetAccountBalancesAsOfDateRow
	var totalRevenueCents, totalExpenseCents, totalDrawingCents int64
	var revenueAccounts, expenseAccounts, drawingAccounts []db.GetAccountBalancesAsOfDateRow

	for i := range asOfBalances {
		acc := asOfBalances[i]
		if acc.Code == "3100" || strings.Contains(strings.ToLower(acc.Name), "retained earnings") {
			retainedEarnings = &asOfBalances[i]
		}

		switch acc.Type {
		case string(domain.Revenue):
			netCents := acc.TotalCredit - acc.TotalDebit
			if netCents != 0 {
				revenueAccounts = append(revenueAccounts, acc)
				totalRevenueCents += netCents
			}
		case string(domain.Expense):
			netCents := acc.TotalDebit - acc.TotalCredit
			if netCents != 0 {
				expenseAccounts = append(expenseAccounts, acc)
				totalExpenseCents += netCents
			}
		case string(domain.Equity):
			if closeDrawings && isDrawingAccount(acc.Code, acc.Name) {
				// Drawings have debit-normal balance (debit - credit)
				netDebitCents := acc.TotalDebit - acc.TotalCredit
				if netDebitCents != 0 {
					drawingAccounts = append(drawingAccounts, acc)
					totalDrawingCents += netDebitCents
				}
			}
		}
	}

	if retainedEarnings == nil {
		return nil, errors.NewBusinessRuleError(
			"retained_earnings_not_found",
			"Retained earnings account not found - required for closing entries",
		)
	}

	var closingEntries []*domain.JournalEntry

	// 1. Close Revenue & Expense accounts to Retained Earnings
	if len(revenueAccounts) > 0 || len(expenseAccounts) > 0 {
		netProfitCents := totalRevenueCents - totalExpenseCents
		label := "Monthly closing entry - Revenue & Expenses"
		refPrefix := "CLOSE-M"
		if periodType == domain.PeriodTypeYear {
			label = "Year-end closing entry - Revenue & Expenses"
			refPrefix = "CLOSE-Y"
		}

		closingEntry := domain.NewJournalEntry(periodEnd, label)
		closingEntry.EntryType = domain.EntryTypeClosing
		closingEntry.Reference = fmt.Sprintf("%s-%s", refPrefix, periodEnd.Format("20060102"))

		for _, acc := range revenueAccounts {
			netCents := acc.TotalCredit - acc.TotalDebit
			if netCents > 0 {
				closingEntry.Lines = append(closingEntry.Lines, domain.EntryLine{
					AccountID:   acc.ID.String(),
					AccountCode: acc.Code,
					AccountName: acc.Name,
					Debit:       fromCents(netCents),
					Description: fmt.Sprintf("Close %s to retained earnings", acc.Name),
				})
			} else if netCents < 0 {
				// Contra-revenue account (net debit balance) -> credit to zero out
				closingEntry.Lines = append(closingEntry.Lines, domain.EntryLine{
					AccountID:   acc.ID.String(),
					AccountCode: acc.Code,
					AccountName: acc.Name,
					Credit:      fromCents(-netCents),
					Description: fmt.Sprintf("Close contra-revenue %s to retained earnings", acc.Name),
				})
			}
		}

		for _, acc := range expenseAccounts {
			netCents := acc.TotalDebit - acc.TotalCredit
			if netCents > 0 {
				closingEntry.Lines = append(closingEntry.Lines, domain.EntryLine{
					AccountID:   acc.ID.String(),
					AccountCode: acc.Code,
					AccountName: acc.Name,
					Credit:      fromCents(netCents),
					Description: fmt.Sprintf("Close %s to retained earnings", acc.Name),
				})
			} else if netCents < 0 {
				// Contra-expense / rebate account (net credit balance) -> debit to zero out
				closingEntry.Lines = append(closingEntry.Lines, domain.EntryLine{
					AccountID:   acc.ID.String(),
					AccountCode: acc.Code,
					AccountName: acc.Name,
					Debit:       fromCents(-netCents),
					Description: fmt.Sprintf("Close contra-expense %s to retained earnings", acc.Name),
				})
			}
		}

		// Balance into Retained Earnings unless netProfit == 0
		if netProfitCents > 0 {
			closingEntry.Lines = append(closingEntry.Lines, domain.EntryLine{
				AccountID:   retainedEarnings.ID.String(),
				AccountCode: retainedEarnings.Code,
				AccountName: retainedEarnings.Name,
				Credit:      fromCents(netProfitCents),
				Description: "Net profit for the period",
			})
		} else if netProfitCents < 0 {
			closingEntry.Lines = append(closingEntry.Lines, domain.EntryLine{
				AccountID:   retainedEarnings.ID.String(),
				AccountCode: retainedEarnings.Code,
				AccountName: retainedEarnings.Name,
				Debit:       fromCents(-netProfitCents),
				Description: "Net loss for the period",
			})
		}

		if err := cs.ledgerService.PostEntry(ctx, closingEntry); err != nil {
			return nil, err
		}
		closingEntries = append(closingEntries, closingEntry)
	}

	// 2. For year-end closing, also close Owner's Drawings/Dividends to Retained Earnings
	if closeDrawings && len(drawingAccounts) > 0 && totalDrawingCents != 0 {
		drawClosing := domain.NewJournalEntry(periodEnd, "Year-end closing entry - Owner's Drawings")
		drawClosing.EntryType = domain.EntryTypeClosing
		drawClosing.Reference = fmt.Sprintf("CLOSE-DRAW-%s", periodEnd.Format("20060102"))

		for _, acc := range drawingAccounts {
			netDebitCents := acc.TotalDebit - acc.TotalCredit
			if netDebitCents > 0 {
				drawClosing.Lines = append(drawClosing.Lines, domain.EntryLine{
					AccountID:   acc.ID.String(),
					AccountCode: acc.Code,
					AccountName: acc.Name,
					Credit:      fromCents(netDebitCents),
					Description: fmt.Sprintf("Close %s to retained earnings", acc.Name),
				})
			} else if netDebitCents < 0 {
				drawClosing.Lines = append(drawClosing.Lines, domain.EntryLine{
					AccountID:   acc.ID.String(),
					AccountCode: acc.Code,
					AccountName: acc.Name,
					Debit:       fromCents(-netDebitCents),
					Description: fmt.Sprintf("Close %s to retained earnings", acc.Name),
				})
			}
		}

		if totalDrawingCents > 0 {
			drawClosing.Lines = append(drawClosing.Lines, domain.EntryLine{
				AccountID:   retainedEarnings.ID.String(),
				AccountCode: retainedEarnings.Code,
				AccountName: retainedEarnings.Name,
				Debit:       fromCents(totalDrawingCents),
				Description: "Close owner's drawings to retained earnings",
			})
		} else {
			drawClosing.Lines = append(drawClosing.Lines, domain.EntryLine{
				AccountID:   retainedEarnings.ID.String(),
				AccountCode: retainedEarnings.Code,
				AccountName: retainedEarnings.Name,
				Credit:      fromCents(-totalDrawingCents),
				Description: "Close owner's drawings adjustment to retained earnings",
			})
		}

		if err := cs.ledgerService.PostEntry(ctx, drawClosing); err != nil {
			return nil, err
		}
		closingEntries = append(closingEntries, drawClosing)
	}

	// Mark or create the fiscal period as closed so subsequent postings to this period are blocked
	if err := cs.markPeriodClosed(ctx, periodEnd, periodType); err != nil {
		return nil, err
	}

	duration := time.Since(startTime)
	cs.logger.LogBusinessEvent(ctx, "period_closed", map[string]interface{}{
		"period_end":       periodEnd,
		"period_type":      periodType,
		"net_profit":       fromCents(totalRevenueCents - totalExpenseCents),
		"revenue_accounts": len(revenueAccounts),
		"expense_accounts": len(expenseAccounts),
		"closing_entries":  len(closingEntries),
	})

	cs.logger.LogPerformance(ctx, "close_period", duration, map[string]interface{}{
		"accounts_processed": len(asOfBalances),
		"entries_created":    len(closingEntries),
	})

	return closingEntries, nil
}

// ReopenPeriod reopens a previously closed (not locked) fiscal period and reverses
// any closing journal entries posted on that period's closing date.
func (cs *ClosingService) ReopenPeriod(ctx context.Context, periodEnd time.Time, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return errors.NewValidationError("reason", "reopen reason is required")
	}

	period, err := cs.store.Queries().GetFiscalPeriodForDate(ctx, toPgTimestamptz(periodEnd))
	if err != nil {
		if isNotFoundError(err) {
			return errors.NewAppError(errors.ErrCodeNotFound, "No fiscal period found for the specified date").
				WithDetail("period_end", periodEnd)
		}
		return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to look up fiscal period", err)
	}

	if period.Status == string(domain.PeriodStatusLocked) {
		return errors.NewBusinessRuleError(
			"period_locked",
			fmt.Sprintf("Fiscal period '%s' is locked and cannot be reopened", period.Name),
		).WithDetail("period_id", period.ID.String())
	}

	if period.Status == string(domain.PeriodStatusOpen) {
		return errors.NewBusinessRuleError(
			"period_already_open",
			fmt.Sprintf("Fiscal period '%s' is already open", period.Name),
		).WithDetail("period_id", period.ID.String())
	}

	// Reopen the period first so reversing the closing entry is permitted inside the period
	if _, err := cs.store.Queries().UpdateFiscalPeriodStatus(ctx, db.UpdateFiscalPeriodStatusParams{
		ID:       period.ID,
		Status:   string(domain.PeriodStatusOpen),
		ClosedAt: pgtype.Timestamptz{},
	}); err != nil {
		return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to reopen fiscal period", err)
	}

	// Reverse any posted closing entries belonging to this period
	closingEntries, err := cs.store.Queries().ListClosingEntries(ctx, db.ListClosingEntriesParams{
		Date:   period.StartDate,
		Date_2: period.EndDate,
	})
	if err != nil {
		return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to look up closing entries", err)
	}

	for _, ce := range closingEntries {
		if ce.Status == string(domain.EntryStatusPosted) {
			if _, err := cs.ledgerService.ReverseEntry(ctx, ce.ID.String(), fmt.Sprintf("Period reopened: %s", reason)); err != nil {
				return err
			}
		}
	}

	if cs.auditSvc != nil {
		al := domain.NewAuditLog("fiscal_period", period.ID.String(), domain.AuditActionUpdate, "").
			WithChanges(
				map[string]interface{}{"status": period.Status},
				map[string]interface{}{"status": string(domain.PeriodStatusOpen), "reason": reason},
			)
		_ = cs.auditSvc.LogAuditEvent(ctx, al)
	}

	cs.logger.LogBusinessEvent(ctx, "period_reopened", map[string]interface{}{
		"period_id":   period.ID.String(),
		"period_name": period.Name,
		"period_end":  periodEnd,
		"reason":      reason,
	})

	return nil
}

// GetClosingHistory returns closed/locked fiscal periods and closing entries in [startDate, endDate].
func (cs *ClosingService) GetClosingHistory(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error) {
	if startDate.After(endDate) {
		return nil, errors.NewValidationError("date_range", "start date must be before end date")
	}

	entries, err := cs.store.Queries().ListClosingEntries(ctx, db.ListClosingEntriesParams{
		Date:   toPgTimestamptz(startDate),
		Date_2: toPgTimestamptz(endDate),
	})
	if err != nil {
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to retrieve closing history", err)
	}

	history := make([]map[string]interface{}, 0, len(entries))
	for _, e := range entries {
		history = append(history, map[string]interface{}{
			"entry_id":    e.ID.String(),
			"date":        e.Date.Time,
			"description": e.Description,
			"reference":   fromPgText(e.Reference),
			"status":      e.Status,
			"created_at":  e.CreatedAt.Time,
		})
	}

	return history, nil
}

// CreateFiscalPeriod creates a formal open fiscal period.
func (cs *ClosingService) CreateFiscalPeriod(ctx context.Context, req domain.CreateFiscalPeriodRequest) (*db.FiscalPeriod, error) {
	if err := req.Validate(); err != nil {
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeValidation, "Fiscal period validation failed", err)
	}

	fp, err := cs.store.Queries().CreateFiscalPeriod(ctx, db.CreateFiscalPeriodParams{
		Name:      strings.TrimSpace(req.Name),
		Type:      string(req.Type),
		StartDate: toPgTimestamptz(req.StartDate),
		EndDate:   toPgTimestamptz(req.EndDate),
		Status:    string(domain.PeriodStatusOpen),
	})
	if err != nil {
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to create fiscal period", err)
	}

	return &fp, nil
}

// ListFiscalPeriods lists all fiscal periods ordered by start date descending.
func (cs *ClosingService) ListFiscalPeriods(ctx context.Context) ([]db.FiscalPeriod, error) {
	periods, err := cs.store.Queries().ListFiscalPeriods(ctx)
	if err != nil {
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to list fiscal periods", err)
	}
	return periods, nil
}

// LockFiscalPeriod permanently locks a closed fiscal period so it cannot be reopened.
func (cs *ClosingService) LockFiscalPeriod(ctx context.Context, periodID string) (*db.FiscalPeriod, error) {
	id, err := parseUUID(periodID)
	if err != nil {
		return nil, errors.NewValidationError("id", "invalid fiscal period ID format")
	}

	fp, err := cs.store.Queries().GetFiscalPeriod(ctx, id)
	if err != nil {
		if isNotFoundError(err) {
			return nil, errors.NewAppError(errors.ErrCodeNotFound, "Fiscal period not found")
		}
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to retrieve fiscal period", err)
	}
	if fp.Status != string(domain.PeriodStatusClosed) {
		return nil, errors.NewBusinessRuleError("period_not_closed", "Only closed fiscal periods can be locked")
	}

	updated, err := cs.store.Queries().UpdateFiscalPeriodStatus(ctx, db.UpdateFiscalPeriodStatusParams{
		ID:       id,
		Status:   string(domain.PeriodStatusLocked),
		ClosedAt: fp.ClosedAt,
	})
	if err != nil {
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to lock fiscal period", err)
	}
	return &updated, nil
}

func (cs *ClosingService) markPeriodClosed(ctx context.Context, periodEnd time.Time, periodType domain.FiscalPeriodType) error {
	now := time.Now().UTC()
	existing, err := cs.store.Queries().GetFiscalPeriodForDate(ctx, toPgTimestamptz(periodEnd))
	if err == nil && existing.ID != uuid.Nil {
		_, err = cs.store.Queries().UpdateFiscalPeriodStatus(ctx, db.UpdateFiscalPeriodStatusParams{
			ID:       existing.ID,
			Status:   string(domain.PeriodStatusClosed),
			ClosedAt: toPgTimestamptz(now),
		})
		if err != nil {
			return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to update fiscal period status", err)
		}
		return nil
	}

	var start time.Time
	var name string
	if periodType == domain.PeriodTypeYear {
		start = time.Date(periodEnd.Year(), 1, 1, 0, 0, 0, 0, periodEnd.Location())
		name = fmt.Sprintf("FY %d", periodEnd.Year())
	} else {
		start = time.Date(periodEnd.Year(), periodEnd.Month(), 1, 0, 0, 0, 0, periodEnd.Location())
		name = periodEnd.Format("January 2006")
	}
	end := time.Date(periodEnd.Year(), periodEnd.Month(), periodEnd.Day(), 23, 59, 59, 999999999, periodEnd.Location())

	fp, err := cs.store.Queries().CreateFiscalPeriod(ctx, db.CreateFiscalPeriodParams{
		Name:      name,
		Type:      string(periodType),
		StartDate: toPgTimestamptz(start),
		EndDate:   toPgTimestamptz(end),
		Status:    string(domain.PeriodStatusClosed),
	})
	if err != nil {
		return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to create closed fiscal period", err)
	}

	if _, err := cs.store.Queries().UpdateFiscalPeriodStatus(ctx, db.UpdateFiscalPeriodStatusParams{
		ID:       fp.ID,
		Status:   string(domain.PeriodStatusClosed),
		ClosedAt: toPgTimestamptz(now),
	}); err != nil {
		return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to set fiscal period closed timestamp", err)
	}

	if cs.auditSvc != nil {
		al := domain.NewAuditLog("fiscal_period", fp.ID.String(), domain.AuditActionClose, "").
			WithChanges(nil, map[string]interface{}{"name": name, "type": periodType, "status": "closed"})
		_ = cs.auditSvc.LogAuditEvent(ctx, al)
	}
	return nil
}

func isDrawingAccount(code, name string) bool {
	lower := strings.ToLower(name)
	return code == "3200" || strings.Contains(lower, "draw") || strings.Contains(lower, "dividend")
}
