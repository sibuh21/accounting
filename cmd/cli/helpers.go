package main

import (
	"accounting/internal/domain"
	"accounting/internal/errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Helper methods for the CLI

func (cli *AccountingCLI) postJournalEntry(entry *domain.JournalEntry) error {
	// Resolve account IDs
	if err := cli.resolveAccountIDs(entry); err != nil {
		return err
	}

	// Post the entry
	return cli.ledgerSvc.PostEntry(cli.ctx, entry)
}

func (cli *AccountingCLI) resolveAccountIDs(entry *domain.JournalEntry) error {
	accounts, err := cli.accountSvc.ListAccounts(cli.ctx)
	if err != nil {
		return fmt.Errorf("failed to retrieve accounts: %w", err)
	}

	nameToID := make(map[string]string)
	for _, acc := range accounts {
		nameToID[acc.Name] = acc.ID.String()
		nameToID[acc.Code] = acc.ID.String()
		// Also allow case-insensitive matching
		nameToID[strings.ToLower(acc.Name)] = acc.ID.String()
		nameToID[strings.ToLower(acc.Code)] = acc.ID.String()
	}

	for i := range entry.Lines {
		line := &entry.Lines[i]

		// Try exact match first
		if id, exists := nameToID[line.AccountName]; exists {
			line.AccountID = id
			continue
		}

		// Try case-insensitive match
		if id, exists := nameToID[strings.ToLower(line.AccountName)]; exists {
			line.AccountID = id
			continue
		}

		return fmt.Errorf("account not found: %s", line.AccountName)
	}

	return nil
}

func (cli *AccountingCLI) handleError(context string, err error) {
	cli.logger.LogError(cli.ctx, err, context)

	if appErr := errors.GetAppError(err); appErr != nil {
		fmt.Printf("❌ %s: %s\n", context, appErr.Message)
		if appErr.Details != nil {
			fmt.Println("📋 Details:")
			for key, value := range appErr.Details {
				fmt.Printf("  • %s: %v\n", key, value)
			}
		}
	} else {
		fmt.Printf("❌ %s: %v\n", context, err)
	}
}

func (cli *AccountingCLI) getValidatedAmount(prompt string) float64 {
	for {
		fmt.Printf("💰 %s: $", prompt)
		amount := cli.getFloatInput()

		if amount < 0 {
			fmt.Println("❌ Amount cannot be negative")
			continue
		}

		if amount == 0 {
			fmt.Println("❌ Amount must be greater than zero")
			continue
		}

		// Validate precision (max 2 decimal places)
		if err := cli.validator.ValidateAmount(amount, "amount"); err != nil {
			cli.handleError("Invalid amount", err)
			continue
		}

		return amount
	}
}

func (cli *AccountingCLI) getFloatInput() float64 {
	cli.scanner.Scan()
	input := strings.TrimSpace(cli.scanner.Text())

	// Remove dollar sign if present
	input = strings.TrimPrefix(input, "$")

	val, err := strconv.ParseFloat(input, 64)
	if err != nil {
		return 0
	}
	return val
}

func (cli *AccountingCLI) getIntInput() int {
	cli.scanner.Scan()
	input := strings.TrimSpace(cli.scanner.Text())

	val, err := strconv.Atoi(input)
	if err != nil {
		return 0
	}
	return val
}

func (cli *AccountingCLI) getStringInput() string {
	cli.scanner.Scan()
	return strings.TrimSpace(cli.scanner.Text())
}

func (cli *AccountingCLI) showAccountsByType(accountType string) {
	accounts, err := cli.accountSvc.ListAccounts(cli.ctx)
	if err != nil {
		fmt.Printf("❌ Failed to retrieve accounts: %v\n", err)
		return
	}

	fmt.Printf("\n📋 Available %s Accounts:\n", accountType)
	fmt.Println(strings.Repeat("-", 50))

	found := false
	for _, acc := range accounts {
		if acc.Type == accountType {
			fmt.Printf("  %s - %s\n", acc.Code, acc.Name)
			found = true
		}
	}

	if !found {
		fmt.Printf("  No %s accounts found\n", accountType)
	}
	fmt.Println()
}

func (cli *AccountingCLI) viewAccounts() {
	fmt.Println("\n📋 CHART OF ACCOUNTS")
	fmt.Println(strings.Repeat("=", 80))

	accounts, err := cli.accountSvc.ListAccounts(cli.ctx)
	if err != nil {
		cli.handleError("Failed to retrieve accounts", err)
		return
	}

	// Group accounts by type
	accountsByType := make(map[string][]interface{})
	for _, acc := range accounts {
		accountsByType[acc.Type] = append(accountsByType[acc.Type], map[string]interface{}{
			"code":    acc.Code,
			"name":    acc.Name,
			"balance": float64(acc.Balance) / 100.0, // Convert from cents
		})
	}

	// Display accounts by type
	types := []string{"Asset", "Liability", "Equity", "Revenue", "Expense"}
	for _, accountType := range types {
		if accounts, exists := accountsByType[accountType]; exists {
			fmt.Printf("\n💼 %s ACCOUNTS:\n", strings.ToUpper(accountType))
			fmt.Printf("%-8s %-30s %15s\n", "Code", "Name", "Balance")
			fmt.Println(strings.Repeat("-", 55))

			for _, acc := range accounts {
				accMap := acc.(map[string]interface{})
				fmt.Printf("%-8s %-30s %15.2f\n",
					accMap["code"],
					accMap["name"],
					accMap["balance"])
			}
		}
	}

	fmt.Printf("\n📊 Total Accounts: %d\n", len(accounts))
}

func (cli *AccountingCLI) viewTrialBalance() {
	fmt.Println("\n⚖️ TRIAL BALANCE")
	fmt.Println(strings.Repeat("=", 70))

	tb, err := cli.ledgerSvc.GetTrialBalance(cli.ctx)
	if err != nil {
		cli.handleError("Failed to generate trial balance", err)
		return
	}

	fmt.Printf("Generated: %s\n\n", time.Now().Format("2006-01-02 15:04:05"))
	fmt.Printf("%-8s %-30s %14s %14s\n", "Code", "Account Name", "Debit", "Credit")
	fmt.Println(strings.Repeat("-", 70))

	accounts := tb["accounts"].([]map[string]interface{})
	for _, acc := range accounts {
		fmt.Printf("%-8s %-30s %14.2f %14.2f\n",
			acc["code"],
			acc["name"],
			acc["debit"],
			acc["credit"])
	}

	fmt.Println(strings.Repeat("-", 70))
	fmt.Printf("%-39s %14.2f %14.2f\n", "Totals:", tb["total_debits"], tb["total_credits"])
	fmt.Println(strings.Repeat("=", 70))

	if tb["is_balanced"].(bool) {
		fmt.Println("✅ BALANCED - Debits equal Credits")
	} else {
		fmt.Println("❌ NOT BALANCED - Debits do not equal Credits")
		difference := tb["total_debits"].(float64) - tb["total_credits"].(float64)
		fmt.Printf("Difference: %.2f\n", difference)
	}
}

func (cli *AccountingCLI) viewIncomeStatement() {
	fmt.Println("\n📈 INCOME STATEMENT (P&L)")
	fmt.Println(strings.Repeat("=", 50))

	fmt.Print("📅 Enter month (1-12, default current): ")
	monthInput := cli.getStringInput()

	month := int(time.Now().Month())
	year := time.Now().Year()

	if monthInput != "" {
		if m := cli.parseMonth(monthInput); m > 0 {
			month = m
		}
	}

	fmt.Print("📅 Enter year (default current): ")
	yearInput := cli.getStringInput()
	if yearInput != "" {
		if y, err := strconv.Atoi(yearInput); err == nil && y > 1900 && y < 2100 {
			year = y
		}
	}

	startDate := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.Local)
	endDate := time.Date(year, time.Month(month)+1, 0, 23, 59, 59, 999999999, time.Local)

	pnl, err := cli.reporterSvc.GenerateIncomeStatement(cli.ctx, startDate, endDate)
	if err != nil {
		cli.handleError("Failed to generate income statement", err)
		return
	}

	fmt.Printf("\nPERIOD: %s to %s\n",
		startDate.Format("January 2, 2006"),
		endDate.Format("January 2, 2006"))
	fmt.Println(strings.Repeat("=", 50))

	// Revenue section
	fmt.Println("\n💰 REVENUES:")
	fmt.Println(strings.Repeat("-", 40))
	revenues := pnl["revenues"].([]map[string]interface{})
	for _, rev := range revenues {
		fmt.Printf("  %-25s %12.2f\n", rev["account_name"], rev["amount"])
	}
	fmt.Printf("  %s %12.2f\n", strings.Repeat("-", 25), pnl["total_revenue"])
	fmt.Printf("  %-25s %12.2f\n", "TOTAL REVENUE", pnl["total_revenue"])

	// Expenses section
	fmt.Println("\n💸 EXPENSES:")
	fmt.Println(strings.Repeat("-", 40))
	expenses := pnl["expenses"].([]map[string]interface{})
	for _, exp := range expenses {
		fmt.Printf("  %-25s %12.2f\n", exp["account_name"], exp["amount"])
	}
	fmt.Printf("  %s %12.2f\n", strings.Repeat("-", 25), pnl["total_expenses"])
	fmt.Printf("  %-25s %12.2f\n", "TOTAL EXPENSES", pnl["total_expenses"])

	// Net income
	fmt.Println(strings.Repeat("=", 40))
	netIncome := pnl["net_income"].(float64)
	if netIncome >= 0 {
		fmt.Printf("  %-25s %12.2f ✅\n", "NET INCOME", netIncome)
	} else {
		fmt.Printf("  %-25s %12.2f ❌\n", "NET LOSS", netIncome)
	}
	fmt.Println(strings.Repeat("=", 40))

	// Summary if available
	if summary, exists := pnl["summary"]; exists {
		summaryMap := summary.(map[string]interface{})
		if profitMargin, exists := summaryMap["profit_margin"]; exists {
			fmt.Printf("\n📊 Profit Margin: %.1f%%\n", profitMargin)
		}
	}
}

func (cli *AccountingCLI) viewBalanceSheet() {
	fmt.Println("\n📊 BALANCE SHEET")
	fmt.Println(strings.Repeat("=", 60))

	fmt.Print("📅 As of date (YYYY-MM-DD, default today): ")
	dateInput := cli.getStringInput()

	asOfDate := time.Date(time.Now().Year(), time.Now().Month(), time.Now().Day(), 23, 59, 59, 999999999, time.Local)
	if dateInput != "" {
		if parsed, err := time.Parse("2006-01-02", dateInput); err == nil {
			asOfDate = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 23, 59, 59, 999999999, time.Local)
		}
	}

	bs, err := cli.reporterSvc.GenerateBalanceSheet(cli.ctx, asOfDate)
	if err != nil {
		cli.handleError("Failed to generate balance sheet", err)
		return
	}

	fmt.Printf("\nAS OF: %s\n", asOfDate.Format("January 2, 2006"))
	fmt.Println(strings.Repeat("=", 60))

	// Assets
	fmt.Println("\n🏢 ASSETS:")
	fmt.Println(strings.Repeat("-", 40))
	assets := bs["assets"].([]map[string]interface{})
	for _, asset := range assets {
		fmt.Printf("  %-25s %12.2f\n", asset["account_name"], asset["balance"])
	}
	fmt.Printf("  %s %12.2f\n", strings.Repeat("-", 25), bs["total_assets"])
	fmt.Printf("  %-25s %12.2f\n", "TOTAL ASSETS", bs["total_assets"])

	// Liabilities
	fmt.Println("\n💳 LIABILITIES:")
	fmt.Println(strings.Repeat("-", 40))
	liabilities := bs["liabilities"].([]map[string]interface{})
	for _, liability := range liabilities {
		fmt.Printf("  %-25s %12.2f\n", liability["account_name"], liability["balance"])
	}
	fmt.Printf("  %s %12.2f\n", strings.Repeat("-", 25), bs["total_liabilities"])
	fmt.Printf("  %-25s %12.2f\n", "TOTAL LIABILITIES", bs["total_liabilities"])

	// Equity
	fmt.Println("\n🏛️ EQUITY:")
	fmt.Println(strings.Repeat("-", 40))
	equity := bs["equity"].([]map[string]interface{})
	for _, eq := range equity {
		fmt.Printf("  %-25s %12.2f\n", eq["account_name"], eq["balance"])
	}
	fmt.Printf("  %s %12.2f\n", strings.Repeat("-", 25), bs["total_equity"])
	fmt.Printf("  %-25s %12.2f\n", "TOTAL EQUITY", bs["total_equity"])

	// Total liabilities + equity
	totalLiabEq := bs["total_liabilities"].(float64) + bs["total_equity"].(float64)
	fmt.Println(strings.Repeat("=", 40))
	fmt.Printf("  %-25s %12.2f\n", "TOTAL LIAB + EQUITY", totalLiabEq)

	// Balance check
	if bs["is_balanced"].(bool) {
		fmt.Println("\n✅ BALANCED - Assets = Liabilities + Equity")
	} else {
		fmt.Println("\n❌ NOT BALANCED")
		fmt.Printf("Difference: %.2f\n", bs["difference"])
	}
}

func (cli *AccountingCLI) viewAllEntries() {
	fmt.Println("\n📄 ALL JOURNAL ENTRIES")
	fmt.Println(strings.Repeat("=", 80))

	entries, err := cli.accountSvc.GetEntries(cli.ctx)
	if err != nil {
		cli.handleError("Failed to retrieve journal entries", err)
		return
	}

	if len(entries) == 0 {
		fmt.Println("📭 No journal entries found")
		return
	}

	fmt.Printf("Total Entries: %d\n\n", len(entries))
	fmt.Printf("%-12s %-15s %-40s\n", "Date", "ID", "Description")
	fmt.Println(strings.Repeat("-", 80))

	for _, entry := range entries {
		// Truncate description if too long
		desc := entry.Description
		if len(desc) > 37 {
			desc = desc[:37] + "..."
		}

		fmt.Printf("%-12s %-15s %-40s\n",
			entry.Date.Time.Format("2006-01-02"),
			entry.ID.String()[:8]+"...", // Show first 8 chars of ID
			desc)
	}

	fmt.Println("\n💡 Use option 13 to view detailed ledger for specific accounts")
}

func (cli *AccountingCLI) reverseEntry() {
	fmt.Println("\n↩️ REVERSE JOURNAL ENTRY")
	fmt.Println(strings.Repeat("-", 35))

	fmt.Print("📄 Enter journal entry ID: ")
	entryID := cli.getStringInput()
	if entryID == "" {
		fmt.Println("❌ Entry ID is required")
		return
	}

	fmt.Print("📝 Enter reversal reason: ")
	reason := cli.getStringInput()
	if reason == "" {
		fmt.Println("❌ Reversal reason is required")
		return
	}

	revEntry, err := cli.ledgerSvc.ReverseEntry(cli.ctx, entryID, reason)
	if err != nil {
		cli.handleError("Failed to reverse entry", err)
		return
	}

	fmt.Printf("\n✅ Successfully reversed journal entry: %s\n", entryID)
	fmt.Printf("📄 Reversing Entry ID: %s\n", revEntry.ID)
	fmt.Printf("📝 Reason: %s\n", reason)

	cli.logger.LogBusinessEvent(cli.ctx, "entry_reversed_cli", map[string]interface{}{
		"original_entry_id":  entryID,
		"reversing_entry_id": revEntry.ID,
		"reason":             reason,
	})
}

func (cli *AccountingCLI) closeMonth() {
	fmt.Println("\n🔒 CLOSE MONTH")
	fmt.Println(strings.Repeat("-", 20))

	fmt.Print("📅 Enter month-end date (YYYY-MM-DD, default last day of current month): ")
	dateInput := cli.getStringInput()

	now := time.Now()
	monthEnd := time.Date(now.Year(), now.Month()+1, 0, 23, 59, 59, 999999999, now.Location())
	if dateInput != "" {
		if parsed, err := time.Parse("2006-01-02", dateInput); err == nil {
			monthEnd = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 23, 59, 59, 999999999, now.Location())
		}
	}

	fmt.Printf("⚠️  This will close the month ending %s\n", monthEnd.Format("January 2, 2006"))
	fmt.Print("Are you sure? (y/N): ")

	if strings.ToLower(cli.getStringInput()) != "y" {
		fmt.Println("❌ Month closing cancelled")
		return
	}

	entries, err := cli.closingSvc.CloseMonth(cli.ctx, monthEnd)
	if err != nil {
		cli.handleError("Failed to close month", err)
		return
	}

	fmt.Printf("\n✅ Successfully closed month ending %s\n", monthEnd.Format("January 2, 2006"))
	fmt.Printf("📄 Created %d closing entries\n", len(entries))

	for i, entry := range entries {
		fmt.Printf("  %d. Entry ID: %s\n", i+1, entry.ID)
	}

	cli.logger.LogBusinessEvent(cli.ctx, "month_closed_cli", map[string]interface{}{
		"month_end":       monthEnd,
		"entries_created": len(entries),
	})
}

func (cli *AccountingCLI) viewAccountLedger() {
	fmt.Println("\n📖 ACCOUNT LEDGER")
	fmt.Println(strings.Repeat("-", 25))

	// Show available accounts
	cli.viewAccounts()

	fmt.Print("🏷️  Enter account code or name: ")
	accountInput := cli.getStringInput()
	if accountInput == "" {
		fmt.Println("❌ Account is required")
		return
	}

	// Find account ID
	accounts, err := cli.accountSvc.ListAccounts(cli.ctx)
	if err != nil {
		cli.handleError("Failed to retrieve accounts", err)
		return
	}

	var accountID string
	var accountName string
	for _, acc := range accounts {
		if acc.Code == accountInput || acc.Name == accountInput ||
			strings.EqualFold(acc.Code, accountInput) || strings.EqualFold(acc.Name, accountInput) {
			accountID = acc.ID.String()
			accountName = acc.Name
			break
		}
	}

	if accountID == "" {
		fmt.Printf("❌ Account not found: %s\n", accountInput)
		return
	}

	// Date range
	fmt.Print("📅 Start date (YYYY-MM-DD, default 30 days ago): ")
	startInput := cli.getStringInput()
	startDate := time.Now().AddDate(0, 0, -30)
	if startInput != "" {
		if parsed, err := time.Parse("2006-01-02", startInput); err == nil {
			startDate = parsed
		}
	}

	fmt.Print("📅 End date (YYYY-MM-DD, default today): ")
	endInput := cli.getStringInput()
	endDate := time.Date(time.Now().Year(), time.Now().Month(), time.Now().Day(), 23, 59, 59, 999999999, time.Local)
	if endInput != "" {
		if parsed, err := time.Parse("2006-01-02", endInput); err == nil {
			endDate = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 23, 59, 59, 999999999, time.Local)
		}
	}

	ledger, err := cli.ledgerSvc.GetAccountLedger(cli.ctx, accountID, startDate, endDate)
	if err != nil {
		cli.handleError("Failed to generate account ledger", err)
		return
	}

	fmt.Printf("\n📖 LEDGER FOR: %s (%s)\n", accountName, ledger["account_code"])
	fmt.Printf("📅 PERIOD: %s to %s\n",
		startDate.Format("2006-01-02"),
		endDate.Format("2006-01-02"))
	fmt.Printf("💰 OPENING BALANCE: $%.2f\n", ledger["opening_balance"])
	fmt.Println(strings.Repeat("=", 95))
	fmt.Printf("%-12s %-14s %-30s %11s %11s %12s\n", "Date", "Reference", "Description", "Debit", "Credit", "Balance")
	fmt.Println(strings.Repeat("-", 95))

	txs := ledger["transactions"].([]map[string]interface{})
	if len(txs) == 0 {
		fmt.Println("  No posted transactions in this period.")
	} else {
		for _, tx := range txs {
			desc := tx["description"].(string)
			if len(desc) > 28 {
				desc = desc[:25] + "..."
			}
			ref := tx["reference"].(string)
			if len(ref) > 12 {
				ref = ref[:12]
			}
			fmt.Printf("%-12s %-14s %-30s %11.2f %11.2f %12.2f\n",
				tx["date"].(time.Time).Format("2006-01-02"),
				ref,
				desc,
				tx["debit"],
				tx["credit"],
				tx["running_balance"])
		}
	}

	fmt.Println(strings.Repeat("-", 95))
	fmt.Printf("%-58s %11.2f %11.2f %12.2f\n",
		"Totals / Closing Balance:",
		ledger["total_debits"],
		ledger["total_credits"],
		ledger["closing_balance"])
	fmt.Println(strings.Repeat("=", 95))
}

func (cli *AccountingCLI) showSystemStatus() {
	fmt.Println("\n🔍 SYSTEM STATUS")
	fmt.Println(strings.Repeat("=", 40))

	// Account counts
	accounts, err := cli.accountSvc.ListAccounts(cli.ctx)
	if err != nil {
		fmt.Printf("❌ Failed to get account count: %v\n", err)
	} else {
		accountsByType := make(map[string]int)
		for _, acc := range accounts {
			accountsByType[acc.Type]++
		}

		fmt.Printf("📊 ACCOUNTS:\n")
		fmt.Printf("  Total: %d\n", len(accounts))
		for accType, count := range accountsByType {
			fmt.Printf("  %s: %d\n", accType, count)
		}
	}

	// Journal entries count
	entries, err := cli.accountSvc.GetEntries(cli.ctx)
	if err != nil {
		fmt.Printf("❌ Failed to get entries count: %v\n", err)
	} else {
		fmt.Printf("\n📄 JOURNAL ENTRIES: %d\n", len(entries))
	}

	// Trial balance status
	tb, err := cli.ledgerSvc.GetTrialBalance(cli.ctx)
	if err != nil {
		fmt.Printf("❌ Failed to get trial balance: %v\n", err)
	} else {
		fmt.Printf("\n⚖️ TRIAL BALANCE:\n")
		if tb["is_balanced"].(bool) {
			fmt.Printf("  Status: ✅ Balanced\n")
		} else {
			fmt.Printf("  Status: ❌ Not Balanced\n")
		}
		fmt.Printf("  Total Debits: $%.2f\n", tb["total_debits"])
		fmt.Printf("  Total Credits: $%.2f\n", tb["total_credits"])
	}

	fmt.Printf("\n🕐 Last Updated: %s\n", time.Now().Format("2006-01-02 15:04:05"))
	fmt.Printf("🔗 API Documentation: http://localhost:8080/swagger/index.html\n")
}

func (cli *AccountingCLI) parseMonth(input string) int {
	// Try parsing as number first
	if month, err := strconv.Atoi(input); err == nil {
		if month >= 1 && month <= 12 {
			return month
		}
	}

	// Try parsing month names
	monthNames := map[string]int{
		"january": 1, "jan": 1,
		"february": 2, "feb": 2,
		"march": 3, "mar": 3,
		"april": 4, "apr": 4,
		"may":  5,
		"june": 6, "jun": 6,
		"july": 7, "jul": 7,
		"august": 8, "aug": 8,
		"september": 9, "sep": 9, "sept": 9,
		"october": 10, "oct": 10,
		"november": 11, "nov": 11,
		"december": 12, "dec": 12,
	}

	if month, exists := monthNames[strings.ToLower(input)]; exists {
		return month
	}

	return 0
}
