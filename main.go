package main

import (
	"accounting/config"
	"accounting/internal/domain"
	"accounting/internal/handler"
	"accounting/internal/logger"
	"accounting/internal/middleware"
	"accounting/internal/repo"
	"accounting/internal/service"
	"accounting/internal/validation"
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "accounting/docs" // Import for swagger docs

	"github.com/labstack/echo/v4"
	echomiddleware "github.com/labstack/echo/v4/middleware"
	echoSwagger "github.com/swaggo/echo-swagger"
)

func main() {
	// Load configuration
	cfg := config.LoadConfig()
	if dbURL := os.Getenv("DATABASE_URL"); dbURL != "" {
		cfg.Database.URL = dbURL
	}

	// Initialize logger
	appLogger := logger.NewLogger(logger.Config{
		Level:  logger.LevelInfo,
		Format: "json",
	})

	ctx := context.Background()
	appLogger.InfoWithFields(ctx, "Starting accounting service", map[string]interface{}{
		"version": "1.0.0",
		"port":    cfg.Server.Port,
	})

	// Initialize database connection
	pool, err := repo.NewPool(ctx, cfg.Database.URL)
	if err != nil {
		appLogger.LogError(ctx, err, "Failed to connect to database")
		log.Fatalf("Database connection failed: %v", err)
	}
	defer pool.Close()

	appLogger.InfoWithFields(ctx, "Database connection established", map[string]interface{}{})

	// Initialize store
	store := repo.NewStore(pool)

	// Run all migrations in internal/repo/schema
	if err := store.MigrateDir(ctx, "internal/repo/schema"); err != nil {
		appLogger.WarnWithFields(ctx, "Migration warning", map[string]interface{}{
			"error": err.Error(),
			"note":  "This may be expected if migrations already exist",
		})
	}

	// Initialize validator
	validator := validation.NewValidator()

	// Initialize Services
	auditSvc := service.NewAuditService(store, appLogger)
	accountSvc := service.NewAccountService(store, validator, appLogger, auditSvc)
	ledgerSvc := service.NewLedgerService(store, validator, appLogger, auditSvc)
	closingSvc := service.NewClosingService(store, ledgerSvc, appLogger, auditSvc)
	reporterSvc := service.NewReporterService(store, appLogger)

	// Seed initial accounts (Generic)
	if err := seedAccounts(ctx, accountSvc); err != nil {
		appLogger.LogError(ctx, err, "Failed to seed accounts")
	}

	// Initialize Echo with custom error handler
	e := echo.New()
	e.HideBanner = true
	e.HTTPErrorHandler = middleware.ErrorHandler(appLogger)

	// Add middleware
	e.Use(middleware.RecoveryMiddleware(appLogger))
	e.Use(middleware.RequestLoggingMiddleware(appLogger))
	e.Use(middleware.ValidationMiddleware())
	e.Use(echomiddleware.CORS())
	e.Use(echomiddleware.Secure())
	e.Use(echomiddleware.RateLimiter(echomiddleware.NewRateLimiterMemoryStore(20))) // 20 requests per second

	// Health check endpoint
	healthHandler := handler.NewHealthHandler()
	e.GET("/health", healthHandler.HealthCheck)

	// Swagger documentation
	e.GET("/swagger/*", echoSwagger.WrapHandler)

	// API Routes
	v1 := e.Group("/v1")
	handler.NewAccountingHandler(v1, accountSvc, ledgerSvc, closingSvc, reporterSvc, validator, appLogger, auditSvc)

	// Start Server with graceful shutdown
	srv := &http.Server{
		Addr:         ":" + cfg.Server.Port,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
		IdleTimeout:  cfg.Server.IdleTimeout,
	}

	// Start server in a goroutine
	go func() {
		appLogger.InfoWithFields(ctx, "Starting HTTP server", map[string]interface{}{
			"port":         cfg.Server.Port,
			"read_timeout": cfg.Server.ReadTimeout,
			"write_timeout": cfg.Server.WriteTimeout,
		})
		
		if err := e.StartServer(srv); err != nil && err != http.ErrServerClosed {
			appLogger.LogError(ctx, err, "Failed to start server")
			log.Fatalf("Server startup failed: %v", err)
		}
	}()

	// Wait for interrupt signal to gracefully shutdown the server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	appLogger.InfoWithFields(ctx, "Shutting down server...", map[string]interface{}{})

	// Graceful shutdown with timeout
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := e.Shutdown(shutdownCtx); err != nil {
		appLogger.LogError(ctx, err, "Server forced to shutdown")
		log.Fatalf("Server shutdown failed: %v", err)
	}

	appLogger.InfoWithFields(ctx, "Server shutdown completed", map[string]interface{}{})
}

func seedAccounts(ctx context.Context, svc *service.AccountService) error {
	// Check if already seeded
	accs, err := svc.ListAccounts(ctx)
	if err != nil {
		return err
	}
	if len(accs) > 0 {
		return nil // Already seeded
	}

	// Define standard chart of accounts
	accounts := []domain.CreateAccountRequest{
		// Assets
		{Code: "1000", Name: "Cash", Type: domain.Asset},
		{Code: "1100", Name: "Accounts Receivable", Type: domain.Asset},
		{Code: "1200", Name: "Inventory", Type: domain.Asset},
		{Code: "1500", Name: "Equipment", Type: domain.Asset},
		{Code: "1600", Name: "Accumulated Depreciation - Equipment", Type: domain.Asset, NormalBalance: domain.Credit},

		// Liabilities
		{Code: "2000", Name: "Accounts Payable", Type: domain.Liability},
		{Code: "2100", Name: "Accrued Expenses", Type: domain.Liability},
		{Code: "2200", Name: "Notes Payable", Type: domain.Liability},

		// Equity
		{Code: "3000", Name: "Owner's Capital", Type: domain.Equity},
		{Code: "3100", Name: "Retained Earnings", Type: domain.Equity},
		{Code: "3200", Name: "Owner's Drawings", Type: domain.Equity, NormalBalance: domain.Debit},

		// Revenue
		{Code: "4000", Name: "Sales Revenue", Type: domain.Revenue},
		{Code: "4100", Name: "Service Revenue", Type: domain.Revenue},
		{Code: "4200", Name: "Interest Income", Type: domain.Revenue},

		// Expenses
		{Code: "5000", Name: "Cost of Goods Sold", Type: domain.Expense},
		{Code: "6000", Name: "Salaries Expense", Type: domain.Expense},
		{Code: "6100", Name: "Rent Expense", Type: domain.Expense},
		{Code: "6200", Name: "Utilities Expense", Type: domain.Expense},
		{Code: "6300", Name: "Depreciation Expense", Type: domain.Expense},
		{Code: "6400", Name: "Insurance Expense", Type: domain.Expense},
		{Code: "6500", Name: "Office Supplies Expense", Type: domain.Expense},
		{Code: "6600", Name: "Professional Fees", Type: domain.Expense},
		{Code: "6700", Name: "Marketing Expense", Type: domain.Expense},
		{Code: "6800", Name: "Travel Expense", Type: domain.Expense},
		{Code: "6900", Name: "Miscellaneous Expense", Type: domain.Expense},
	}

	// Create accounts
	for _, acc := range accounts {
		_, err := svc.CreateAccount(ctx, acc)
		if err != nil {
			// Log error but continue with other accounts
			log.Printf("Failed to create account %s: %v", acc.Code, err)
		}
	}

	return nil
}
