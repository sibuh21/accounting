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
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type LedgerService struct {
	store     repo.DataStore
	validator *validation.Validator
	logger    *logger.Logger
	auditSvc  *AuditService
}

func NewLedgerService(store repo.DataStore, validator *validation.Validator, logger *logger.Logger, auditSvc ...*AuditService) *LedgerService {
	ls := &LedgerService{
		store:     store,
		validator: validator,
		logger:    logger,
	}
	if len(auditSvc) > 0 {
		ls.auditSvc = auditSvc[0]
	}
	return ls
}

func (ls *LedgerService) PostEntry(ctx context.Context, entry *domain.JournalEntry) error {
	startTime := time.Now()

	if entry.Date.IsZero() {
		entry.Date = time.Now()
	}
	if entry.EntryType == "" {
		entry.EntryType = domain.EntryTypeStandard
	}

	if err := entry.Validate(); err != nil {
		ls.logger.WarnWithFields(ctx, "Journal entry validation failed", map[string]interface{}{
			"entry_id":    entry.ID,
			"description": entry.Description,
			"lines_count": len(entry.Lines),
		})
		return errors.NewAppErrorWithCause(errors.ErrCodeValidation, "Journal entry validation failed", err)
	}

	if err := ls.validator.ValidateDate(entry.Date, "date", false); err != nil {
		return err
	}

	if err := ls.validator.ValidateFiscalPeriod(entry.Date); err != nil {
		return err
	}

	for i, line := range entry.Lines {
		if err := ls.validator.ValidateAmount(line.Debit, fmt.Sprintf("lines[%d].debit", i)); err != nil {
			return err
		}
		if err := ls.validator.ValidateAmount(line.Credit, fmt.Sprintf("lines[%d].credit", i)); err != nil {
			return err
		}
	}

	affectedAccountsCount := 0

	err := ls.store.ExecTx(ctx, func(q db.Querier) error {
		// Enforce fiscal period status if a period covers entry.Date
		if err := ls.ensureFiscalPeriodOpen(ctx, q, entry.Date); err != nil {
			return err
		}

		// Resolve all line accounts and collect unique UUIDs to lock in deterministic order
		resolvedIDs := make([]uuid.UUID, len(entry.Lines))
		uniqueIDMap := make(map[uuid.UUID]struct{})

		for i, line := range entry.Lines {
			accID, err := ls.resolveAccountIDInTx(ctx, q, line, i)
			if err != nil {
				return err
			}
			resolvedIDs[i] = accID
			uniqueIDMap[accID] = struct{}{}
		}

		sortedIDs := make([]uuid.UUID, 0, len(uniqueIDMap))
		for id := range uniqueIDMap {
			sortedIDs = append(sortedIDs, id)
		}
		sort.Slice(sortedIDs, func(i, j int) bool {
			return sortedIDs[i].String() < sortedIDs[j].String()
		})

		// Lock accounts in deterministic order to avoid deadlocks and TOCTOU races
		lockedAccounts := make(map[uuid.UUID]*db.Account, len(sortedIDs))
		for _, id := range sortedIDs {
			acc, err := q.GetAccountForUpdate(ctx, id)
			if err != nil {
				if isNotFoundError(err) {
					return errors.ErrAccountNotFound.WithDetail("account_id", id.String())
				}
				return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to lock account", err)
			}
			if !acc.IsActive {
				return errors.NewBusinessRuleError(
					"inactive_account",
					fmt.Sprintf("Cannot post to inactive account '%s' (%s)", acc.Name, acc.Code),
				).WithDetail("account_id", acc.ID.String()).
					WithDetail("account_code", acc.Code)
			}
			lockedAccounts[id] = &acc
		}
		affectedAccountsCount = len(lockedAccounts)

		// Accumulate net balance changes per account across all lines before applying
		accountDeltas := make(map[uuid.UUID]int64, len(sortedIDs))
		for i, line := range entry.Lines {
			acc := lockedAccounts[resolvedIDs[i]]
			debitCents := toCents(line.Debit)
			creditCents := toCents(line.Credit)

			deltaCents := debitCents - creditCents
			if acc.NormalBalance == "credit" {
				deltaCents = creditCents - debitCents
			}
			accountDeltas[acc.ID] += deltaCents
		}

		for _, id := range sortedIDs {
			acc := lockedAccounts[id]
			deltaCents := accountDeltas[id]
			if err := ls.validator.ValidateAccountBalance(
				fromCents(acc.Balance),
				fromCents(deltaCents),
				domain.AccountType(acc.Type),
				domain.NormalBalance(acc.NormalBalance),
			); err != nil {
				return err
			}
		}

		// Persist journal entry
		now := time.Now().UTC()
		var reversedEntryUUID pgtype.UUID
		if entry.ReversedEntryID != nil && *entry.ReversedEntryID != "" {
			parsedRev, parseErr := parseUUID(*entry.ReversedEntryID)
			if parseErr != nil {
				return errors.NewValidationError("reversed_entry_id", "invalid reversed entry ID")
			}
			reversedEntryUUID = toPgUUID(parsedRev)
		}

		je, err := q.CreateJournalEntry(ctx, db.CreateJournalEntryParams{
			Date:            toPgTimestamptz(entry.Date),
			Description:     strings.TrimSpace(entry.Description),
			Reference:       toPgText(entry.Reference),
			Status:          string(domain.EntryStatusPosted),
			EntryType:       string(entry.EntryType),
			CreatedBy:       toPgText(entry.CreatedBy),
			ReversedEntryID: reversedEntryUUID,
			ReversalReason:  toPgText(entry.ReversalReason),
			PostedAt:        toPgTimestamptz(now),
		})
		if err != nil {
			return fmt.Errorf("failed to create journal entry: %w", err)
		}

		entry.ID = je.ID.String()
		entry.Status = domain.EntryStatusPosted
		entry.CreatedAt = je.CreatedAt.Time
		entry.UpdatedAt = je.UpdatedAt.Time
		postedAt := je.PostedAt.Time
		entry.PostedAt = &postedAt

		// Persist entry lines
		for i := range entry.Lines {
			line := &entry.Lines[i]
			acc := lockedAccounts[resolvedIDs[i]]

			createdLine, err := q.CreateEntryLine(ctx, db.CreateEntryLineParams{
				JournalEntryID: je.ID,
				AccountID:      acc.ID,
				Debit:          toCents(line.Debit),
				Credit:         toCents(line.Credit),
				Description:    toPgText(line.Description),
				Reference:      toPgText(line.Reference),
			})
			if err != nil {
				return fmt.Errorf("failed to create entry line: %w", err)
			}

			line.ID = createdLine.ID.String()
			line.AccountID = acc.ID.String()
			line.AccountCode = acc.Code
			line.AccountName = acc.Name
		}

		// Update account balances and record balance history
		for _, id := range sortedIDs {
			deltaCents := accountDeltas[id]
			updatedAcc, err := q.UpdateAccountBalance(ctx, db.UpdateAccountBalanceParams{
				ID:      id,
				Balance: deltaCents,
			})
			if err != nil {
				return fmt.Errorf("failed to update account balance: %w", err)
			}

			if _, err := q.CreateAccountBalanceHistory(ctx, db.CreateAccountBalanceHistoryParams{
				AccountID:      id,
				Balance:        updatedAcc.Balance,
				BalanceDate:    toPgTimestamptz(entry.Date),
				JournalEntryID: toPgUUID(je.ID),
			}); err != nil {
				return fmt.Errorf("failed to record account balance history: %w", err)
			}
		}

		ls.recordAudit(ctx, q, "journal_entry", entry.ID, domain.AuditActionPost, entry.CreatedBy, nil, entry.GetAuditableFields())

		return nil
	})

	if err != nil {
		if appErr := errors.GetAppError(err); appErr != nil {
			return appErr
		}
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

	duration := time.Since(startTime)
	ls.logger.LogBusinessEvent(ctx, "journal_entry_posted", map[string]interface{}{
		"entry_id":     entry.ID,
		"description":  entry.Description,
		"entry_type":   entry.EntryType,
		"lines_count":  len(entry.Lines),
		"total_debit":  entry.GetTotalDebits(),
		"total_credit": entry.GetTotalCredits(),
		"entry_date":   entry.Date,
	})

	ls.logger.LogPerformance(ctx, "post_journal_entry", duration, map[string]interface{}{
		"lines_count":       len(entry.Lines),
		"accounts_affected": affectedAccountsCount,
	})

	return nil
}

// CreateDraftEntry saves an unposted draft journal entry without modifying account balances.
func (ls *LedgerService) CreateDraftEntry(ctx context.Context, entry *domain.JournalEntry) error {
	if entry.Date.IsZero() {
		entry.Date = time.Now()
	}
	if entry.EntryType == "" {
		entry.EntryType = domain.EntryTypeStandard
	}
	if err := entry.Validate(); err != nil {
		return errors.NewAppErrorWithCause(errors.ErrCodeValidation, "Journal entry validation failed", err)
	}

	err := ls.store.ExecTx(ctx, func(q db.Querier) error {
		resolvedIDs := make([]uuid.UUID, len(entry.Lines))
		resolvedAccs := make([]db.Account, len(entry.Lines))
		for i, line := range entry.Lines {
			accID, err := ls.resolveAccountIDInTx(ctx, q, line, i)
			if err != nil {
				return err
			}
			acc, err := q.GetAccount(ctx, accID)
			if err != nil {
				return errors.ErrAccountNotFound.WithDetail("account_id", accID.String())
			}
			if !acc.IsActive {
				return errors.NewBusinessRuleError("inactive_account", fmt.Sprintf("Account '%s' (%s) is inactive", acc.Name, acc.Code))
			}
			resolvedIDs[i] = accID
			resolvedAccs[i] = acc
		}

		je, err := q.CreateJournalEntry(ctx, db.CreateJournalEntryParams{
			Date:        toPgTimestamptz(entry.Date),
			Description: strings.TrimSpace(entry.Description),
			Reference:   toPgText(entry.Reference),
			Status:      string(domain.EntryStatusDraft),
			EntryType:   string(entry.EntryType),
			CreatedBy:   toPgText(entry.CreatedBy),
		})
		if err != nil {
			return fmt.Errorf("failed to create draft journal entry: %w", err)
		}

		entry.ID = je.ID.String()
		entry.Status = domain.EntryStatusDraft
		entry.CreatedAt = je.CreatedAt.Time
		entry.UpdatedAt = je.UpdatedAt.Time

		for i := range entry.Lines {
			line := &entry.Lines[i]
			acc := resolvedAccs[i]
			createdLine, err := q.CreateEntryLine(ctx, db.CreateEntryLineParams{
				JournalEntryID: je.ID,
				AccountID:      acc.ID,
				Debit:          toCents(line.Debit),
				Credit:         toCents(line.Credit),
				Description:    toPgText(line.Description),
				Reference:      toPgText(line.Reference),
			})
			if err != nil {
				return fmt.Errorf("failed to create draft entry line: %w", err)
			}
			line.ID = createdLine.ID.String()
			line.AccountID = acc.ID.String()
			line.AccountCode = acc.Code
			line.AccountName = acc.Name
		}

		ls.recordAudit(ctx, q, "journal_entry", entry.ID, domain.AuditActionCreate, entry.CreatedBy, nil, entry.GetAuditableFields())
		return nil
	})
	if err != nil {
		if appErr := errors.GetAppError(err); appErr != nil {
			return appErr
		}
		return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to create draft journal entry", err)
	}
	return nil
}

// PostDraftEntry posts an existing draft journal entry, updating account balances atomically.
func (ls *LedgerService) PostDraftEntry(ctx context.Context, entryID string) (*domain.JournalEntry, error) {
	id, err := parseUUID(entryID)
	if err != nil {
		return nil, errors.NewValidationError("id", "invalid journal entry ID format")
	}

	var result *domain.JournalEntry
	err = ls.store.ExecTx(ctx, func(q db.Querier) error {
		je, err := q.GetJournalEntryForUpdate(ctx, id)
		if err != nil {
			if isNotFoundError(err) {
				return errors.NewAppError(errors.ErrCodeNotFound, "Journal entry not found").WithDetail("entry_id", entryID)
			}
			return fmt.Errorf("failed to fetch journal entry: %w", err)
		}
		if je.Status != string(domain.EntryStatusDraft) {
			return errors.NewBusinessRuleError(
				"invalid_entry_status",
				fmt.Sprintf("Only draft entries can be posted (current status: %s)", je.Status),
			).WithDetail("entry_id", entryID).WithDetail("status", je.Status)
		}

		if err := ls.ensureFiscalPeriodOpen(ctx, q, je.Date.Time); err != nil {
			return err
		}

		lines, err := q.GetEntryLinesByJournalEntryID(ctx, je.ID)
		if err != nil {
			return fmt.Errorf("failed to fetch entry lines: %w", err)
		}

		domainEntry := &domain.JournalEntry{
			ID:          je.ID.String(),
			Date:        je.Date.Time,
			Description: je.Description,
			Reference:   fromPgText(je.Reference),
			Status:      domain.EntryStatus(je.Status),
			EntryType:   domain.EntryType(je.EntryType),
			CreatedBy:   fromPgText(je.CreatedBy),
			CreatedAt:   je.CreatedAt.Time,
		}
		uniqueIDMap := make(map[uuid.UUID]struct{})
		for _, l := range lines {
			domainEntry.Lines = append(domainEntry.Lines, domain.EntryLine{
				ID:          l.ID.String(),
				AccountID:   l.AccountID.String(),
				AccountCode: l.AccountCode,
				AccountName: l.AccountName,
				Debit:       fromCents(l.Debit),
				Credit:      fromCents(l.Credit),
				Description: fromPgText(l.Description),
				Reference:   fromPgText(l.Reference),
			})
			uniqueIDMap[l.AccountID] = struct{}{}
		}
		if err := domainEntry.Validate(); err != nil {
			return errors.NewAppErrorWithCause(errors.ErrCodeValidation, "Draft entry failed validation", err)
		}

		sortedIDs := make([]uuid.UUID, 0, len(uniqueIDMap))
		for aid := range uniqueIDMap {
			sortedIDs = append(sortedIDs, aid)
		}
		sort.Slice(sortedIDs, func(i, j int) bool { return sortedIDs[i].String() < sortedIDs[j].String() })

		lockedAccounts := make(map[uuid.UUID]*db.Account, len(sortedIDs))
		for _, aid := range sortedIDs {
			acc, err := q.GetAccountForUpdate(ctx, aid)
			if err != nil {
				return fmt.Errorf("failed to lock account: %w", err)
			}
			if !acc.IsActive {
				return errors.NewBusinessRuleError("inactive_account", fmt.Sprintf("Cannot post to inactive account '%s'", acc.Name))
			}
			lockedAccounts[aid] = &acc
		}

		deltas := make(map[uuid.UUID]int64, len(sortedIDs))
		for _, l := range lines {
			acc := lockedAccounts[l.AccountID]
			if acc.NormalBalance == "credit" {
				deltas[acc.ID] += l.Credit - l.Debit
			} else {
				deltas[acc.ID] += l.Debit - l.Credit
			}
		}

		for _, aid := range sortedIDs {
			acc := lockedAccounts[aid]
			if err := ls.validator.ValidateAccountBalance(
				fromCents(acc.Balance),
				fromCents(deltas[aid]),
				domain.AccountType(acc.Type),
				domain.NormalBalance(acc.NormalBalance),
			); err != nil {
				return err
			}
		}

		now := time.Now().UTC()
		updatedJE, err := q.MarkJournalEntryPosted(ctx, db.MarkJournalEntryPostedParams{
			ID:       je.ID,
			PostedAt: toPgTimestamptz(now),
		})
		if err != nil {
			return fmt.Errorf("failed to mark journal entry posted: %w", err)
		}

		for _, aid := range sortedIDs {
			updatedAcc, err := q.UpdateAccountBalance(ctx, db.UpdateAccountBalanceParams{
				ID:      aid,
				Balance: deltas[aid],
			})
			if err != nil {
				return fmt.Errorf("failed to update account balance: %w", err)
			}
			if _, err := q.CreateAccountBalanceHistory(ctx, db.CreateAccountBalanceHistoryParams{
				AccountID:      aid,
				Balance:        updatedAcc.Balance,
				BalanceDate:    updatedJE.Date,
				JournalEntryID: toPgUUID(updatedJE.ID),
			}); err != nil {
				return fmt.Errorf("failed to record account balance history: %w", err)
			}
		}

		domainEntry.Status = domain.EntryStatusPosted
		domainEntry.UpdatedAt = updatedJE.UpdatedAt.Time
		postedAt := updatedJE.PostedAt.Time
		domainEntry.PostedAt = &postedAt

		ls.recordAudit(ctx, q, "journal_entry", domainEntry.ID, domain.AuditActionPost, domainEntry.CreatedBy,
			map[string]interface{}{"status": "draft"},
			map[string]interface{}{"status": "posted"},
		)
		result = domainEntry
		return nil
	})
	if err != nil {
		if appErr := errors.GetAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to post draft entry", err)
	}
	return result, nil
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

	var totalDebitCents, totalCreditCents int64
	rows := make([]map[string]interface{}, 0, len(accounts))

	for _, acc := range accounts {
		debitCents, creditCents := splitDebitCredit(acc.NormalBalance, acc.Balance)
		totalDebitCents += debitCents
		totalCreditCents += creditCents

		rows = append(rows, map[string]interface{}{
			"code":           acc.Code,
			"name":           acc.Name,
			"type":           acc.Type,
			"normal_balance": acc.NormalBalance,
			"debit":          fromCents(debitCents),
			"credit":         fromCents(creditCents),
			"balance":        fromCents(acc.Balance),
		})
	}

	totalDebits := fromCents(totalDebitCents)
	totalCredits := fromCents(totalCreditCents)
	isBalanced := totalDebitCents == totalCreditCents

	result := map[string]interface{}{
		"accounts":      rows,
		"total_debits":  totalDebits,
		"total_credits": totalCredits,
		"is_balanced":   isBalanced,
		"difference":    fromCents(totalDebitCents - totalCreditCents),
		"generated_at":  time.Now(),
	}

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

// ReverseEntry creates a posted reversing journal entry with debits and credits swapped
// and marks the original entry as reversed inside a single atomic transaction.
func (ls *LedgerService) ReverseEntry(ctx context.Context, entryID string, reason string) (*domain.JournalEntry, error) {
	if strings.TrimSpace(entryID) == "" {
		return nil, errors.NewValidationError("id", "entry ID is required")
	}
	if strings.TrimSpace(reason) == "" {
		return nil, errors.NewValidationError("reason", "reversal reason is required")
	}

	origUUID, err := parseUUID(entryID)
	if err != nil {
		return nil, errors.NewValidationError("id", "invalid journal entry ID format")
	}

	var reversingEntry *domain.JournalEntry

	err = ls.store.ExecTx(ctx, func(q db.Querier) error {
		origJE, err := q.GetJournalEntryForUpdate(ctx, origUUID)
		if err != nil {
			if isNotFoundError(err) {
				return errors.NewAppError(errors.ErrCodeNotFound, "Journal entry not found").WithDetail("entry_id", entryID)
			}
			return fmt.Errorf("failed to retrieve journal entry: %w", err)
		}

		if origJE.Status == string(domain.EntryStatusReversed) {
			return errors.NewBusinessRuleError(
				"already_reversed",
				"Journal entry has already been reversed",
			).WithDetail("entry_id", entryID).
				WithDetail("reversed_by_entry_id", uuid.UUID(origJE.ReversedByEntryID.Bytes).String())
		}

		if origJE.Status != string(domain.EntryStatusPosted) {
			return errors.NewBusinessRuleError(
				"cannot_reverse_unposted",
				fmt.Sprintf("Only posted journal entries can be reversed (current status: %s)", origJE.Status),
			).WithDetail("entry_id", entryID).WithDetail("status", origJE.Status)
		}

		reversalDate := time.Now().UTC()
		if origJE.Date.Time.After(reversalDate) {
			reversalDate = origJE.Date.Time
		}
		if err := ls.ensureFiscalPeriodOpen(ctx, q, reversalDate); err != nil {
			return err
		}

		origLines, err := q.GetEntryLinesByJournalEntryID(ctx, origJE.ID)
		if err != nil {
			return fmt.Errorf("failed to retrieve entry lines: %w", err)
		}
		if len(origLines) < 2 {
			return errors.NewBusinessRuleError("invalid_original_entry", "Original journal entry does not have valid double-entry lines")
		}

		uniqueIDMap := make(map[uuid.UUID]struct{})
		for _, l := range origLines {
			uniqueIDMap[l.AccountID] = struct{}{}
		}
		sortedIDs := make([]uuid.UUID, 0, len(uniqueIDMap))
		for id := range uniqueIDMap {
			sortedIDs = append(sortedIDs, id)
		}
		sort.Slice(sortedIDs, func(i, j int) bool { return sortedIDs[i].String() < sortedIDs[j].String() })

		lockedAccounts := make(map[uuid.UUID]*db.Account, len(sortedIDs))
		accountDeltas := make(map[uuid.UUID]int64, len(sortedIDs))
		for _, id := range sortedIDs {
			acc, err := q.GetAccountForUpdate(ctx, id)
			if err != nil {
				return fmt.Errorf("failed to lock account: %w", err)
			}
			if !acc.IsActive {
				return errors.NewBusinessRuleError(
					"inactive_account",
					fmt.Sprintf("Cannot reverse entry touching inactive account '%s' (%s)", acc.Name, acc.Code),
				)
			}
			lockedAccounts[id] = &acc
		}

		// Swapping debits and credits produces the exact opposite delta per account
		for _, l := range origLines {
			acc := lockedAccounts[l.AccountID]
			revDebit := l.Credit
			revCredit := l.Debit
			if acc.NormalBalance == "credit" {
				accountDeltas[acc.ID] += revCredit - revDebit
			} else {
				accountDeltas[acc.ID] += revDebit - revCredit
			}
		}

		for _, id := range sortedIDs {
			acc := lockedAccounts[id]
			if err := ls.validator.ValidateAccountBalance(
				fromCents(acc.Balance),
				fromCents(accountDeltas[id]),
				domain.AccountType(acc.Type),
				domain.NormalBalance(acc.NormalBalance),
			); err != nil {
				return err
			}
		}

		revRef := "REV-" + origJE.ID.String()[:8]
		if origRef := fromPgText(origJE.Reference); origRef != "" {
			revRef = "REV-" + origRef
		}

		revJE, err := q.CreateJournalEntry(ctx, db.CreateJournalEntryParams{
			Date:            toPgTimestamptz(reversalDate),
			Description:     fmt.Sprintf("Reversal of %s: %s", origJE.Description, strings.TrimSpace(reason)),
			Reference:       toPgText(revRef),
			Status:          string(domain.EntryStatusPosted),
			EntryType:       string(domain.EntryTypeReversing),
			ReversedEntryID: toPgUUID(origJE.ID),
			ReversalReason:  toPgText(reason),
			PostedAt:        toPgTimestamptz(reversalDate),
		})
		if err != nil {
			return fmt.Errorf("failed to create reversing journal entry: %w", err)
		}

		origIDStr := origJE.ID.String()
		postedAt := revJE.PostedAt.Time
		revDomain := &domain.JournalEntry{
			ID:              revJE.ID.String(),
			Date:            revJE.Date.Time,
			Description:     revJE.Description,
			Reference:       revRef,
			Status:          domain.EntryStatusPosted,
			EntryType:       domain.EntryTypeReversing,
			ReversedEntryID: &origIDStr,
			ReversalReason:  strings.TrimSpace(reason),
			PostedAt:        &postedAt,
			CreatedAt:       revJE.CreatedAt.Time,
			UpdatedAt:       revJE.UpdatedAt.Time,
			Lines:           make([]domain.EntryLine, 0, len(origLines)),
		}

		for _, l := range origLines {
			revLine, err := q.CreateEntryLine(ctx, db.CreateEntryLineParams{
				JournalEntryID: revJE.ID,
				AccountID:      l.AccountID,
				Debit:          l.Credit, // Swap credit -> debit
				Credit:         l.Debit,  // Swap debit -> credit
				Description:    toPgText(fmt.Sprintf("Reversal: %s", fromPgText(l.Description))),
				Reference:      toPgText(revRef),
			})
			if err != nil {
				return fmt.Errorf("failed to create reversing entry line: %w", err)
			}
			acc := lockedAccounts[l.AccountID]
			revDomain.Lines = append(revDomain.Lines, domain.EntryLine{
				ID:          revLine.ID.String(),
				AccountID:   acc.ID.String(),
				AccountCode: acc.Code,
				AccountName: acc.Name,
				Debit:       fromCents(revLine.Debit),
				Credit:      fromCents(revLine.Credit),
				Description: fromPgText(revLine.Description),
				Reference:   fromPgText(revLine.Reference),
			})
		}

		for _, id := range sortedIDs {
			updatedAcc, err := q.UpdateAccountBalance(ctx, db.UpdateAccountBalanceParams{
				ID:      id,
				Balance: accountDeltas[id],
			})
			if err != nil {
				return fmt.Errorf("failed to update account balance during reversal: %w", err)
			}
			if _, err := q.CreateAccountBalanceHistory(ctx, db.CreateAccountBalanceHistoryParams{
				AccountID:      id,
				Balance:        updatedAcc.Balance,
				BalanceDate:    revJE.Date,
				JournalEntryID: toPgUUID(revJE.ID),
			}); err != nil {
				return fmt.Errorf("failed to record account balance history: %w", err)
			}
		}

		if _, err := q.MarkJournalEntryReversed(ctx, db.MarkJournalEntryReversedParams{
			ID:                origJE.ID,
			ReversedByEntryID: toPgUUID(revJE.ID),
			ReversalReason:    toPgText(reason),
		}); err != nil {
			return fmt.Errorf("failed to mark original entry as reversed: %w", err)
		}

		ls.recordAudit(ctx, q, "journal_entry", origIDStr, domain.AuditActionReverse, "",
			map[string]interface{}{"status": "posted"},
			map[string]interface{}{"status": "reversed", "reversed_by_entry_id": revDomain.ID, "reason": reason},
		)
		ls.recordAudit(ctx, q, "journal_entry", revDomain.ID, domain.AuditActionPost, "", nil, revDomain.GetAuditableFields())

		reversingEntry = revDomain
		return nil
	})

	if err != nil {
		if appErr := errors.GetAppError(err); appErr != nil {
			return nil, appErr
		}
		ls.logger.LogError(ctx, err, "Failed to reverse journal entry", "entry_id", entryID)
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to reverse journal entry", err)
	}

	ls.logger.LogBusinessEvent(ctx, "journal_entry_reversed", map[string]interface{}{
		"original_entry_id":  entryID,
		"reversing_entry_id": reversingEntry.ID,
		"reason":             reason,
	})

	return reversingEntry, nil
}

// GetAccountLedger returns the full chronological general ledger for a specific account
// including opening balance, transactions with running balance, and closing balance.
func (ls *LedgerService) GetAccountLedger(ctx context.Context, accountID string, startDate, endDate time.Time) (map[string]interface{}, error) {
	if strings.TrimSpace(accountID) == "" {
		return nil, errors.NewValidationError("account_id", "account ID is required")
	}
	if startDate.After(endDate) {
		return nil, errors.NewValidationError("date_range", "start date must be before end date")
	}

	accUUID, err := parseUUID(accountID)
	if err != nil {
		return nil, errors.NewValidationError("account_id", "invalid account ID format")
	}

	acc, err := ls.store.Queries().GetAccount(ctx, accUUID)
	if err != nil {
		if isNotFoundError(err) {
			return nil, errors.ErrAccountNotFound.WithDetail("account_id", accountID)
		}
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to retrieve account", err)
	}

	openingAct, err := ls.store.Queries().GetAccountOpeningActivity(ctx, db.GetAccountOpeningActivityParams{
		AccountID: acc.ID,
		Date:      toPgTimestamptz(startDate),
	})
	if err != nil {
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to calculate opening balance", err)
	}

	openingCents := computeNetBalanceCents(acc.NormalBalance, openingAct.TotalDebit, openingAct.TotalCredit)

	lines, err := ls.store.Queries().GetAccountLedgerLines(ctx, db.GetAccountLedgerLinesParams{
		AccountID: acc.ID,
		Date:      toPgTimestamptz(startDate),
		Date_2:    toPgTimestamptz(endDate),
	})
	if err != nil {
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to retrieve account ledger lines", err)
	}

	runningCents := openingCents
	var periodDebitCents, periodCreditCents int64
	transactions := make([]map[string]interface{}, 0, len(lines))

	for _, l := range lines {
		periodDebitCents += l.Debit
		periodCreditCents += l.Credit
		runningCents += computeNetBalanceCents(acc.NormalBalance, l.Debit, l.Credit)

		desc := l.EntryDescription
		if lineDesc := fromPgText(l.LineDescription); lineDesc != "" {
			desc = fmt.Sprintf("%s (%s)", l.EntryDescription, lineDesc)
		}

		ref := fromPgText(l.EntryReference)
		if lineRef := fromPgText(l.LineReference); lineRef != "" {
			ref = lineRef
		}

		transactions = append(transactions, map[string]interface{}{
			"line_id":          l.LineID.String(),
			"journal_entry_id": l.JournalEntryID.String(),
			"date":             l.EntryDate.Time,
			"description":      desc,
			"reference":        ref,
			"entry_status":     l.EntryStatus,
			"entry_type":       l.EntryType,
			"debit":            fromCents(l.Debit),
			"credit":           fromCents(l.Credit),
			"running_balance":  fromCents(runningCents),
		})
	}

	return map[string]interface{}{
		"report_type":       "account_ledger",
		"account_id":        acc.ID.String(),
		"account_code":      acc.Code,
		"account_name":      acc.Name,
		"account_type":      acc.Type,
		"normal_balance":    acc.NormalBalance,
		"period_start":      startDate,
		"period_end":        endDate,
		"opening_balance":   fromCents(openingCents),
		"transactions":      transactions,
		"transaction_count": len(transactions),
		"total_debits":      fromCents(periodDebitCents),
		"total_credits":     fromCents(periodCreditCents),
		"closing_balance":   fromCents(runningCents),
		"generated_at":      time.Now(),
	}, nil
}

// Helpers

func (ls *LedgerService) resolveAccountIDInTx(ctx context.Context, q db.Querier, line domain.EntryLine, lineIdx int) (uuid.UUID, error) {
	if strings.TrimSpace(line.AccountID) != "" {
		accID, err := parseUUID(line.AccountID)
		if err != nil {
			return uuid.Nil, errors.NewValidationError(
				fmt.Sprintf("lines[%d].account_id", lineIdx),
				"invalid account ID format",
			)
		}
		return accID, nil
	}

	lookupKey := strings.TrimSpace(line.AccountCode)
	fieldName := "account_code"
	if lookupKey == "" {
		lookupKey = strings.TrimSpace(line.AccountName)
		fieldName = "account_name"
	}

	if lookupKey == "" {
		return uuid.Nil, errors.NewValidationError(
			fmt.Sprintf("lines[%d]", lineIdx),
			"account_id, account_code, or account_name is required",
		)
	}

	acc, err := q.GetAccountByCodeOrName(ctx, lookupKey)
	if err != nil {
		if isNotFoundError(err) {
			return uuid.Nil, errors.ErrAccountNotFound.WithDetail(fieldName, lookupKey)
		}
		return uuid.Nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to resolve account", err)
	}
	return acc.ID, nil
}

func (ls *LedgerService) ensureFiscalPeriodOpen(ctx context.Context, q db.Querier, entryDate time.Time) error {
	period, err := q.GetFiscalPeriodForDate(ctx, toPgTimestamptz(entryDate))
	if err != nil {
		if isNotFoundError(err) {
			// No formal fiscal period defined for this date -> allowed
			return nil
		}
		return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to verify fiscal period", err)
	}

	if period.Status == string(domain.PeriodStatusClosed) || period.Status == string(domain.PeriodStatusLocked) {
		return errors.NewBusinessRuleError(
			"fiscal_period_closed",
			fmt.Sprintf("Cannot post entry to %s fiscal period '%s'", period.Status, period.Name),
		).WithDetail("period_id", period.ID.String()).
			WithDetail("period_name", period.Name).
			WithDetail("period_status", period.Status).
			WithDetail("entry_date", entryDate)
	}
	return nil
}

func (ls *LedgerService) recordAudit(ctx context.Context, q db.Querier, entityType, entityID string, action domain.AuditAction, userID string, oldVals, newVals map[string]interface{}) {
	if ls.auditSvc == nil {
		return
	}
	al := domain.NewAuditLog(entityType, entityID, action, userID).WithChanges(oldVals, newVals)
	_ = ls.auditSvc.LogAuditEventWithQuerier(ctx, q, al)
}

// splitDebitCredit converts an account's signed balance (in cents, relative to normalBalance)
// into separate non-negative (debit, credit) trial balance columns.
func splitDebitCredit(normalBalance string, balanceCents int64) (debitCents, creditCents int64) {
	if normalBalance == "debit" {
		if balanceCents >= 0 {
			return balanceCents, 0
		}
		return 0, -balanceCents
	}
	if balanceCents >= 0 {
		return 0, balanceCents
	}
	return -balanceCents, 0
}
