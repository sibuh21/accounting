package service

import (
	"accounting/internal/domain"
	"accounting/internal/errors"
	"accounting/internal/logger"
	"accounting/internal/repo"
	"accounting/internal/repo/db"
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
)

type ReporterService struct {
	store  repo.DataStore
	logger *logger.Logger
}

func NewReporterService(store repo.DataStore, logger *logger.Logger) *ReporterService {
	return &ReporterService{
		store:  store,
		logger: logger,
	}
}

// GenerateIncomeStatement computes revenue, expenses, and net income strictly from
// non-closing posted journal entry lines within [startDate, endDate].
func (rs *ReporterService) GenerateIncomeStatement(ctx context.Context, startDate, endDate time.Time) (map[string]interface{}, error) {
	startTime := time.Now()

	rs.logger.InfoWithFields(ctx, "Generating income statement", map[string]interface{}{
		"start_date": startDate,
		"end_date":   endDate,
	})

	if startDate.After(endDate) {
		return nil, errors.NewValidationError("date_range", "start date must be before end date")
	}

	rows, err := rs.store.Queries().GetPeriodActivityByAccount(ctx, db.GetPeriodActivityByAccountParams{
		Date:   toPgTimestamptz(startDate),
		Date_2: toPgTimestamptz(endDate),
	})
	if err != nil {
		rs.logger.LogError(ctx, err, "Failed to retrieve period activity for income statement")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to retrieve accounts for income statement",
			err,
		)
	}

	var totalRevenueCents, totalExpenseCents int64
	revenues := []map[string]interface{}{}
	expenses := []map[string]interface{}{}

	for _, acc := range rows {
		switch acc.Type {
		case string(domain.Revenue):
			// Revenue increases with credits, decreases with debits (handles contra-revenue naturally)
			amountCents := acc.TotalCredit - acc.TotalDebit
			totalRevenueCents += amountCents
			revenues = append(revenues, map[string]interface{}{
				"account_code": acc.Code,
				"account_name": acc.Name,
				"amount":       fromCents(amountCents),
			})
		case string(domain.Expense):
			// Expense increases with debits, decreases with credits (handles contra-expense naturally)
			amountCents := acc.TotalDebit - acc.TotalCredit
			totalExpenseCents += amountCents
			expenses = append(expenses, map[string]interface{}{
				"account_code": acc.Code,
				"account_name": acc.Name,
				"amount":       fromCents(amountCents),
			})
		}
	}

	netIncomeCents := totalRevenueCents - totalExpenseCents
	totalRevenue := fromCents(totalRevenueCents)
	totalExpenses := fromCents(totalExpenseCents)
	netIncome := fromCents(netIncomeCents)

	result := map[string]interface{}{
		"report_type":    "income_statement",
		"period_start":   startDate,
		"period_end":     endDate,
		"generated_at":   time.Now(),
		"revenues":       revenues,
		"total_revenue":  totalRevenue,
		"expenses":       expenses,
		"total_expenses": totalExpenses,
		"net_income":     netIncome,
		"summary": map[string]interface{}{
			"is_profitable": netIncomeCents > 0,
			"revenue_count": len(revenues),
			"expense_count": len(expenses),
			"profit_margin": calculateProfitMargin(netIncome, totalRevenue),
		},
	}

	duration := time.Since(startTime)
	rs.logger.LogPerformance(ctx, "generate_income_statement", duration, map[string]interface{}{
		"accounts_processed": len(rows),
		"revenue_accounts":   len(revenues),
		"expense_accounts":   len(expenses),
	})

	rs.logger.LogBusinessEvent(ctx, "income_statement_generated", map[string]interface{}{
		"period_start":   startDate,
		"period_end":     endDate,
		"total_revenue":  totalRevenue,
		"total_expenses": totalExpenses,
		"net_income":     netIncome,
		"is_profitable":  netIncomeCents > 0,
	})

	return result, nil
}

// GenerateBalanceSheet computes Assets, Liabilities, Equity, and Current Period (Unclosed)
// Net Income as of asOfDate, properly accounting for contra accounts so Assets = Liabilities + Equity.
func (rs *ReporterService) GenerateBalanceSheet(ctx context.Context, asOfDate time.Time) (map[string]interface{}, error) {
	startTime := time.Now()

	rs.logger.InfoWithFields(ctx, "Generating balance sheet", map[string]interface{}{
		"as_of_date": asOfDate,
	})

	rows, err := rs.store.Queries().GetAccountBalancesAsOfDate(ctx, toPgTimestamptz(asOfDate))
	if err != nil {
		rs.logger.LogError(ctx, err, "Failed to retrieve accounts for balance sheet")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to retrieve accounts for balance sheet",
			err,
		)
	}

	var totalAssetsCents, totalLiabilitiesCents, totalEquityCents int64
	var unclosedRevenueCents, unclosedExpenseCents int64

	assets := []map[string]interface{}{}
	liabilities := []map[string]interface{}{}
	equity := []map[string]interface{}{}

	for _, acc := range rows {
		switch acc.Type {
		case string(domain.Asset):
			// Debit-minus-credit handles both normal assets (+) and contra-assets like Accum. Depreciation (-)
			netCents := acc.TotalDebit - acc.TotalCredit
			totalAssetsCents += netCents
			assets = append(assets, map[string]interface{}{
				"account_code": acc.Code,
				"account_name": acc.Name,
				"balance":      fromCents(netCents),
			})
		case string(domain.Liability):
			netCents := acc.TotalCredit - acc.TotalDebit
			totalLiabilitiesCents += netCents
			liabilities = append(liabilities, map[string]interface{}{
				"account_code": acc.Code,
				"account_name": acc.Name,
				"balance":      fromCents(netCents),
			})
		case string(domain.Equity):
			// Credit-minus-debit handles normal equity (+) and contra-equity like Owner's Drawings (-)
			netCents := acc.TotalCredit - acc.TotalDebit
			totalEquityCents += netCents
			equity = append(equity, map[string]interface{}{
				"account_code": acc.Code,
				"account_name": acc.Name,
				"balance":      fromCents(netCents),
			})
		case string(domain.Revenue):
			unclosedRevenueCents += acc.TotalCredit - acc.TotalDebit
		case string(domain.Expense):
			unclosedExpenseCents += acc.TotalDebit - acc.TotalCredit
		}
	}

	// Include unclosed net income in Equity so Assets = Liabilities + Equity holds before closing entries
	unclosedNetIncomeCents := unclosedRevenueCents - unclosedExpenseCents
	if unclosedNetIncomeCents != 0 {
		totalEquityCents += unclosedNetIncomeCents
		equity = append(equity, map[string]interface{}{
			"account_code": "NET-INC",
			"account_name": "Current Period Earnings (Unclosed)",
			"balance":      fromCents(unclosedNetIncomeCents),
		})
	}

	diffCents := totalAssetsCents - (totalLiabilitiesCents + totalEquityCents)
	isBalanced := diffCents == 0

	totalAssets := fromCents(totalAssetsCents)
	totalLiabilities := fromCents(totalLiabilitiesCents)
	totalEquity := fromCents(totalEquityCents)

	result := map[string]interface{}{
		"report_type":             "balance_sheet",
		"as_of_date":              asOfDate,
		"generated_at":            time.Now(),
		"assets":                  assets,
		"total_assets":            totalAssets,
		"liabilities":             liabilities,
		"total_liabilities":       totalLiabilities,
		"equity":                  equity,
		"total_equity":            totalEquity,
		"current_period_earnings": fromCents(unclosedNetIncomeCents),
		"is_balanced":             isBalanced,
		"difference":              fromCents(diffCents),
		"summary": map[string]interface{}{
			"asset_count":     len(assets),
			"liability_count": len(liabilities),
			"equity_count":    len(equity),
			"debt_to_equity":  calculateDebtToEquity(totalLiabilities, totalEquity),
			"equity_ratio":    calculateEquityRatio(totalEquity, totalAssets),
		},
	}

	duration := time.Since(startTime)
	rs.logger.LogPerformance(ctx, "generate_balance_sheet", duration, map[string]interface{}{
		"accounts_processed": len(rows),
		"asset_accounts":     len(assets),
		"liability_accounts": len(liabilities),
		"equity_accounts":    len(equity),
	})

	rs.logger.LogBusinessEvent(ctx, "balance_sheet_generated", map[string]interface{}{
		"as_of_date":        asOfDate,
		"total_assets":      totalAssets,
		"total_liabilities": totalLiabilities,
		"total_equity":      totalEquity,
		"is_balanced":       isBalanced,
	})

	if !isBalanced {
		rs.logger.WarnWithFields(ctx, "Balance sheet is not balanced", map[string]interface{}{
			"total_assets":      totalAssets,
			"total_liabilities": totalLiabilities,
			"total_equity":      totalEquity,
			"difference":        fromCents(diffCents),
		})
	}

	return result, nil
}

// GenerateCashFlowStatement builds a cash flow statement over [startDate, endDate]
// categorized into Operating, Investing, and Financing activities based on cash-touching entries.
func (rs *ReporterService) GenerateCashFlowStatement(ctx context.Context, startDate, endDate time.Time) (map[string]interface{}, error) {
	if startDate.After(endDate) {
		return nil, errors.NewValidationError("date_range", "start date must be before end date")
	}

	// Calculate beginning cash balance (< startDate)
	allBeforeStart, err := rs.store.Queries().GetAccountBalancesAsOfDate(ctx, toPgTimestamptz(startDate.Add(-time.Nanosecond)))
	if err != nil {
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to retrieve beginning cash balance", err)
	}

	var beginningCashCents int64
	for _, acc := range allBeforeStart {
		if isCashAccount(acc.Code, acc.Name) {
			beginningCashCents += acc.TotalDebit - acc.TotalCredit
		}
	}

	// Fetch all cash-touching entries in [startDate, endDate]
	cfRows, err := rs.store.Queries().GetCashFlowEntries(ctx, db.GetCashFlowEntriesParams{
		Date:   toPgTimestamptz(startDate),
		Date_2: toPgTimestamptz(endDate),
	})
	if err != nil {
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to retrieve cash flow entries", err)
	}

	// Group rows by journal_entry_id
	type cfLine struct {
		accountID   uuid.UUID
		accountCode string
		accountName string
		accountType string
		debit       int64
		credit      int64
	}
	type cfEntry struct {
		date        time.Time
		description string
		reference   string
		lines       []cfLine
	}

	entryOrder := []uuid.UUID{}
	entriesByID := make(map[uuid.UUID]*cfEntry)
	for _, r := range cfRows {
		e, exists := entriesByID[r.JournalEntryID]
		if !exists {
			e = &cfEntry{
				date:        r.EntryDate.Time,
				description: r.EntryDescription,
				reference:   fromPgText(r.EntryReference),
			}
			entriesByID[r.JournalEntryID] = e
			entryOrder = append(entryOrder, r.JournalEntryID)
		}
		e.lines = append(e.lines, cfLine{
			accountID:   r.AccountID,
			accountCode: r.AccountCode,
			accountName: r.AccountName,
			accountType: r.AccountType,
			debit:       r.Debit,
			credit:      r.Credit,
		})
	}

	var operatingCents, investingCents, financingCents int64
	operatingItems := []map[string]interface{}{}
	investingItems := []map[string]interface{}{}
	financingItems := []map[string]interface{}{}

	for _, id := range entryOrder {
		e := entriesByID[id]
		var cashNetCents int64
		var nonCashLines []cfLine

		for _, l := range e.lines {
			if isCashAccount(l.accountCode, l.accountName) {
				cashNetCents += l.debit - l.credit
			} else {
				nonCashLines = append(nonCashLines, l)
			}
		}

		if cashNetCents == 0 || len(nonCashLines) == 0 {
			continue
		}

		// Attribute cash inflow to non-cash credit lines, and cash outflow to non-cash debit lines.
		// By double-entry balance, the relevant non-cash side total is guaranteed > 0.
		catWeights := map[string]int64{}
		var totalWeight int64
		for _, l := range nonCashLines {
			w := l.debit
			if cashNetCents > 0 {
				w = l.credit
			}
			if w <= 0 {
				continue
			}
			cat := classifyCashFlowCategory(l.accountCode, l.accountName, l.accountType)
			catWeights[cat] += w
			totalWeight += w
		}

		if totalWeight == 0 {
			continue
		}

		// Allocate exact cents across categories preserving sum == cashNetCents
		allocated := map[string]int64{}
		var allocatedSum int64
		largestCat := ""
		var largestWeight int64
		for _, cat := range []string{"operating", "investing", "financing"} {
			w := catWeights[cat]
			if w == 0 {
				continue
			}
			if w > largestWeight {
				largestWeight = w
				largestCat = cat
			}
			share := (cashNetCents * w) / totalWeight
			allocated[cat] = share
			allocatedSum += share
		}
		if largestCat != "" && allocatedSum != cashNetCents {
			allocated[largestCat] += cashNetCents - allocatedSum
		}

		for _, cat := range []string{"operating", "investing", "financing"} {
			amt := allocated[cat]
			if amt == 0 {
				continue
			}
			item := map[string]interface{}{
				"journal_entry_id": id.String(),
				"date":             e.date,
				"description":      e.description,
				"reference":        e.reference,
				"amount":           fromCents(amt),
			}
			switch cat {
			case "investing":
				investingCents += amt
				investingItems = append(investingItems, item)
			case "financing":
				financingCents += amt
				financingItems = append(financingItems, item)
			default:
				operatingCents += amt
				operatingItems = append(operatingItems, item)
			}
		}
	}

	netChangeCents := operatingCents + investingCents + financingCents
	endingCashCents := beginningCashCents + netChangeCents

	rs.logger.LogBusinessEvent(ctx, "cash_flow_statement_generated", map[string]interface{}{
		"start_date":     startDate,
		"end_date":       endDate,
		"beginning_cash": fromCents(beginningCashCents),
		"net_change":     fromCents(netChangeCents),
		"ending_cash":    fromCents(endingCashCents),
	})

	return map[string]interface{}{
		"report_type":            "cash_flow_statement",
		"period_start":           startDate,
		"period_end":             endDate,
		"generated_at":           time.Now(),
		"beginning_cash":         fromCents(beginningCashCents),
		"operating_activities":   operatingItems,
		"net_operating_cash":     fromCents(operatingCents),
		"investing_activities":   investingItems,
		"net_investing_cash":     fromCents(investingCents),
		"financing_activities":   financingItems,
		"net_financing_cash":     fromCents(financingCents),
		"net_change_in_cash":     fromCents(netChangeCents),
		"ending_cash":            fromCents(endingCashCents),
	}, nil
}

// GenerateTrialBalance generates a trial balance as of asOfDate from posted journal entries.
func (rs *ReporterService) GenerateTrialBalance(ctx context.Context, asOfDate time.Time) (map[string]interface{}, error) {
	startTime := time.Now()

	accounts, err := rs.store.Queries().GetAccountBalancesAsOfDate(ctx, toPgTimestamptz(asOfDate))
	if err != nil {
		rs.logger.LogError(ctx, err, "Failed to generate trial balance")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to generate trial balance",
			err,
		)
	}

	var totalDebitCents, totalCreditCents int64
	rows := make([]map[string]interface{}, 0, len(accounts))

	for _, acc := range accounts {
		signedBalanceCents := computeNetBalanceCents(acc.NormalBalance, acc.TotalDebit, acc.TotalCredit)
		debitCents, creditCents := splitDebitCredit(acc.NormalBalance, signedBalanceCents)

		totalDebitCents += debitCents
		totalCreditCents += creditCents

		rows = append(rows, map[string]interface{}{
			"account_code":   acc.Code,
			"account_name":   acc.Name,
			"account_type":   acc.Type,
			"normal_balance": acc.NormalBalance,
			"debit":          fromCents(debitCents),
			"credit":         fromCents(creditCents),
		})
	}

	isBalanced := totalDebitCents == totalCreditCents

	result := map[string]interface{}{
		"report_type":   "trial_balance",
		"as_of_date":    asOfDate,
		"generated_at":  time.Now(),
		"accounts":      rows,
		"total_debits":  fromCents(totalDebitCents),
		"total_credits": fromCents(totalCreditCents),
		"is_balanced":   isBalanced,
		"difference":    fromCents(totalDebitCents - totalCreditCents),
	}

	duration := time.Since(startTime)
	rs.logger.LogPerformance(ctx, "generate_trial_balance", duration, map[string]interface{}{
		"accounts_count": len(accounts),
		"is_balanced":    isBalanced,
	})

	return result, nil
}

// Helper functions

func isCashAccount(code, name string) bool {
	return code == "1000" || strings.Contains(strings.ToLower(name), "cash")
}

func classifyCashFlowCategory(code, name, accountType string) string {
	lowerName := strings.ToLower(name)
	switch accountType {
	case string(domain.Equity):
		return "financing"
	case string(domain.Liability):
		if strings.Contains(lowerName, "note") || strings.Contains(lowerName, "loan") || strings.Contains(lowerName, "debt") || code == "2200" {
			return "financing"
		}
		return "operating"
	case string(domain.Asset):
		if strings.Contains(lowerName, "accumulated depreciation") {
			return "operating"
		}
		if strings.Contains(lowerName, "equipment") || strings.Contains(lowerName, "property") ||
			strings.Contains(lowerName, "plant") || strings.Contains(lowerName, "machinery") ||
			strings.Contains(lowerName, "building") || strings.Contains(lowerName, "land") ||
			strings.HasPrefix(code, "15") {
			return "investing"
		}
		return "operating"
	default:
		return "operating"
	}
}

func calculateProfitMargin(netIncome, totalRevenue float64) float64 {
	if totalRevenue == 0 {
		return 0
	}
	return (netIncome / totalRevenue) * 100
}

func calculateDebtToEquity(totalLiabilities, totalEquity float64) float64 {
	if totalEquity == 0 {
		return 0
	}
	return totalLiabilities / totalEquity
}

func calculateEquityRatio(totalEquity, totalAssets float64) float64 {
	if totalAssets == 0 {
		return 0
	}
	return (totalEquity / totalAssets) * 100
}
