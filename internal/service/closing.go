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
)

type ClosingService struct {
	store         *repo.Store
	ledgerService *LedgerService
	logger        *logger.Logger
}

func NewClosingService(store *repo.Store, ledgerService *LedgerService, logger *logger.Logger) *ClosingService {
	return &ClosingService{
		store:         store,
		ledgerService: ledgerService,
		logger:        logger,
	}
}

func (cs *ClosingService) CloseMonth(ctx context.Context, monthEnd time.Time) ([]*domain.JournalEntry, error) {
	startTime := time.Now()
	
	cs.logger.InfoWithFields(ctx, "Starting month-end closing process", map[string]interface{}{
		"month_end": monthEnd,
	})

	// Validate month-end date
	if monthEnd.After(time.Now()) {
		return nil, errors.NewBusinessRuleError(
			"future_period_close",
			"Cannot close future periods",
		).WithDetail("month_end", monthEnd)
	}

	// Get all accounts
	accounts, err := cs.store.Queries().ListAccounts(ctx)
	if err != nil {
		cs.logger.LogError(ctx, err, "Failed to retrieve accounts for closing")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to retrieve accounts for closing",
			err,
		)
	}

	var totalRevenue, totalExpenses float64
	var revenueAccounts, expenseAccounts []db.Account

	// Categorize accounts and calculate totals
	for _, acc := range accounts {
		balance := fromCents(acc.Balance)
		switch acc.Type {
		case string(domain.Revenue):
			revenueAccounts = append(revenueAccounts, acc)
			totalRevenue += balance
		case string(domain.Expense):
			expenseAccounts = append(expenseAccounts, acc)
			totalExpenses += balance
		}
	}

	netProfit := totalRevenue - totalExpenses
	
	cs.logger.InfoWithFields(ctx, "Calculated closing amounts", map[string]interface{}{
		"total_revenue":    totalRevenue,
		"total_expenses":   totalExpenses,
		"net_profit":       netProfit,
		"revenue_accounts": len(revenueAccounts),
		"expense_accounts": len(expenseAccounts),
	})

	// Check if there's anything to close
	if netProfit == 0 && len(revenueAccounts) == 0 && len(expenseAccounts) == 0 {
		return nil, errors.NewBusinessRuleError(
			"no_accounts_to_close",
			"No temporary accounts to close",
		)
	}

	// Find retained earnings account
	var retainedEarningsAccount *db.Account
	for i, acc := range accounts {
		if strings.Contains(strings.ToLower(acc.Name), "retained earnings") {
			retainedEarningsAccount = &accounts[i]
			break
		}
	}

	if retainedEarningsAccount == nil {
		return nil, errors.NewBusinessRuleError(
			"retained_earnings_not_found",
			"Retained earnings account not found - required for closing entries",
		)
	}

	var closingEntries []*domain.JournalEntry

	// Create closing entry for revenue and expense accounts
	if len(revenueAccounts) > 0 || len(expenseAccounts) > 0 {
		closingEntry := domain.NewJournalEntry(monthEnd, "Monthly closing entry - Revenue & Expenses")
		closingEntry.Status = domain.EntryStatusPosted

		// Close revenue accounts (debit revenue, credit retained earnings)
		for _, acc := range revenueAccounts {
			balance := fromCents(acc.Balance)
			if balance > 0 {
				closingEntry.Lines = append(closingEntry.Lines, domain.EntryLine{
					AccountID:   acc.ID.String(),
					AccountName: acc.Name,
					Debit:       balance,
					Description: fmt.Sprintf("Close %s to retained earnings", acc.Name),
				})
			}
		}

		// Close expense accounts (credit expense, debit retained earnings)
		for _, acc := range expenseAccounts {
			balance := fromCents(acc.Balance)
			if balance > 0 {
				closingEntry.Lines = append(closingEntry.Lines, domain.EntryLine{
					AccountID:   acc.ID.String(),
					AccountName: acc.Name,
					Credit:      balance,
					Description: fmt.Sprintf("Close %s to retained earnings", acc.Name),
				})
			}
		}

		// Add retained earnings line
		if netProfit > 0 {
			closingEntry.Lines = append(closingEntry.Lines, domain.EntryLine{
				AccountID:   retainedEarningsAccount.ID.String(),
				AccountName: retainedEarningsAccount.Name,
				Credit:      netProfit,
				Description: "Net profit for the period",
			})
		} else if netProfit < 0 {
			closingEntry.Lines = append(closingEntry.Lines, domain.EntryLine{
				AccountID:   retainedEarningsAccount.ID.String(),
				AccountName: retainedEarningsAccount.Name,
				Debit:       -netProfit, // Convert negative to positive debit
				Description: "Net loss for the period",
			})
		}

		// Validate and post the closing entry
		if err := closingEntry.Validate(); err != nil {
			cs.logger.LogError(ctx, err, "Closing entry validation failed")
			return nil, errors.NewAppErrorWithCause(
				errors.ErrCodeValidation,
				"Closing entry validation failed",
				err,
			)
		}

		if err := cs.ledgerService.PostEntry(ctx, closingEntry); err != nil {
			cs.logger.LogError(ctx, err, "Failed to post closing entry")
			return nil, errors.NewAppErrorWithCause(
				errors.ErrCodeDatabase,
				"Failed to post closing entry",
				err,
			)
		}

		closingEntries = append(closingEntries, closingEntry)
	}

	// Log successful completion
	duration := time.Since(startTime)
	cs.logger.LogBusinessEvent(ctx, "month_closed", map[string]interface{}{
		"month_end":        monthEnd,
		"net_profit":       netProfit,
		"revenue_accounts": len(revenueAccounts),
		"expense_accounts": len(expenseAccounts),
		"closing_entries":  len(closingEntries),
	})

	cs.logger.LogPerformance(ctx, "close_month", duration, map[string]interface{}{
		"accounts_processed": len(accounts),
		"entries_created":    len(closingEntries),
	})

	return closingEntries, nil
}

func (cs *ClosingService) CloseYear(ctx context.Context, yearEnd time.Time) ([]*domain.JournalEntry, error) {
	// TODO: Implement year-end closing
	cs.logger.LogBusinessEvent(ctx, "year_close_attempted", map[string]interface{}{
		"year_end": yearEnd,
	})

	return nil, errors.NewAppError(errors.ErrCodeInternal, "Year-end closing not yet implemented")
}

func (cs *ClosingService) ReopenPeriod(ctx context.Context, periodEnd time.Time, reason string) error {
	// TODO: Implement period reopening
	cs.logger.LogBusinessEvent(ctx, "period_reopen_attempted", map[string]interface{}{
		"period_end": periodEnd,
		"reason":     reason,
	})

	return errors.NewAppError(errors.ErrCodeInternal, "Period reopening not yet implemented")
}

func (cs *ClosingService) GetClosingHistory(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error) {
	// TODO: Implement closing history retrieval
	return nil, errors.NewAppError(errors.ErrCodeInternal, "Closing history not yet implemented")
}