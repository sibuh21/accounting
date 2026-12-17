package main

import (
	"accounting/config"
	"accounting/internal/domain"
	"accounting/internal/logger"
	"accounting/internal/repo"
	"accounting/internal/service"
	"accounting/internal/validation"
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"
)

type AccountingCLI struct {
	accountSvc  *service.AccountService
	ledgerSvc   *service.LedgerService
	closingSvc  *service.ClosingService
	reporterSvc *service.ReporterService
	validator   *validation.Validator
	logger      *logger.Logger
	ctx         context.Context
	scanner     *bufio.Scanner
}

func main() {
	// Initialize logger
	appLogger := logger.NewLogger(logger.Config{
		Level:  logger.LevelInfo,
		Format: "text", // Use text format for CLI
	})

	cfg := config.LoadConfig()
	if dbURL := os.Getenv("DATABASE_URL"); dbURL != "" {
		cfg.Database.URL = dbURL
	}

	ctx := context.Background()
	appLogger.InfoWithFields(ctx, "Starting Accounting CLI", map[string]interface{}{
		"version": "1.0.0",
	})

	pool, err := repo.NewPool(ctx, cfg.Database.URL)
	if err != nil {
		appLogger.LogError(ctx, err, "Failed to connect to database")
		log.Fatalf("Unable to connect to database: %v", err)
	}
	defer pool.Close()

	store := repo.NewStore(pool)

	// Run all migrations
	if err := store.MigrateDir(ctx, "internal/repo/schema"); err != nil {
		appLogger.WarnWithFields(ctx, "Migration warning", map[string]interface{}{
			"error": err.Error(),
		})
	}

	// Initialize validator
	validator := validation.NewValidator()

	// Initialize Services with improved error handling
	auditSvc := service.NewAuditService(store, appLogger)
	accountSvc := service.NewAccountService(store, validator, appLogger, auditSvc)
	ledgerSvc := service.NewLedgerService(store, validator, appLogger, auditSvc)
	closingSvc := service.NewClosingService(store, ledgerSvc, appLogger, auditSvc)
	reporterSvc := service.NewReporterService(store, appLogger)

	cli := &AccountingCLI{
		accountSvc:  accountSvc,
		ledgerSvc:   ledgerSvc,
		closingSvc:  closingSvc,
		reporterSvc: reporterSvc,
		validator:   validator,
		logger:      appLogger,
		ctx:         ctx,
		scanner:     bufio.NewScanner(os.Stdin),
	}

	// Always try to seed in CLI to ensure accounts exist
	if err := cli.seedAccounts(); err != nil {
		appLogger.LogError(ctx, err, "Failed to seed accounts")
		fmt.Printf("Warning: Failed to seed accounts: %v\n", err)
	}

	appLogger.InfoWithFields(ctx, "CLI initialized successfully", map[string]interface{}{})
	cli.run()
}

func (cli *AccountingCLI) seedAccounts() error {
	// Check if already seeded
	accs, err := cli.accountSvc.ListAccounts(cli.ctx)
	if err != nil {
		return fmt.Errorf("failed to check existing accounts: %w", err)
	}
	if len(accs) > 0 {
		return nil
	}

	accounts := []domain.CreateAccountRequest{
		{Code: "1000", Name: "Cash", Type: domain.Asset, Description: "Main cash account"},
		{Code: "1100", Name: "Accounts Receivable", Type: domain.Asset, Description: "Customer receivables"},
		{Code: "1200", Name: "Inventory", Type: domain.Asset, Description: "Inventory on hand"},
		{Code: "1500", Name: "Equipment", Type: domain.Asset, Description: "Business equipment"},
		{Code: "1600", Name: "Accumulated Depreciation - Equipment", Type: domain.Asset, NormalBalance: domain.Credit, Description: "Contra-asset depreciation"},
		{Code: "2000", Name: "Accounts Payable", Type: domain.Liability, Description: "Vendor payables"},
		{Code: "2100", Name: "Accrued Expenses", Type: domain.Liability, Description: "Accrued liabilities"},
		{Code: "3000", Name: "Owner's Capital", Type: domain.Equity, Description: "Owner's investment"},
		{Code: "3100", Name: "Retained Earnings", Type: domain.Equity, Description: "Accumulated earnings"},
		{Code: "3200", Name: "Owner's Draw", Type: domain.Equity, NormalBalance: domain.Debit, Description: "Owner withdrawals (contra-equity)"},
		{Code: "4000", Name: "Sales Revenue", Type: domain.Revenue, Description: "Product/service sales"},
		{Code: "4100", Name: "Service Revenue", Type: domain.Revenue, Description: "Service income"},
		{Code: "5000", Name: "Cost of Goods Sold", Type: domain.Expense, Description: "Direct costs"},
		{Code: "6000", Name: "Salaries Expense", Type: domain.Expense, Description: "Employee salaries"},
		{Code: "6100", Name: "Rent Expense", Type: domain.Expense, Description: "Office/store rent"},
		{Code: "6200", Name: "Utilities Expense", Type: domain.Expense, Description: "Utilities costs"},
		{Code: "6300", Name: "Office Supplies", Type: domain.Expense, Description: "Office supplies"},
		{Code: "6400", Name: "Marketing Expense", Type: domain.Expense, Description: "Marketing and advertising"},
		{Code: "6500", Name: "Professional Fees", Type: domain.Expense, Description: "Legal and professional fees"},
	}

	cli.logger.InfoWithFields(cli.ctx, "Seeding chart of accounts", map[string]interface{}{
		"accounts_count": len(accounts),
	})

	for _, acc := range accounts {
		_, err := cli.accountSvc.CreateAccount(cli.ctx, acc)
		if err != nil {
			return fmt.Errorf("failed to create account %s: %w", acc.Code, err)
		}
	}

	cli.logger.InfoWithFields(cli.ctx, "Chart of accounts seeded successfully", map[string]interface{}{
		"accounts_created": len(accounts),
	})

	return nil
}

func (cli *AccountingCLI) run() {
	fmt.Println(cli.getWelcomeBanner())

	for {
		cli.printMenu()
		fmt.Print("\n🔸 Enter choice: ")

		choice := cli.getStringInput()

		switch choice {
		case "1":
			cli.recordSales()
		case "2":
			cli.recordExpense()
		case "3":
			cli.recordPurchaseInventory()
		case "4":
			cli.recordOwnerDraw()
		case "5":
			cli.recordCustomEntry()
		case "6":
			cli.viewAccounts()
		case "7":
			cli.viewTrialBalance()
		case "8":
			cli.viewIncomeStatement()
		case "9":
			cli.viewBalanceSheet()
		case "10":
			cli.viewAllEntries()
		case "11":
			cli.reverseEntry()
		case "12":
			cli.closeMonth()
		case "13":
			cli.viewAccountLedger()
		case "14":
			cli.showSystemStatus()
		case "0":
			cli.logger.InfoWithFields(cli.ctx, "CLI session ended", map[string]interface{}{})
			fmt.Println("\n👋 Thank you for using the Accounting System CLI!")
			fmt.Println("📊 Your financial data has been saved securely.")
			return
		default:
			fmt.Println("❌ Invalid choice. Please try again.")
		}

		// Pause before showing menu again
		fmt.Print("\n📋 Press Enter to continue...")
		cli.scanner.Scan()
	}
}

func (cli *AccountingCLI) getWelcomeBanner() string {
	return `
╔══════════════════════════════════════════════════════════════╗
║                    ACCOUNTING SYSTEM CLI                     ║
║                         Version 1.0.0                       ║
╠══════════════════════════════════════════════════════════════╣
║  📊 Professional Double-Entry Bookkeeping System            ║
║  🔒 Secure • 📈 Accurate • 🚀 Fast                         ║
╚══════════════════════════════════════════════════════════════╝
`
}

func (cli *AccountingCLI) printMenu() {
	fmt.Println("\n" + strings.Repeat("═", 60))
	fmt.Println("                    📋 MAIN MENU")
	fmt.Println(strings.Repeat("═", 60))
	fmt.Println("📝 TRANSACTIONS:")
	fmt.Println("  1. 💰 Record Daily Sales")
	fmt.Println("  2. 💸 Record Expense")
	fmt.Println("  3. 📦 Record Inventory Purchase")
	fmt.Println("  4. 🏦 Record Owner's Draw")
	fmt.Println("  5. ✏️  Create Custom Journal Entry")
	fmt.Println()
	fmt.Println("📊 ACCOUNTS & REPORTS:")
	fmt.Println("  6. 📋 View Chart of Accounts")
	fmt.Println("  7. ⚖️  View Trial Balance")
	fmt.Println("  8. 📈 View Income Statement (P&L)")
	fmt.Println("  9. 📊 View Balance Sheet")
	fmt.Println(" 10. 📄 View All Journal Entries")
	fmt.Println()
	fmt.Println("🔧 ADVANCED:")
	fmt.Println(" 11. ↩️  Reverse Journal Entry")
	fmt.Println(" 12. 🔒 Close Month (Closing Entries)")
	fmt.Println(" 13. 📖 View Account Ledger")
	fmt.Println(" 14. 🔍 System Status")
	fmt.Println()
	fmt.Println("  0. 🚪 Exit")
	fmt.Println(strings.Repeat("═", 60))
}

func (cli *AccountingCLI) recordSales() {
	fmt.Println("\n💰 RECORD DAILY SALES")
	fmt.Println(strings.Repeat("-", 30))

	amount := cli.getValidatedAmount("Enter sales amount")
	if amount <= 0 {
		return
	}

	fmt.Print("💳 Enter payment method (cash/credit/check): ")
	paymentMethod := strings.ToLower(cli.getStringInput())

	fmt.Print("📝 Enter description (optional): ")
	description := cli.getStringInput()
	if description == "" {
		description = fmt.Sprintf("Sales - %s", paymentMethod)
	}

	// Create journal entry
	entry := domain.NewJournalEntry(time.Now(), description)
	entry.Reference = fmt.Sprintf("SALE-%d", time.Now().Unix())

	// Determine debit account based on payment method
	var debitAccount string
	switch paymentMethod {
	case "cash":
		debitAccount = "1000" // Cash account code
	case "credit", "receivable":
		debitAccount = "1100" // Accounts Receivable code
	case "check":
		debitAccount = "1000" // Cash account code
	default:
		debitAccount = "1000" // Default to Cash
	}

	entry.Lines = append(entry.Lines, domain.EntryLine{
		AccountName: debitAccount,
		Debit:       amount,
		Description: fmt.Sprintf("Sales payment via %s", paymentMethod),
	})

	entry.Lines = append(entry.Lines, domain.EntryLine{
		AccountName: "4000", // Use account code instead of name
		Credit:      amount,
		Description: "Sales revenue",
	})

	if err := cli.postJournalEntry(entry); err != nil {
		cli.handleError("Failed to record sales", err)
		return
	}

	fmt.Printf("\n✅ Successfully recorded sales: $%.2f\n", amount)
	fmt.Printf("📄 Entry ID: %s\n", entry.ID)

	cli.logger.LogBusinessEvent(cli.ctx, "sales_recorded_cli", map[string]interface{}{
		"amount":         amount,
		"payment_method": paymentMethod,
		"entry_id":       entry.ID,
	})
}

func (cli *AccountingCLI) recordExpense() {
	fmt.Println("\n💸 RECORD EXPENSE")
	fmt.Println(strings.Repeat("-", 25))

	// Show available expense accounts
	cli.showAccountsByType("Expense")

	fmt.Print("🏷️  Enter expense account (name or code): ")
	expenseAccount := cli.getStringInput()
	if expenseAccount == "" {
		fmt.Println("❌ Expense account is required")
		return
	}

	amount := cli.getValidatedAmount("Enter expense amount")
	if amount <= 0 {
		return
	}

	fmt.Print("📝 Enter description: ")
	description := cli.getStringInput()
	if description == "" {
		description = fmt.Sprintf("Expense - %s", expenseAccount)
	}

	fmt.Print("💳 Payment method (cash/check/credit): ")
	paymentMethod := strings.ToLower(cli.getStringInput())

	// Create journal entry
	entry := domain.NewJournalEntry(time.Now(), description)
	entry.Reference = fmt.Sprintf("EXP-%d", time.Now().Unix())

	entry.Lines = append(entry.Lines, domain.EntryLine{
		AccountName: expenseAccount,
		Debit:       amount,
		Description: description,
	})

	// Determine credit account
	var creditAccount string
	switch paymentMethod {
	case "cash", "check":
		creditAccount = "1000" // Cash account code
	case "credit", "payable":
		creditAccount = "2000" // Accounts Payable code
	default:
		creditAccount = "1000" // Default to Cash
	}

	entry.Lines = append(entry.Lines, domain.EntryLine{
		AccountName: creditAccount,
		Credit:      amount,
		Description: fmt.Sprintf("Payment via %s", paymentMethod),
	})

	if err := cli.postJournalEntry(entry); err != nil {
		cli.handleError("Failed to record expense", err)
		return
	}

	fmt.Printf("\n✅ Successfully recorded expense: $%.2f\n", amount)
	fmt.Printf("📄 Entry ID: %s\n", entry.ID)

	cli.logger.LogBusinessEvent(cli.ctx, "expense_recorded_cli", map[string]interface{}{
		"amount":          amount,
		"expense_account": expenseAccount,
		"payment_method":  paymentMethod,
		"entry_id":        entry.ID,
	})
}

func (cli *AccountingCLI) recordPurchaseInventory() {
	fmt.Println("\n📦 RECORD INVENTORY PURCHASE")
	fmt.Println(strings.Repeat("-", 35))

	fmt.Print("📝 Enter inventory description: ")
	desc := cli.getStringInput()
	if desc == "" {
		fmt.Println("❌ Description is required")
		return
	}

	amount := cli.getValidatedAmount("Enter total cost")
	if amount <= 0 {
		return
	}

	fmt.Print("💳 Payment method (cash/credit/check): ")
	paymentMethod := strings.ToLower(cli.getStringInput())

	// Create journal entry
	entry := domain.NewJournalEntry(time.Now(), fmt.Sprintf("Inventory purchase: %s", desc))
	entry.Reference = fmt.Sprintf("INV-%d", time.Now().Unix())

	entry.Lines = append(entry.Lines, domain.EntryLine{
		AccountName: "1200", // Inventory account code
		Debit:       amount,
		Description: fmt.Sprintf("Purchased: %s", desc),
	})

	// Determine credit account
	var creditAccount string
	switch paymentMethod {
	case "cash", "check":
		creditAccount = "1000" // Cash account code
	case "credit", "payable":
		creditAccount = "2000" // Accounts Payable code
	default:
		creditAccount = "1000" // Default to Cash
	}

	entry.Lines = append(entry.Lines, domain.EntryLine{
		AccountName: creditAccount,
		Credit:      amount,
		Description: fmt.Sprintf("Payment via %s", paymentMethod),
	})

	if err := cli.postJournalEntry(entry); err != nil {
		cli.handleError("Failed to record inventory purchase", err)
		return
	}

	fmt.Printf("\n✅ Successfully recorded inventory purchase: $%.2f\n", amount)
	fmt.Printf("📄 Entry ID: %s\n", entry.ID)

	cli.logger.LogBusinessEvent(cli.ctx, "inventory_purchased_cli", map[string]interface{}{
		"amount":         amount,
		"description":    desc,
		"payment_method": paymentMethod,
		"entry_id":       entry.ID,
	})
}

func (cli *AccountingCLI) recordOwnerDraw() {
	fmt.Println("\n🏦 RECORD OWNER'S DRAW")
	fmt.Println(strings.Repeat("-", 30))

	amount := cli.getValidatedAmount("Enter draw amount")
	if amount <= 0 {
		return
	}

	fmt.Print("📝 Enter purpose/description: ")
	purpose := cli.getStringInput()
	if purpose == "" {
		purpose = "Owner's draw"
	}

	// Create journal entry
	entry := domain.NewJournalEntry(time.Now(), fmt.Sprintf("Owner's draw - %s", purpose))
	entry.Reference = fmt.Sprintf("DRAW-%d", time.Now().Unix())

	entry.Lines = append(entry.Lines, domain.EntryLine{
		AccountName: "3200", // Owner's Draw account code
		Debit:       amount,
		Description: purpose,
	})

	entry.Lines = append(entry.Lines, domain.EntryLine{
		AccountName: "1000", // Cash account code
		Credit:      amount,
		Description: "Cash withdrawal",
	})

	if err := cli.postJournalEntry(entry); err != nil {
		cli.handleError("Failed to record owner's draw", err)
		return
	}

	fmt.Printf("\n✅ Successfully recorded owner's draw: $%.2f\n", amount)
	fmt.Printf("📄 Entry ID: %s\n", entry.ID)

	cli.logger.LogBusinessEvent(cli.ctx, "owner_draw_recorded_cli", map[string]interface{}{
		"amount":   amount,
		"purpose":  purpose,
		"entry_id": entry.ID,
	})
}

func (cli *AccountingCLI) recordCustomEntry() {
	fmt.Println("\n✏️ CREATE CUSTOM JOURNAL ENTRY")
	fmt.Println(strings.Repeat("-", 40))

	fmt.Print("📝 Enter description: ")
	description := cli.getStringInput()
	if description == "" {
		fmt.Println("❌ Description is required")
		return
	}

	fmt.Print("🔖 Enter reference (optional): ")
	reference := cli.getStringInput()

	entry := domain.NewJournalEntry(time.Now(), description)
	if reference != "" {
		entry.Reference = reference
	} else {
		entry.Reference = fmt.Sprintf("CUSTOM-%d", time.Now().Unix())
	}

	fmt.Println("\n📋 Enter journal entry lines (minimum 2 required):")
	fmt.Println("💡 Tip: Debits must equal credits for a balanced entry")

	lineCount := 1
	var totalDebits, totalCredits float64

	for {
		fmt.Printf("\n--- Line %d ---\n", lineCount)

		fmt.Print("🏷️  Account (name or code): ")
		accountName := cli.getStringInput()
		if accountName == "" {
			if lineCount < 3 {
				fmt.Println("❌ At least 2 lines are required")
				continue
			}
			break
		}

		fmt.Print("💰 Debit amount (0 if credit): $")
		debit := cli.getFloatInput()

		fmt.Print("💰 Credit amount (0 if debit): $")
		credit := cli.getFloatInput()

		if debit < 0 || credit < 0 {
			fmt.Println("❌ Amounts cannot be negative")
			continue
		}

		if debit > 0 && credit > 0 {
			fmt.Println("❌ Cannot have both debit and credit amounts")
			continue
		}

		if debit == 0 && credit == 0 {
			fmt.Println("❌ Must have either debit or credit amount")
			continue
		}

		fmt.Print("📝 Line description (optional): ")
		lineDesc := cli.getStringInput()

		entry.Lines = append(entry.Lines, domain.EntryLine{
			AccountName: accountName,
			Debit:       debit,
			Credit:      credit,
			Description: lineDesc,
		})

		totalDebits += debit
		totalCredits += credit
		lineCount++

		fmt.Printf("📊 Running totals - Debits: $%.2f, Credits: $%.2f\n", totalDebits, totalCredits)

		if lineCount > 2 && totalDebits == totalCredits {
			fmt.Print("✅ Entry is balanced. Add another line? (y/N): ")
			if strings.ToLower(cli.getStringInput()) != "y" {
				break
			}
		}
	}

	if len(entry.Lines) < 2 {
		fmt.Println("❌ At least 2 lines are required for a journal entry")
		return
	}

	if err := cli.postJournalEntry(entry); err != nil {
		cli.handleError("Failed to create custom journal entry", err)
		return
	}

	fmt.Printf("\n✅ Successfully created custom journal entry\n")
	fmt.Printf("📄 Entry ID: %s\n", entry.ID)
	fmt.Printf("📊 Total Debits: $%.2f, Total Credits: $%.2f\n", totalDebits, totalCredits)

	cli.logger.LogBusinessEvent(cli.ctx, "custom_entry_created_cli", map[string]interface{}{
		"entry_id":      entry.ID,
		"lines_count":   len(entry.Lines),
		"total_debits":  totalDebits,
		"total_credits": totalCredits,
	})
}

// Helper methods continue in next part...
