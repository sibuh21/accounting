package handler

import (
	"accounting/internal/logger"
	"accounting/internal/middleware"
	"accounting/internal/service"
	"accounting/internal/validation"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func newTestEcho() *echo.Echo {
	log := logger.NewLogger(logger.Config{Level: logger.LevelError, Format: "json"})
	val := validation.NewValidator()
	e := echo.New()
	e.HTTPErrorHandler = middleware.ErrorHandler(log)

	accSvc := service.NewAccountService(nil, val, log)
	ledSvc := service.NewLedgerService(nil, val, log)
	clsSvc := service.NewClosingService(nil, ledSvc, log)
	repSvc := service.NewReporterService(nil, log)
	audSvc := service.NewAuditService(nil, log)

	v1 := e.Group("/v1")
	NewAccountingHandler(v1, accSvc, ledSvc, clsSvc, repSvc, val, log, audSvc)
	return e
}

func TestHandlerValidationResponses(t *testing.T) {
	e := newTestEcho()

	cases := []struct {
		name       string
		method     string
		target     string
		body       string
		wantStatus int
	}{
		{
			name:       "create account missing required fields",
			method:     http.MethodPost,
			target:     "/v1/accounts",
			body:       `{"code":"","name":"","type":"Invalid"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "post entry rejects single line",
			method:     http.MethodPost,
			target:     "/v1/entries",
			body:       `{"description":"Bad","lines":[{"account_code":"1000","debit":100}]}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "post entry rejects unbalanced entry",
			method:     http.MethodPost,
			target:     "/v1/entries",
			body:       `{"description":"Unbalanced","lines":[{"account_code":"1000","debit":100},{"account_code":"4000","credit":90}]}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "income statement rejects invalid month",
			method:     http.MethodGet,
			target:     "/v1/reports/income-statement?month=13",
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "balance sheet rejects invalid date",
			method:     http.MethodGet,
			target:     "/v1/reports/balance-sheet?as_of_date=not-a-date",
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "trial balance rejects invalid date",
			method:     http.MethodGet,
			target:     "/v1/reports/trial-balance?as_of_date=2026-99-99",
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "reverse entry requires reason",
			method:     http.MethodPost,
			target:     "/v1/entries/550e8400-e29b-41d4-a716-446655440000/reverse",
			body:       `{"reason":""}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "health endpoint succeeds",
			method:     http.MethodGet,
			target:     "/health",
			wantStatus: http.StatusOK,
		},
	}

	e.GET("/health", NewHealthHandler().HealthCheck)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}
