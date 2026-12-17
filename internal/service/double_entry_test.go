package service

import (
	"accounting/internal/domain"
	"accounting/internal/logger"
	"accounting/internal/repo"
	"accounting/internal/repo/db"
	"accounting/internal/validation"
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// memState holds in-memory tables for testing transactional double-entry logic.
type memState struct {
	accounts       map[uuid.UUID]db.Account
	journalEntries map[uuid.UUID]db.JournalEntry
	entryLines     map[uuid.UUID]db.EntryLine
	balanceHistory []db.AccountBalancesHistory
	fiscalPeriods  map[uuid.UUID]db.FiscalPeriod
	auditLogs      []db.AuditLog
}

func cloneMemState(s *memState) *memState {
	c := &memState{
		accounts:       make(map[uuid.UUID]db.Account, len(s.accounts)),
		journalEntries: make(map[uuid.UUID]db.JournalEntry, len(s.journalEntries)),
		entryLines:     make(map[uuid.UUID]db.EntryLine, len(s.entryLines)),
		balanceHistory: append([]db.AccountBalancesHistory(nil), s.balanceHistory...),
		fiscalPeriods:  make(map[uuid.UUID]db.FiscalPeriod, len(s.fiscalPeriods)),
		auditLogs:      append([]db.AuditLog(nil), s.auditLogs...),
	}
	for k, v := range s.accounts {
		c.accounts[k] = v
	}
	for k, v := range s.journalEntries {
		c.journalEntries[k] = v
	}
	for k, v := range s.entryLines {
		c.entryLines[k] = v
	}
	for k, v := range s.fiscalPeriods {
		c.fiscalPeriods[k] = v
	}
	return c
}

type memStore struct {
	mu    sync.Mutex
	state *memState
}

var _ repo.DataStore = (*memStore)(nil)

func newMemStore() *memStore {
	return &memStore{
		state: &memState{
			accounts:       make(map[uuid.UUID]db.Account),
			journalEntries: make(map[uuid.UUID]db.JournalEntry),
			entryLines:     make(map[uuid.UUID]db.EntryLine),
			fiscalPeriods:  make(map[uuid.UUID]db.FiscalPeriod),
		},
	}
}

func (m *memStore) Queries() db.Querier {
	return &memQuerier{state: m.state}
}

func (m *memStore) ExecTx(ctx context.Context, fn func(db.Querier) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	txState := cloneMemState(m.state)
	q := &memQuerier{state: txState}
	if err := fn(q); err != nil {
		// Rollback: discard txState
		return err
	}
	// Commit
	m.state = txState
	return nil
}

type memQuerier struct {
	state *memState
}

var _ db.Querier = (*memQuerier)(nil)

func (q *memQuerier) CreateAccount(_ context.Context, arg db.CreateAccountParams) (db.Account, error) {
	now := time.Now().UTC()
	acc := db.Account{
		ID:            uuid.New(),
		Code:          arg.Code,
		Name:          arg.Name,
		Type:          arg.Type,
		NormalBalance: arg.NormalBalance,
		Balance:       0,
		CreatedAt:     pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:     pgtype.Timestamptz{Time: now, Valid: true},
		ParentID:      arg.ParentID,
		IsActive:      arg.IsActive,
		Description:   arg.Description,
	}
	q.state.accounts[acc.ID] = acc
	return acc, nil
}

func (q *memQuerier) GetAccount(_ context.Context, id uuid.UUID) (db.Account, error) {
	acc, ok := q.state.accounts[id]
	if !ok {
		return db.Account{}, pgx.ErrNoRows
	}
	return acc, nil
}

func (q *memQuerier) GetAccountForUpdate(ctx context.Context, id uuid.UUID) (db.Account, error) {
	return q.GetAccount(ctx, id)
}

func (q *memQuerier) GetAccountByCode(_ context.Context, code string) (db.Account, error) {
	for _, acc := range q.state.accounts {
		if acc.Code == code {
			return acc, nil
		}
	}
	return db.Account{}, pgx.ErrNoRows
}

func (q *memQuerier) GetAccountByCodeOrName(_ context.Context, key string) (db.Account, error) {
	for _, acc := range q.state.accounts {
		if strings.EqualFold(acc.Code, key) {
			return acc, nil
		}
	}
	for _, acc := range q.state.accounts {
		if strings.EqualFold(acc.Name, key) {
			return acc, nil
		}
	}
	return db.Account{}, pgx.ErrNoRows
}

func (q *memQuerier) ListAccounts(_ context.Context) ([]db.Account, error) {
	out := make([]db.Account, 0, len(q.state.accounts))
	for _, acc := range q.state.accounts {
		out = append(out, acc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}

func (q *memQuerier) ListActiveAccounts(_ context.Context) ([]db.Account, error) {
	out := make([]db.Account, 0, len(q.state.accounts))
	for _, acc := range q.state.accounts {
		if acc.IsActive {
			out = append(out, acc)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}

func (q *memQuerier) CountActiveChildAccounts(_ context.Context, parentID pgtype.UUID) (int64, error) {
	var count int64
	for _, acc := range q.state.accounts {
		if acc.IsActive && acc.ParentID.Valid && acc.ParentID.Bytes == parentID.Bytes {
			count++
		}
	}
	return count, nil
}

func (q *memQuerier) UpdateAccount(_ context.Context, arg db.UpdateAccountParams) (db.Account, error) {
	acc, ok := q.state.accounts[arg.ID]
	if !ok {
		return db.Account{}, pgx.ErrNoRows
	}
	acc.Name = arg.Name
	acc.Description = arg.Description
	acc.ParentID = arg.ParentID
	acc.IsActive = arg.IsActive
	acc.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	q.state.accounts[arg.ID] = acc
	return acc, nil
}

func (q *memQuerier) DeactivateAccount(_ context.Context, id uuid.UUID) error {
	acc, ok := q.state.accounts[id]
	if !ok {
		return pgx.ErrNoRows
	}
	acc.IsActive = false
	acc.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	q.state.accounts[id] = acc
	return nil
}

func (q *memQuerier) UpdateAccountBalance(_ context.Context, arg db.UpdateAccountBalanceParams) (db.Account, error) {
	acc, ok := q.state.accounts[arg.ID]
	if !ok {
		return db.Account{}, pgx.ErrNoRows
	}
	acc.Balance += arg.Balance
	acc.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	q.state.accounts[arg.ID] = acc
	return acc, nil
}

func (q *memQuerier) CreateJournalEntry(_ context.Context, arg db.CreateJournalEntryParams) (db.JournalEntry, error) {
	now := time.Now().UTC()
	je := db.JournalEntry{
		ID:              uuid.New(),
		Date:            arg.Date,
		Description:     arg.Description,
		Reference:       arg.Reference,
		Status:          arg.Status,
		EntryType:       arg.EntryType,
		CreatedBy:       arg.CreatedBy,
		ReversedEntryID: arg.ReversedEntryID,
		ReversalReason:  arg.ReversalReason,
		PostedAt:        arg.PostedAt,
		CreatedAt:       pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:       pgtype.Timestamptz{Time: now, Valid: true},
	}
	q.state.journalEntries[je.ID] = je
	return je, nil
}

func (q *memQuerier) GetJournalEntry(_ context.Context, id uuid.UUID) (db.JournalEntry, error) {
	je, ok := q.state.journalEntries[id]
	if !ok {
		return db.JournalEntry{}, pgx.ErrNoRows
	}
	return je, nil
}

func (q *memQuerier) GetJournalEntryForUpdate(ctx context.Context, id uuid.UUID) (db.JournalEntry, error) {
	return q.GetJournalEntry(ctx, id)
}

func (q *memQuerier) MarkJournalEntryPosted(_ context.Context, arg db.MarkJournalEntryPostedParams) (db.JournalEntry, error) {
	je, ok := q.state.journalEntries[arg.ID]
	if !ok || je.Status != "draft" {
		return db.JournalEntry{}, pgx.ErrNoRows
	}
	je.Status = "posted"
	je.PostedAt = arg.PostedAt
	je.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	q.state.journalEntries[arg.ID] = je
	return je, nil
}

func (q *memQuerier) MarkJournalEntryReversed(_ context.Context, arg db.MarkJournalEntryReversedParams) (db.JournalEntry, error) {
	je, ok := q.state.journalEntries[arg.ID]
	if !ok {
		return db.JournalEntry{}, pgx.ErrNoRows
	}
	je.Status = "reversed"
	je.ReversedByEntryID = arg.ReversedByEntryID
	je.ReversalReason = arg.ReversalReason
	je.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	q.state.journalEntries[arg.ID] = je
	return je, nil
}

func (q *memQuerier) CreateEntryLine(_ context.Context, arg db.CreateEntryLineParams) (db.EntryLine, error) {
	line := db.EntryLine{
		ID:             uuid.New(),
		JournalEntryID: arg.JournalEntryID,
		AccountID:      arg.AccountID,
		Debit:          arg.Debit,
		Credit:         arg.Credit,
		Description:    arg.Description,
		Reference:      arg.Reference,
	}
	q.state.entryLines[line.ID] = line
	return line, nil
}

func (q *memQuerier) GetEntryLinesByJournalEntryID(_ context.Context, journalEntryID uuid.UUID) ([]db.GetEntryLinesByJournalEntryIDRow, error) {
	var rows []db.GetEntryLinesByJournalEntryIDRow
	for _, l := range q.state.entryLines {
		if l.JournalEntryID == journalEntryID {
			acc := q.state.accounts[l.AccountID]
			rows = append(rows, db.GetEntryLinesByJournalEntryIDRow{
				ID:             l.ID,
				JournalEntryID: l.JournalEntryID,
				AccountID:      l.AccountID,
				Debit:          l.Debit,
				Credit:         l.Credit,
				Description:    l.Description,
				Reference:      l.Reference,
				AccountCode:    acc.Code,
				AccountName:    acc.Name,
			})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID.String() < rows[j].ID.String() })
	return rows, nil
}

func (q *memQuerier) ListJournalEntries(_ context.Context) ([]db.ListJournalEntriesRow, error) {
	var out []db.ListJournalEntriesRow
	for _, je := range q.state.journalEntries {
		var lines []db.EntryLine
		for _, l := range q.state.entryLines {
			if l.JournalEntryID == je.ID {
				lines = append(lines, l)
			}
		}
		linesJSON, _ := json.Marshal(lines)
		if lines == nil {
			linesJSON = []byte("[]")
		}
		out = append(out, db.ListJournalEntriesRow{
			ID:                je.ID,
			Date:              je.Date,
			Description:       je.Description,
			CreatedAt:         je.CreatedAt,
			Reference:         je.Reference,
			Status:            je.Status,
			CreatedBy:         je.CreatedBy,
			UpdatedAt:         je.UpdatedAt,
			EntryType:         je.EntryType,
			ReversedEntryID:   je.ReversedEntryID,
			ReversedByEntryID: je.ReversedByEntryID,
			ReversalReason:    je.ReversalReason,
			PostedAt:          je.PostedAt,
			Lines:             linesJSON,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.Time.After(out[j].Date.Time) })
	return out, nil
}

func (q *memQuerier) ListClosingEntries(_ context.Context, arg db.ListClosingEntriesParams) ([]db.ListClosingEntriesRow, error) {
	var out []db.ListClosingEntriesRow
	for _, je := range q.state.journalEntries {
		if je.EntryType == "closing" && !je.Date.Time.Before(arg.Date.Time) && !je.Date.Time.After(arg.Date_2.Time) {
			out = append(out, db.ListClosingEntriesRow{
				ID:          je.ID,
				Date:        je.Date,
				Description: je.Description,
				CreatedAt:   je.CreatedAt,
				Reference:   je.Reference,
				Status:      je.Status,
				EntryType:   je.EntryType,
				Lines:       []byte("[]"),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.Time.After(out[j].Date.Time) })
	return out, nil
}

func (q *memQuerier) GetTrialBalance(ctx context.Context) ([]db.GetTrialBalanceRow, error) {
	accs, _ := q.ListAccounts(ctx)
	out := make([]db.GetTrialBalanceRow, 0, len(accs))
	for _, a := range accs {
		out = append(out, db.GetTrialBalanceRow{
			Code:          a.Code,
			Name:          a.Name,
			Type:          a.Type,
			NormalBalance: a.NormalBalance,
			Balance:       a.Balance,
		})
	}
	return out, nil
}

func (q *memQuerier) GetAccountOpeningActivity(_ context.Context, arg db.GetAccountOpeningActivityParams) (db.GetAccountOpeningActivityRow, error) {
	var res db.GetAccountOpeningActivityRow
	for _, l := range q.state.entryLines {
		if l.AccountID != arg.AccountID {
			continue
		}
		je := q.state.journalEntries[l.JournalEntryID]
		if (je.Status == "posted" || je.Status == "reversed") && je.Date.Time.Before(arg.Date.Time) {
			res.TotalDebit += l.Debit
			res.TotalCredit += l.Credit
		}
	}
	return res, nil
}

func (q *memQuerier) GetAccountLedgerLines(_ context.Context, arg db.GetAccountLedgerLinesParams) ([]db.GetAccountLedgerLinesRow, error) {
	type sortable struct {
		row       db.GetAccountLedgerLinesRow
		createdAt time.Time
	}
	var items []sortable
	for _, l := range q.state.entryLines {
		if l.AccountID != arg.AccountID {
			continue
		}
		je := q.state.journalEntries[l.JournalEntryID]
		if (je.Status == "posted" || je.Status == "reversed") &&
			!je.Date.Time.Before(arg.Date.Time) &&
			!je.Date.Time.After(arg.Date_2.Time) {
			items = append(items, sortable{
				createdAt: je.CreatedAt.Time,
				row: db.GetAccountLedgerLinesRow{
					LineID:           l.ID,
					JournalEntryID:   je.ID,
					EntryDate:        je.Date,
					EntryDescription: je.Description,
					EntryReference:   je.Reference,
					EntryStatus:      je.Status,
					EntryType:        je.EntryType,
					Debit:            l.Debit,
					Credit:           l.Credit,
					LineDescription:  l.Description,
					LineReference:    l.Reference,
				},
			})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].row.EntryDate.Time.Equal(items[j].row.EntryDate.Time) {
			return items[i].row.EntryDate.Time.Before(items[j].row.EntryDate.Time)
		}
		if !items[i].createdAt.Equal(items[j].createdAt) {
			return items[i].createdAt.Before(items[j].createdAt)
		}
		return items[i].row.LineID.String() < items[j].row.LineID.String()
	})
	out := make([]db.GetAccountLedgerLinesRow, len(items))
	for i, it := range items {
		out[i] = it.row
	}
	return out, nil
}

func (q *memQuerier) GetAccountBalancesAsOfDate(ctx context.Context, asOf pgtype.Timestamptz) ([]db.GetAccountBalancesAsOfDateRow, error) {
	accs, _ := q.ListAccounts(ctx)
	debitMap := make(map[uuid.UUID]int64)
	creditMap := make(map[uuid.UUID]int64)

	for _, l := range q.state.entryLines {
		je := q.state.journalEntries[l.JournalEntryID]
		if (je.Status == "posted" || je.Status == "reversed") && !je.Date.Time.After(asOf.Time) {
			debitMap[l.AccountID] += l.Debit
			creditMap[l.AccountID] += l.Credit
		}
	}

	out := make([]db.GetAccountBalancesAsOfDateRow, 0, len(accs))
	for _, a := range accs {
		out = append(out, db.GetAccountBalancesAsOfDateRow{
			ID:            a.ID,
			Code:          a.Code,
			Name:          a.Name,
			Type:          a.Type,
			NormalBalance: a.NormalBalance,
			IsActive:      a.IsActive,
			TotalDebit:    debitMap[a.ID],
			TotalCredit:   creditMap[a.ID],
		})
	}
	return out, nil
}

func (q *memQuerier) GetPeriodActivityByAccount(ctx context.Context, arg db.GetPeriodActivityByAccountParams) ([]db.GetPeriodActivityByAccountRow, error) {
	accs, _ := q.ListAccounts(ctx)
	debitMap := make(map[uuid.UUID]int64)
	creditMap := make(map[uuid.UUID]int64)

	for _, l := range q.state.entryLines {
		je := q.state.journalEntries[l.JournalEntryID]
		if (je.Status == "posted" || je.Status == "reversed") &&
			je.EntryType != "closing" &&
			!je.Date.Time.Before(arg.Date.Time) &&
			!je.Date.Time.After(arg.Date_2.Time) {
			debitMap[l.AccountID] += l.Debit
			creditMap[l.AccountID] += l.Credit
		}
	}

	out := make([]db.GetPeriodActivityByAccountRow, 0, len(accs))
	for _, a := range accs {
		out = append(out, db.GetPeriodActivityByAccountRow{
			ID:            a.ID,
			Code:          a.Code,
			Name:          a.Name,
			Type:          a.Type,
			NormalBalance: a.NormalBalance,
			TotalDebit:    debitMap[a.ID],
			TotalCredit:   creditMap[a.ID],
		})
	}
	return out, nil
}

func (q *memQuerier) GetCashFlowEntries(_ context.Context, arg db.GetCashFlowEntriesParams) ([]db.GetCashFlowEntriesRow, error) {
	var entries []db.JournalEntry
	for _, je := range q.state.journalEntries {
		if (je.Status == "posted" || je.Status == "reversed") &&
			je.EntryType != "closing" &&
			!je.Date.Time.Before(arg.Date.Time) &&
			!je.Date.Time.After(arg.Date_2.Time) {
			entries = append(entries, je)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Date.Time.Before(entries[j].Date.Time) })

	var out []db.GetCashFlowEntriesRow
	for _, je := range entries {
		var lines []db.EntryLine
		touchesCash := false
		for _, l := range q.state.entryLines {
			if l.JournalEntryID == je.ID {
				lines = append(lines, l)
				acc := q.state.accounts[l.AccountID]
				if acc.Code == "1000" || strings.Contains(strings.ToLower(acc.Name), "cash") {
					touchesCash = true
				}
			}
		}
		if !touchesCash {
			continue
		}
		for _, l := range lines {
			acc := q.state.accounts[l.AccountID]
			out = append(out, db.GetCashFlowEntriesRow{
				JournalEntryID:   je.ID,
				EntryDate:        je.Date,
				EntryDescription: je.Description,
				EntryReference:   je.Reference,
				AccountID:        acc.ID,
				AccountCode:      acc.Code,
				AccountName:      acc.Name,
				AccountType:      acc.Type,
				Debit:            l.Debit,
				Credit:           l.Credit,
			})
		}
	}
	return out, nil
}

func (q *memQuerier) CreateAccountBalanceHistory(_ context.Context, arg db.CreateAccountBalanceHistoryParams) (db.AccountBalancesHistory, error) {
	h := db.AccountBalancesHistory{
		ID:             uuid.New(),
		AccountID:      arg.AccountID,
		Balance:        arg.Balance,
		BalanceDate:    arg.BalanceDate,
		JournalEntryID: arg.JournalEntryID,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	q.state.balanceHistory = append(q.state.balanceHistory, h)
	return h, nil
}

func (q *memQuerier) ListAccountBalanceHistory(_ context.Context, accountID uuid.UUID) ([]db.AccountBalancesHistory, error) {
	var out []db.AccountBalancesHistory
	for _, h := range q.state.balanceHistory {
		if h.AccountID == accountID {
			out = append(out, h)
		}
	}
	return out, nil
}

func (q *memQuerier) CreateFiscalPeriod(_ context.Context, arg db.CreateFiscalPeriodParams) (db.FiscalPeriod, error) {
	fp := db.FiscalPeriod{
		ID:        uuid.New(),
		Name:      arg.Name,
		Type:      arg.Type,
		StartDate: arg.StartDate,
		EndDate:   arg.EndDate,
		Status:    arg.Status,
		CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	q.state.fiscalPeriods[fp.ID] = fp
	return fp, nil
}

func (q *memQuerier) GetFiscalPeriod(_ context.Context, id uuid.UUID) (db.FiscalPeriod, error) {
	fp, ok := q.state.fiscalPeriods[id]
	if !ok {
		return db.FiscalPeriod{}, pgx.ErrNoRows
	}
	return fp, nil
}

func (q *memQuerier) GetFiscalPeriodForDate(_ context.Context, target pgtype.Timestamptz) (db.FiscalPeriod, error) {
	var matches []db.FiscalPeriod
	for _, fp := range q.state.fiscalPeriods {
		if !target.Time.Before(fp.StartDate.Time) && !target.Time.After(fp.EndDate.Time) {
			matches = append(matches, fp)
		}
	}
	if len(matches) == 0 {
		return db.FiscalPeriod{}, pgx.ErrNoRows
	}
	rank := func(status string) int {
		switch status {
		case "locked":
			return 0
		case "closed":
			return 1
		default:
			return 2
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		return rank(matches[i].Status) < rank(matches[j].Status)
	})
	return matches[0], nil
}

func (q *memQuerier) GetFiscalPeriodByEndDate(_ context.Context, arg db.GetFiscalPeriodByEndDateParams) (db.FiscalPeriod, error) {
	for _, fp := range q.state.fiscalPeriods {
		if !fp.EndDate.Time.Before(arg.EndDate.Time) && !fp.EndDate.Time.After(arg.EndDate_2.Time) {
			return fp, nil
		}
	}
	return db.FiscalPeriod{}, pgx.ErrNoRows
}

func (q *memQuerier) ListFiscalPeriods(_ context.Context) ([]db.FiscalPeriod, error) {
	out := make([]db.FiscalPeriod, 0, len(q.state.fiscalPeriods))
	for _, fp := range q.state.fiscalPeriods {
		out = append(out, fp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartDate.Time.After(out[j].StartDate.Time) })
	return out, nil
}

func (q *memQuerier) UpdateFiscalPeriodStatus(_ context.Context, arg db.UpdateFiscalPeriodStatusParams) (db.FiscalPeriod, error) {
	fp, ok := q.state.fiscalPeriods[arg.ID]
	if !ok {
		return db.FiscalPeriod{}, pgx.ErrNoRows
	}
	fp.Status = arg.Status
	fp.ClosedAt = arg.ClosedAt
	q.state.fiscalPeriods[arg.ID] = fp
	return fp, nil
}

func (q *memQuerier) CreateAuditLog(_ context.Context, arg db.CreateAuditLogParams) (db.AuditLog, error) {
	al := db.AuditLog{
		ID:         uuid.New(),
		EntityType: arg.EntityType,
		EntityID:   arg.EntityID,
		Action:     arg.Action,
		UserID:     arg.UserID,
		UserName:   arg.UserName,
		OldValues:  arg.OldValues,
		NewValues:  arg.NewValues,
		Changes:    arg.Changes,
		IpAddress:  arg.IpAddress,
		UserAgent:  arg.UserAgent,
		Timestamp:  arg.Timestamp,
	}
	q.state.auditLogs = append(q.state.auditLogs, al)
	return al, nil
}

func (q *memQuerier) GetAuditTrailByEntity(_ context.Context, arg db.GetAuditTrailByEntityParams) ([]db.AuditLog, error) {
	var out []db.AuditLog
	for _, al := range q.state.auditLogs {
		if al.EntityType == arg.EntityType && al.EntityID == arg.EntityID {
			out = append(out, al)
		}
	}
	return out, nil
}

func (q *memQuerier) ListAuditLogs(_ context.Context, arg db.ListAuditLogsParams) ([]db.AuditLog, error) {
	var out []db.AuditLog
	for _, al := range q.state.auditLogs {
		if al.Timestamp.Time.Before(arg.Timestamp.Time) || al.Timestamp.Time.After(arg.Timestamp_2.Time) {
			continue
		}
		if arg.Column3 != "" && al.EntityType != arg.Column3 {
			continue
		}
		if arg.Column4 != "" && al.Action != arg.Column4 {
			continue
		}
		if arg.Column5 != "" && fromPgText(al.UserID) != arg.Column5 {
			continue
		}
		out = append(out, al)
	}
	return out, nil
}

// Helper to wire all services together
type testSuite struct {
	store    *memStore
	audit    *AuditService
	accounts *AccountService
	ledger   *LedgerService
	closing  *ClosingService
	reporter *ReporterService
}

func newTestSuite(t *testing.T) *testSuite {
	t.Helper()
	store := newMemStore()
	log := logger.NewLogger(logger.Config{Level: logger.LevelError, Format: "json"})
	val := validation.NewValidator()
	auditSvc := NewAuditService(store, log)
	accSvc := NewAccountService(store, val, log, auditSvc)
	ledSvc := NewLedgerService(store, val, log, auditSvc)
	clsSvc := NewClosingService(store, ledSvc, log, auditSvc)
	repSvc := NewReporterService(store, log)

	ctx := context.Background()
	seed := []domain.CreateAccountRequest{
		{Code: "1000", Name: "Cash", Type: domain.Asset},
		{Code: "1100", Name: "Accounts Receivable", Type: domain.Asset},
		{Code: "1500", Name: "Equipment", Type: domain.Asset},
		{Code: "1600", Name: "Accumulated Depreciation - Equipment", Type: domain.Asset, NormalBalance: domain.Credit},
		{Code: "2000", Name: "Accounts Payable", Type: domain.Liability},
		{Code: "2200", Name: "Notes Payable", Type: domain.Liability},
		{Code: "3000", Name: "Owner's Capital", Type: domain.Equity},
		{Code: "3100", Name: "Retained Earnings", Type: domain.Equity},
		{Code: "3200", Name: "Owner's Drawings", Type: domain.Equity, NormalBalance: domain.Debit},
		{Code: "4000", Name: "Sales Revenue", Type: domain.Revenue},
		{Code: "4010", Name: "Sales Returns", Type: domain.Revenue, NormalBalance: domain.Debit},
		{Code: "6100", Name: "Rent Expense", Type: domain.Expense},
		{Code: "6300", Name: "Depreciation Expense", Type: domain.Expense},
	}
	for _, s := range seed {
		if _, err := accSvc.CreateAccount(ctx, s); err != nil {
			t.Fatalf("seed account %s failed: %v", s.Code, err)
		}
	}

	return &testSuite{
		store:    store,
		audit:    auditSvc,
		accounts: accSvc,
		ledger:   ledSvc,
		closing:  clsSvc,
		reporter: repSvc,
	}
}

func TestFullDoubleEntryAccountingCycle(t *testing.T) {
	ts := newTestSuite(t)
	ctx := context.Background()

	twoMonthsAgo := time.Now().AddDate(0, -2, 0)
	janStart := time.Date(twoMonthsAgo.Year(), twoMonthsAgo.Month(), 1, 0, 0, 0, 0, time.UTC)
	jan10 := janStart.AddDate(0, 0, 9)
	jan15 := janStart.AddDate(0, 0, 14)
	jan20 := janStart.AddDate(0, 0, 19)
	jan25 := janStart.AddDate(0, 0, 24)
	janEnd := time.Date(janStart.Year(), janStart.Month()+1, 0, 23, 59, 59, 0, time.UTC)

	// 1. Owner invests $10,000 cash (by account name!)
	e1 := domain.NewJournalEntry(jan10, "Owner initial capital")
	e1.Reference = "CAP-001"
	e1.Lines = []domain.EntryLine{
		{AccountName: "Cash", Debit: 10000.00},
		{AccountName: "Owner's Capital", Credit: 10000.00},
	}
	if err := ts.ledger.PostEntry(ctx, e1); err != nil {
		t.Fatalf("post e1 failed: %v", err)
	}
	if e1.Status != domain.EntryStatusPosted || len(e1.ID) != 36 {
		t.Fatalf("expected DB UUID and posted status, got id=%s status=%s", e1.ID, e1.Status)
	}

	// 2. Purchase equipment for $3,000 cash
	e2 := domain.NewJournalEntry(jan15, "Buy equipment")
	e2.Lines = []domain.EntryLine{
		{AccountCode: "1500", Debit: 3000.00},
		{AccountCode: "1000", Credit: 3000.00},
	}
	if err := ts.ledger.PostEntry(ctx, e2); err != nil {
		t.Fatalf("post e2 failed: %v", err)
	}

	// 3. Record sales revenue $2,500 cash & contra-revenue return $200, plus $800 rent expense and $100 depreciation
	e3 := domain.NewJournalEntry(jan20, "Cash sales")
	e3.Lines = []domain.EntryLine{
		{AccountCode: "1000", Debit: 2500.00},
		{AccountCode: "4000", Credit: 2500.00},
	}
	if err := ts.ledger.PostEntry(ctx, e3); err != nil {
		t.Fatalf("post e3 failed: %v", err)
	}

	e4 := domain.NewJournalEntry(jan20, "Sales return (contra revenue)")
	e4.Lines = []domain.EntryLine{
		{AccountCode: "4010", Debit: 200.00},
		{AccountCode: "1000", Credit: 200.00},
	}
	if err := ts.ledger.PostEntry(ctx, e4); err != nil {
		t.Fatalf("post e4 failed: %v", err)
	}

	e5 := domain.NewJournalEntry(jan25, "Rent and depreciation")
	e5.Lines = []domain.EntryLine{
		{AccountCode: "6100", Debit: 800.00},
		{AccountCode: "1000", Credit: 800.00},
		{AccountCode: "6300", Debit: 100.00},
		{AccountCode: "1600", Credit: 100.00}, // Contra-asset credit!
	}
	if err := ts.ledger.PostEntry(ctx, e5); err != nil {
		t.Fatalf("post e5 (including contra-asset) failed: %v", err)
	}

	// 4. Owner's draw $500
	e6 := domain.NewJournalEntry(jan25, "Owner draw")
	e6.Lines = []domain.EntryLine{
		{AccountCode: "3200", Debit: 500.00},
		{AccountCode: "1000", Credit: 500.00},
	}
	if err := ts.ledger.PostEntry(ctx, e6); err != nil {
		t.Fatalf("post e6 failed: %v", err)
	}

	// 5. Verify Trial Balance is balanced and properly separates Debit/Credit columns
	tb, err := ts.ledger.GetTrialBalance(ctx)
	if err != nil {
		t.Fatalf("GetTrialBalance failed: %v", err)
	}
	if !tb["is_balanced"].(bool) {
		t.Fatalf("Trial balance not balanced: debits=%.2f credits=%.2f", tb["total_debits"], tb["total_credits"])
	}

	// 6. Verify Balance Sheet BEFORE closing STILL balances (includes unclosed net income = 2500 - 200 - 800 - 100 = 1400)!
	// Cash = 10000 - 3000 + 2500 - 200 - 800 - 500 = 8000
	// Equipment = 3000, Accum Depr = -100 => Total Assets = 8000 + 3000 - 100 = 10900
	// Equity = Owner Capital (10000) - Drawings (500) + Unclosed Net Income (1400) = 10900
	bsBefore, err := ts.reporter.GenerateBalanceSheet(ctx, janEnd)
	if err != nil {
		t.Fatalf("GenerateBalanceSheet failed: %v", err)
	}
	if !bsBefore["is_balanced"].(bool) {
		t.Fatalf("Balance sheet before close NOT balanced: assets=%.2f liab=%.2f eq=%.2f diff=%.2f",
			bsBefore["total_assets"], bsBefore["total_liabilities"], bsBefore["total_equity"], bsBefore["difference"])
	}
	if bsBefore["total_assets"].(float64) != 10900.00 {
		t.Fatalf("total_assets = %.2f, want 10900.00", bsBefore["total_assets"])
	}
	if bsBefore["current_period_earnings"].(float64) != 1400.00 {
		t.Fatalf("current_period_earnings = %.2f, want 1400.00", bsBefore["current_period_earnings"])
	}

	// 7. Verify Income Statement
	isBefore, err := ts.reporter.GenerateIncomeStatement(ctx, janStart, janEnd)
	if err != nil {
		t.Fatalf("GenerateIncomeStatement failed: %v", err)
	}
	if isBefore["total_revenue"].(float64) != 2300.00 || isBefore["total_expenses"].(float64) != 900.00 || isBefore["net_income"].(float64) != 1400.00 {
		t.Fatalf("unexpected P&L: rev=%.2f exp=%.2f net=%.2f", isBefore["total_revenue"], isBefore["total_expenses"], isBefore["net_income"])
	}

	// 8. Verify Cash Flow Statement
	cf, err := ts.reporter.GenerateCashFlowStatement(ctx, janStart, janEnd)
	if err != nil {
		t.Fatalf("GenerateCashFlowStatement failed: %v", err)
	}
	// Operating: +2500 - 200 - 800 = +1500
	// Investing: -3000
	// Financing: +10000 - 500 = +9500
	// Ending Cash = 8000
	if cf["net_operating_cash"].(float64) != 1500.00 ||
		cf["net_investing_cash"].(float64) != -3000.00 ||
		cf["net_financing_cash"].(float64) != 9500.00 ||
		cf["ending_cash"].(float64) != 8000.00 {
		t.Fatalf("unexpected cash flow: op=%.2f inv=%.2f fin=%.2f end=%.2f",
			cf["net_operating_cash"], cf["net_investing_cash"], cf["net_financing_cash"], cf["ending_cash"])
	}

	// 9. Verify General Ledger for Cash
	cashAcc, err := ts.accounts.GetAccountByCode(ctx, "1000")
	if err != nil {
		t.Fatalf("GetAccountByCode failed: %v", err)
	}
	ledger, err := ts.ledger.GetAccountLedger(ctx, cashAcc.ID.String(), janStart, janEnd)
	if err != nil {
		t.Fatalf("GetAccountLedger failed: %v", err)
	}
	if ledger["opening_balance"].(float64) != 0 || ledger["closing_balance"].(float64) != 8000.00 {
		t.Fatalf("unexpected ledger balances: open=%.2f close=%.2f", ledger["opening_balance"], ledger["closing_balance"])
	}
	if ledger["transaction_count"].(int) != 6 {
		t.Fatalf("expected 6 cash transactions, got %v", ledger["transaction_count"])
	}

	// 10. Month-end closing (including contra-revenue Sales Returns!)
	closingEntries, err := ts.closing.CloseMonth(ctx, janEnd)
	if err != nil {
		t.Fatalf("CloseMonth failed: %v", err)
	}
	if len(closingEntries) != 1 {
		t.Fatalf("expected 1 closing entry, got %d", len(closingEntries))
	}

	// Historical Income Statement MUST STILL show $1,400 net income after closing!
	isAfter, err := ts.reporter.GenerateIncomeStatement(ctx, janStart, janEnd)
	if err != nil {
		t.Fatalf("GenerateIncomeStatement after close failed: %v", err)
	}
	if isAfter["net_income"].(float64) != 1400.00 {
		t.Fatalf("Income statement wiped out by closing! net_income = %.2f", isAfter["net_income"])
	}

	// Balance Sheet after closing MUST STILL balance with unclosed_earnings = 0 and Retained Earnings = 1400!
	bsAfter, err := ts.reporter.GenerateBalanceSheet(ctx, janEnd)
	if err != nil {
		t.Fatalf("GenerateBalanceSheet after close failed: %v", err)
	}
	if !bsAfter["is_balanced"].(bool) || bsAfter["current_period_earnings"].(float64) != 0 {
		t.Fatalf("unexpected BS after close: balanced=%v unclosed=%.2f", bsAfter["is_balanced"], bsAfter["current_period_earnings"])
	}

	// Posting to the closed period MUST be rejected!
	lateEntry := domain.NewJournalEntry(jan25, "Backdated entry into closed month")
	lateEntry.Lines = []domain.EntryLine{
		{AccountCode: "1000", Debit: 50},
		{AccountCode: "4000", Credit: 50},
	}
	if err := ts.ledger.PostEntry(ctx, lateEntry); err == nil {
		t.Fatal("expected error when posting to closed fiscal period")
	}

	// Reopen period -> reverses closing entry and allows posting again
	if err := ts.closing.ReopenPeriod(ctx, janEnd, "Need to record adjustment"); err != nil {
		t.Fatalf("ReopenPeriod failed: %v", err)
	}
	if err := ts.ledger.PostEntry(ctx, lateEntry); err != nil {
		t.Fatalf("expected posting to reopened period to succeed, got: %v", err)
	}

	// Reverse lateEntry and verify Cash returns to $8,000
	revEntry, err := ts.ledger.ReverseEntry(ctx, lateEntry.ID, "Entered in error")
	if err != nil {
		t.Fatalf("ReverseEntry failed: %v", err)
	}
	if revEntry.EntryType != domain.EntryTypeReversing {
		t.Fatalf("expected EntryTypeReversing, got %s", revEntry.EntryType)
	}
	cashAfterRev, _ := ts.accounts.GetAccountByCode(ctx, "1000")
	if cashAfterRev.Balance != 800000 {
		t.Fatalf("Cash balance after reversal = %d cents, want 800000", cashAfterRev.Balance)
	}

	// Double-reversal must fail
	if _, err := ts.ledger.ReverseEntry(ctx, lateEntry.ID, "Second reversal"); err == nil {
		t.Fatal("expected error when reversing an already reversed entry")
	}

	// Audit trail check
	auditLogs, err := ts.audit.GetAuditTrail(ctx, "journal_entry", lateEntry.ID)
	if err != nil || len(auditLogs) < 2 {
		t.Fatalf("expected at least 2 audit logs (post + reverse) for lateEntry, got %d (err=%v)", len(auditLogs), err)
	}
}

func TestDraftEntryAndAccountLifecycle(t *testing.T) {
	ts := newTestSuite(t)
	ctx := context.Background()

	// Create draft entry -> must not change Cash balance
	draft := domain.NewJournalEntry(time.Now(), "Draft investment")
	draft.Lines = []domain.EntryLine{
		{AccountCode: "1000", Debit: 500},
		{AccountCode: "3000", Credit: 500},
	}
	if err := ts.ledger.CreateDraftEntry(ctx, draft); err != nil {
		t.Fatalf("CreateDraftEntry failed: %v", err)
	}
	if draft.Status != domain.EntryStatusDraft {
		t.Fatalf("expected draft status, got %s", draft.Status)
	}
	cashBefore, _ := ts.accounts.GetAccountByCode(ctx, "1000")
	if cashBefore.Balance != 0 {
		t.Fatalf("draft entry should not alter account balance, got %d", cashBefore.Balance)
	}

	// Post draft entry -> updates Cash balance to 500
	posted, err := ts.ledger.PostDraftEntry(ctx, draft.ID)
	if err != nil {
		t.Fatalf("PostDraftEntry failed: %v", err)
	}
	if posted.Status != domain.EntryStatusPosted {
		t.Fatalf("expected posted status, got %s", posted.Status)
	}
	cashAfter, _ := ts.accounts.GetAccountByCode(ctx, "1000")
	if cashAfter.Balance != 50000 {
		t.Fatalf("expected Cash balance 50000 cents, got %d", cashAfter.Balance)
	}

	// Cannot deactivate account with non-zero balance
	if err := ts.accounts.DeactivateAccount(ctx, cashAfter.ID.String()); err == nil {
		t.Fatal("expected error deactivating account with non-zero balance")
	}

	// Create zero-balance account, update it, deactivate it, and confirm posting to it fails
	tempAcc, err := ts.accounts.CreateAccount(ctx, domain.CreateAccountRequest{
		Code: "6999",
		Name: "Temp Expense",
		Type: domain.Expense,
	})
	if err != nil {
		t.Fatalf("CreateAccount failed: %v", err)
	}
	updated, err := ts.accounts.UpdateAccount(ctx, tempAcc.ID.String(), map[string]interface{}{
		"name":        "Temporary Expense",
		"description": "Updated desc",
	})
	if err != nil || updated.Name != "Temporary Expense" {
		t.Fatalf("UpdateAccount failed: err=%v acc=%+v", err, updated)
	}
	if err := ts.accounts.DeactivateAccount(ctx, tempAcc.ID.String()); err != nil {
		t.Fatalf("DeactivateAccount failed: %v", err)
	}

	inactivePost := domain.NewJournalEntry(time.Now(), "Post to inactive")
	inactivePost.Lines = []domain.EntryLine{
		{AccountCode: "6999", Debit: 10},
		{AccountCode: "1000", Credit: 10},
	}
	if err := ts.ledger.PostEntry(ctx, inactivePost); err == nil {
		t.Fatal("expected error posting to inactive account")
	}
}

func TestMultiLineOverdraftPreventionAndRollback(t *testing.T) {
	ts := newTestSuite(t)
	ctx := context.Background()

	// Seed Cash with $100
	e1 := domain.NewJournalEntry(time.Now(), "Initial cash")
	e1.Lines = []domain.EntryLine{
		{AccountCode: "1000", Debit: 100},
		{AccountCode: "3000", Credit: 100},
	}
	if err := ts.ledger.PostEntry(ctx, e1); err != nil {
		t.Fatalf("seed failed: %v", err)
	}

	// Split credit on Cash totaling $120 (> $100) must fail and roll back cleanly
	overdraft := domain.NewJournalEntry(time.Now(), "Two cash credits exceeding balance")
	overdraft.Lines = []domain.EntryLine{
		{AccountCode: "6100", Debit: 120},
		{AccountCode: "1000", Credit: 70},
		{AccountCode: "1000", Credit: 50},
	}
	if err := ts.ledger.PostEntry(ctx, overdraft); err == nil {
		t.Fatal("expected overdraft error for cumulative cash credits exceeding balance")
	}

	cash, _ := ts.accounts.GetAccountByCode(ctx, "1000")
	if cash.Balance != 10000 {
		t.Fatalf("expected Cash balance to remain 10000 after rollback, got %d", cash.Balance)
	}
}

func TestCloseYearAndLockedPeriod(t *testing.T) {
	ts := newTestSuite(t)
	ctx := context.Background()

	priorMonth := time.Now().AddDate(0, -2, 0)
	periodStart := time.Date(priorMonth.Year(), priorMonth.Month(), 1, 0, 0, 0, 0, time.UTC)
	periodEnd := time.Date(priorMonth.Year(), priorMonth.Month()+1, 0, 23, 59, 59, 0, time.UTC)

	// Capital $5,000, Revenue $2,000, Expense $500, Owner's Draw $400
	entries := []*domain.JournalEntry{
		{
			Date:        periodStart.AddDate(0, 0, 1),
			Description: "Capital",
			Lines: []domain.EntryLine{
				{AccountCode: "1000", Debit: 5000},
				{AccountCode: "3000", Credit: 5000},
			},
		},
		{
			Date:        periodStart.AddDate(0, 0, 2),
			Description: "Revenue",
			Lines: []domain.EntryLine{
				{AccountCode: "1000", Debit: 2000},
				{AccountCode: "4000", Credit: 2000},
			},
		},
		{
			Date:        periodStart.AddDate(0, 0, 3),
			Description: "Expense",
			Lines: []domain.EntryLine{
				{AccountCode: "6100", Debit: 500},
				{AccountCode: "1000", Credit: 500},
			},
		},
		{
			Date:        periodStart.AddDate(0, 0, 4),
			Description: "Owner draw",
			Lines: []domain.EntryLine{
				{AccountCode: "3200", Debit: 400},
				{AccountCode: "1000", Credit: 400},
			},
		},
	}
	for _, e := range entries {
		if err := ts.ledger.PostEntry(ctx, e); err != nil {
			t.Fatalf("PostEntry failed: %v", err)
		}
	}

	closingEntries, err := ts.closing.CloseYear(ctx, periodEnd)
	if err != nil {
		t.Fatalf("CloseYear failed: %v", err)
	}
	if len(closingEntries) != 2 {
		t.Fatalf("expected 2 closing entries (P&L + Drawings), got %d", len(closingEntries))
	}

	// Retained Earnings should be 2000 - 500 - 400 = 1100
	re, _ := ts.accounts.GetAccountByCode(ctx, "3100")
	if re.Balance != 110000 {
		t.Fatalf("Retained Earnings = %d cents, want 110000", re.Balance)
	}
	draw, _ := ts.accounts.GetAccountByCode(ctx, "3200")
	if draw.Balance != 0 {
		t.Fatalf("Owner's Drawings should be 0 after year close, got %d", draw.Balance)
	}

	// Lock the closed period and verify ReopenPeriod is rejected
	periods, err := ts.closing.ListFiscalPeriods(ctx)
	if err != nil || len(periods) == 0 {
		t.Fatalf("ListFiscalPeriods failed: %v", err)
	}
	if _, err := ts.closing.LockFiscalPeriod(ctx, periods[0].ID.String()); err != nil {
		t.Fatalf("LockFiscalPeriod failed: %v", err)
	}
	if err := ts.closing.ReopenPeriod(ctx, periodEnd, "Try reopen locked"); err == nil {
		t.Fatal("expected error reopening locked fiscal period")
	}
}
