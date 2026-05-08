package service

import (
	"accounting/internal/domain"
	"accounting/internal/errors"
	"accounting/internal/logger"
	"accounting/internal/repo"
	"accounting/internal/repo/db"
	"accounting/internal/validation"
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type LedgerService struct {
	store     *repo.Store
	validator *validation.Validator
	logger    *logger.Logger
}

func NewLedgerService(store *repo.Store, validator *validation.Validator, logger *logger.Logger) *LedgerService {
	return &LedgerService{
		store:     store,
		validator: validator,
		logger:    logger,
	}
}

func (ls *LedgerService) PostEntry(ctx context.Context, entry *domain.JournalEntry) error {
	startTime := time.Now()
	
	// Validate entry
	if err := entry.Validate(); err != nil {
		ls.logger.WarnWithFields(ctx, "Journal entry validation failed", map[string]interface{}{
			"entry_id":    entry.ID,
			"description": entry.Description,
			"lines_count": len(entry.Lines),
		})
		return errors.NewAppErrorWithCause(errors.ErrCodeValidation, "Journal entry validation failed", err)
	}

	// Validate fiscal period
	if err := ls.validator.ValidateFiscalPeriod(entry.Date); err != nil {
		return err
	}

	// Validate each line and collect account information
	accountCache := make(map[string]*db.Account)
	
	for i, line := range entry.Lines {
		// Validate line amounts
		if err := ls.validator.ValidateAmount(line.Debit, fmt.Sprintf("lines[%d].debit", i)); err != nil {
			return err
		}
		if err := ls.validator.ValidateAmount(line.Credit, fmt.Sprintf("lines[%d].credit", i)); err != nil {
			return err
		}

		// Resolve and cache account
		var acc *db.Account
		
		if line.AccountID != "" {
			if cachedAcc, exists := accountCache[line.AccountID]; exists {
				acc = cachedAcc
			} else {
				accID, parseErr := uuid.Parse(line.AccountID)
				if parseErr != nil {
					return errors.NewValidationError(
						fmt.Sprintf("lines[%d].account_id", i),
						"invalid account ID format",
					)
				}
				
				dbAcc, getErr := ls.store.Queries().GetAccount(ctx, accID)
				if getErr != nil {
					if isNotFoundError(getErr) {
						return errors.ErrAccountNotFound.WithDetail("account_id", line.AccountID)
					}
					return errors.NewAppErrorWithCause(
						errors.ErrCodeDatabase,
						"Failed to retrieve account",
						getErr,
					)
				}
				acc = &dbAcc
				accountCache[line.AccountID] = acc
			}
		} else if line.AccountName != "" {
			if cachedAcc, exists := accountCache[line.AccountName]; exists {
				acc = cachedAcc
			} else {
				dbAcc, getErr := ls.store.Queries().GetAccountByCode(ctx, line.AccountName)
				if getErr != nil {
					if isNotFoundError(getErr) {
						return errors.ErrAccountNotFound.WithDetail("account_name", line.AccountName)
					}
					return errors.NewAppErrorWithCause(
						errors.ErrCodeDatabase,
						"Failed to retrieve account by name",
						getErr,
					)
				}
				acc = &dbAcc
				accountCache[line.AccountName] = acc
			}
		} else {
			return errors.NewValidationError(
				fmt.Sprintf("lines[%d]", i),
				"either account_id or account_name is required",
			)
		}

		// Validate account balance changes
		currentBalance := fromCents(acc.Balance)
		changeAmount := line.Credit - line.Debit
		if acc.NormalBalance == "debit" {
			changeAmount = line.Debit - line.Credit
		}
		
		accountType := domain.AccountType(acc.Type)
		if err := ls.validator.ValidateAccountBalance(currentBalance, changeAmount, accountType); err != nil {
			return err
		}
	}

	// Post the entry in a transaction
	err := ls.store.ExecTx(ctx, func(q *db.Queries) error {
		// Create journal entry
		je, err := q.CreateJournalEntry(ctx, db.CreateJournalEntryParams{
			Date:        pgtype.Timestamptz{Time: entry.Date, Valid: true},
			Description: entry.Description,
		})
		if err != nil {
			return fmt.Errorf("failed to create journal entry: %w", err)
		}

		// Create entry lines and update account balances
		for _, line := range entry.Lines {
			var accID uuid.UUID
			var acc *db.Account
			
			// Get account (from cache or resolve)
			if line.AccountID != "" {
				acc = accountCache[line.AccountID]
				accID = acc.ID
			} else {
				acc = accountCache[line.AccountName]
				accID = acc.ID
			}

			// Create entry line
			_, err = q.CreateEntryLine(ctx, db.CreateEntryLineParams{
				JournalEntryID: je.ID,
				AccountID:      accID,
				Debit:          toCents(line.Debit),
				Credit:         toCents(line.Credit),
			})
			if err != nil {
				return fmt.Errorf("failed to create entry line: %w", err)
			}

			// Calculate balance change
			delta := 0.0
			if acc.NormalBalance == "debit" {
				delta = line.Debit - line.Credit
			} else {
				delta = line.Credit - line.Debit
			}

			// Update account balance
			err = q.UpdateAccountBalance(ctx, db.UpdateAccountBalanceParams{
				ID:      accID,
				Balance: toCents(delta),
			})
			if err != nil {
				return fmt.Errorf("failed to update account balance: %w", err)
			}
		}
		
		return nil
	})

	if err != nil {
		ls.logger.LogError(ctx, err, "Failed to post journal entry",
			"entry_id", entry.ID,
			"description", entry.Description,
		)
		return errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to post journal entry",
			err,
		)
	}

	// Log successful posting
	duration := time.Since(startTime)
	ls.logger.LogBusinessEvent(ctx, "journal_entry_posted", map[string]interface{}{
		"entry_id":      entry.ID,
		"description":   entry.Description,
		"lines_count":   len(entry.Lines),
		"total_debit":   entry.GetTotalDebits(),
		"total_credit":  entry.GetTotalCredits(),
		"entry_date":    entry.Date,
	})

	ls.logger.LogPerformance(ctx, "post_journal_entry", duration, map[string]interface{}{
		"lines_count": len(entry.Lines),
		"accounts_affected": len(accountCache),
	})

	return nil
}

func (ls *LedgerService) GetTrialBalance(ctx context.Context) (map[string]interface{}, error) {
	startTime := time.Now()
	
	accounts, err := ls.store.Queries().GetTrialBalance(ctx)
	if err != nil {
		ls.logger.LogError(ctx, err, "Failed to get trial balance")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to retrieve trial balance",
			err,
		)
	}

	var totalDebits, totalCredits float64
	rows := []map[string]interface{}{}

	for _, acc := range accounts {
		balance := fromCents(acc.Balance)
		if acc.NormalBalance == "debit" {
			totalDebits += balance
		} else {
			totalCredits += balance
		}

		rows = append(rows, map[string]interface{}{
			"code":    acc.Code,
			"name":    acc.Name,
			"type":    acc.Type,
			"balance": balance,
		})
	}

	isBalanced := fmt.Sprintf("%.2f", totalDebits) == fmt.Sprintf("%.2f", totalCredits)
	
	result := map[string]interface{}{
		"accounts":      rows,
		"total_debits":  totalDebits,
		"total_credits": totalCredits,
		"is_balanced":   isBalanced,
		"generated_at":  time.Now(),
	}

	// Log performance and business event
	duration := time.Since(startTime)
	ls.logger.LogPerformance(ctx, "generate_trial_balance", duration, map[string]interface{}{
		"accounts_count": len(accounts),
		"is_balanced":    isBalanced,
	})

	if !isBalanced {
		ls.logger.WarnWithFields(ctx, "Trial balance is not balanced", map[string]interface{}{
			"total_debits":  totalDebits,
			"total_credits": totalCredits,
			"difference":    totalDebits - totalCredits,
		})
	}

	return result, nil
}

func (ls *LedgerService) ReverseEntry(ctx context.Context, entryID string, reason string) error {
	// TODO: Implement entry reversal
	// This would create a new journal entry with opposite amounts
	
	ls.logger.LogBusinessEvent(ctx, "journal_entry_reversal_attempted", map[string]interface{}{
		"original_entry_id": entryID,
		"reason":           reason,
	})

	return errors.NewAppError(errors.ErrCodeInternal, "Entry reversal not yet implemented")
}

func (ls *LedgerService) GetAccountLedger(ctx context.Context, accountID string, startDate, endDate time.Time) (map[string]interface{}, error) {
	// TODO: Implement account ledger report
	// This would show all transactions for a specific account within a date range
	
	return nil, errors.NewAppError(errors.ErrCodeInternal, "Account ledger not yet implemented")
}
