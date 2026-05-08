package service

import (
	"accounting/internal/errors"
	"accounting/internal/logger"
	"accounting/internal/repo"
	"context"
	"fmt"
	"time"
)

type ReporterService struct {
	store  *repo.Store
	logger *logger.Logger
}

func NewReporterService(store *repo.Store, logger *logger.Logger) *ReporterService {
	return &ReporterService{
		store:  store,
		logger: logger,
	}
}

func (rs *ReporterService) GenerateIncomeStatement(ctx context.Context, startDate, endDate time.Time) (map[string]interface{}, error) {
	startTime := time.Now()
	
	rs.logger.InfoWithFields(ctx, "Generating income statement", map[string]interface{}{
		"start_date": startDate,
		"end_date":   endDate,
	})

	// Validate date range
	if startDate.After(endDate) {
		return nil, errors.NewValidationError("date_range", "start date must be before end date")
	}

	accounts, err := rs.store.Queries().ListAccounts(ctx)
	if err != nil {
		rs.logger.LogError(ctx, err, "Failed to retrieve accounts for income statement")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to retrieve accounts for income statement",
			err,
		)
	}

	var totalRevenue float64
	var totalExpenses float64
	revenues := []map[string]interface{}{}
	expenses := []map[string]interface{}{}

	for _, acc := range accounts {
		balance := fromCents(acc.Balance)
		if acc.Type == "Revenue" {
			totalRevenue += balance
			revenues = append(revenues, map[string]interface{}{
				"account_code": acc.Code,
				"account_name": acc.Name,
				"amount":       balance,
			})
		} else if acc.Type == "Expense" {
			totalExpenses += balance
			expenses = append(expenses, map[string]interface{}{
				"account_code": acc.Code,
				"account_name": acc.Name,
				"amount":       balance,
			})
		}
	}

	netIncome := totalRevenue - totalExpenses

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
			"is_profitable":     netIncome > 0,
			"revenue_count":     len(revenues),
			"expense_count":     len(expenses),
			"profit_margin":     calculateProfitMargin(netIncome, totalRevenue),
		},
	}

	// Log performance and business metrics
	duration := time.Since(startTime)
	rs.logger.LogPerformance(ctx, "generate_income_statement", duration, map[string]interface{}{
		"accounts_processed": len(accounts),
		"revenue_accounts":   len(revenues),
		"expense_accounts":   len(expenses),
	})

	rs.logger.LogBusinessEvent(ctx, "income_statement_generated", map[string]interface{}{
		"period_start":   startDate,
		"period_end":     endDate,
		"total_revenue":  totalRevenue,
		"total_expenses": totalExpenses,
		"net_income":     netIncome,
		"is_profitable":  netIncome > 0,
	})

	return result, nil
}

func (rs *ReporterService) GenerateBalanceSheet(ctx context.Context, asOfDate time.Time) (map[string]interface{}, error) {
	startTime := time.Now()
	
	rs.logger.InfoWithFields(ctx, "Generating balance sheet", map[string]interface{}{
		"as_of_date": asOfDate,
	})

	accounts, err := rs.store.Queries().ListAccounts(ctx)
	if err != nil {
		rs.logger.LogError(ctx, err, "Failed to retrieve accounts for balance sheet")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to retrieve accounts for balance sheet",
			err,
		)
	}

	var totalAssets float64
	var totalLiabilities float64
	var totalEquity float64

	assets := []map[string]interface{}{}
	liabilities := []map[string]interface{}{}
	equity := []map[string]interface{}{}

	for _, acc := range accounts {
		balance := fromCents(acc.Balance)
		accountInfo := map[string]interface{}{
			"account_code": acc.Code,
			"account_name": acc.Name,
			"balance":      balance,
		}

		switch acc.Type {
		case "Asset":
			totalAssets += balance
			assets = append(assets, accountInfo)
		case "Liability":
			totalLiabilities += balance
			liabilities = append(liabilities, accountInfo)
		case "Equity":
			totalEquity += balance
			equity = append(equity, accountInfo)
		}
	}

	// Check accounting equation: Assets = Liabilities + Equity
	isBalanced := isAccountingEquationBalanced(totalAssets, totalLiabilities, totalEquity)
	difference := totalAssets - (totalLiabilities + totalEquity)

	result := map[string]interface{}{
		"report_type":         "balance_sheet",
		"as_of_date":          asOfDate,
		"generated_at":        time.Now(),
		"assets":              assets,
		"total_assets":        totalAssets,
		"liabilities":         liabilities,
		"total_liabilities":   totalLiabilities,
		"equity":              equity,
		"total_equity":        totalEquity,
		"is_balanced":         isBalanced,
		"difference":          difference,
		"summary": map[string]interface{}{
			"asset_count":      len(assets),
			"liability_count":  len(liabilities),
			"equity_count":     len(equity),
			"debt_to_equity":   calculateDebtToEquity(totalLiabilities, totalEquity),
			"equity_ratio":     calculateEquityRatio(totalEquity, totalAssets),
		},
	}

	// Log performance and business metrics
	duration := time.Since(startTime)
	rs.logger.LogPerformance(ctx, "generate_balance_sheet", duration, map[string]interface{}{
		"accounts_processed": len(accounts),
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
			"difference":        difference,
		})
	}

	return result, nil
}

func (rs *ReporterService) GenerateCashFlowStatement(ctx context.Context, startDate, endDate time.Time) (map[string]interface{}, error) {
	// TODO: Implement cash flow statement
	// This would track cash inflows and outflows categorized by:
	// - Operating activities
	// - Investing activities  
	// - Financing activities
	
	rs.logger.LogBusinessEvent(ctx, "cash_flow_statement_requested", map[string]interface{}{
		"start_date": startDate,
		"end_date":   endDate,
	})

	return nil, errors.NewAppError(errors.ErrCodeInternal, "Cash flow statement not yet implemented")
}

func (rs *ReporterService) GenerateTrialBalance(ctx context.Context, asOfDate time.Time) (map[string]interface{}, error) {
	startTime := time.Now()
	
	accounts, err := rs.store.Queries().GetTrialBalance(ctx)
	if err != nil {
		rs.logger.LogError(ctx, err, "Failed to generate trial balance")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to generate trial balance",
			err,
		)
	}

	var totalDebits, totalCredits float64
	rows := []map[string]interface{}{}

	for _, acc := range accounts {
		balance := fromCents(acc.Balance)
		debitAmount := 0.0
		creditAmount := 0.0

		if acc.NormalBalance == "debit" {
			debitAmount = balance
			totalDebits += balance
		} else {
			creditAmount = balance
			totalCredits += balance
		}

		rows = append(rows, map[string]interface{}{
			"account_code": acc.Code,
			"account_name": acc.Name,
			"account_type": acc.Type,
			"debit":        debitAmount,
			"credit":       creditAmount,
		})
	}

	isBalanced := isTrialBalanceBalanced(totalDebits, totalCredits)
	
	result := map[string]interface{}{
		"report_type":    "trial_balance",
		"as_of_date":     asOfDate,
		"generated_at":   time.Now(),
		"accounts":       rows,
		"total_debits":   totalDebits,
		"total_credits":  totalCredits,
		"is_balanced":    isBalanced,
		"difference":     totalDebits - totalCredits,
	}

	// Log performance
	duration := time.Since(startTime)
	rs.logger.LogPerformance(ctx, "generate_trial_balance", duration, map[string]interface{}{
		"accounts_count": len(accounts),
		"is_balanced":    isBalanced,
	})

	return result, nil
}

// Helper functions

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

func isAccountingEquationBalanced(assets, liabilities, equity float64) bool {
	// Use string comparison to avoid floating point precision issues
	return fmt.Sprintf("%.2f", assets) == fmt.Sprintf("%.2f", liabilities+equity)
}

func isTrialBalanceBalanced(debits, credits float64) bool {
	// Use string comparison to avoid floating point precision issues
	return fmt.Sprintf("%.2f", debits) == fmt.Sprintf("%.2f", credits)
}
