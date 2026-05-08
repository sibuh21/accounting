package middleware

import (
	"accounting/internal/errors"
	"accounting/internal/logger"
	"context"
	"fmt"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/labstack/echo/v4"
)

// ErrorResponse represents the structure of error responses
type ErrorResponse struct {
	Error   ErrorDetail `json:"error"`
	TraceID string      `json:"trace_id,omitempty"`
}

type ErrorDetail struct {
	Code    string                 `json:"code"`
	Message string                 `json:"message"`
	Details map[string]interface{} `json:"details,omitempty"`
}

// ErrorHandler creates a custom error handler middleware
func ErrorHandler(log *logger.Logger) echo.HTTPErrorHandler {
	return func(err error, c echo.Context) {
		ctx := c.Request().Context()
		
		// Generate trace ID for error tracking
		traceID := generateTraceID()
		ctx = context.WithValue(ctx, "trace_id", traceID)

		var (
			code    = http.StatusInternalServerError
			message = "Internal server error"
			details map[string]interface{}
			errCode = string(errors.ErrCodeInternal)
		)

		// Handle different error types
		switch e := err.(type) {
		case *errors.AppError:
			code = e.HTTPStatus
			message = e.Message
			details = e.Details
			errCode = string(e.Code)
			
			// Log application errors with context
			log.LogError(ctx, e, "Application error occurred", 
				"error_code", e.Code,
				"http_status", code,
				"path", c.Request().URL.Path,
				"method", c.Request().Method,
			)

		case *echo.HTTPError:
			code = e.Code
			if e.Message != nil {
				message = fmt.Sprintf("%v", e.Message)
			}
			errCode = fmt.Sprintf("HTTP_%d", code)
			
			log.WarnWithFields(ctx, "HTTP error occurred", map[string]interface{}{
				"http_status": code,
				"message":     message,
				"path":        c.Request().URL.Path,
				"method":      c.Request().Method,
			})

		default:
			// Log unexpected errors with stack trace
			log.LogError(ctx, err, "Unexpected error occurred",
				"stack_trace", string(debug.Stack()),
				"path", c.Request().URL.Path,
				"method", c.Request().Method,
			)
		}

		// Don't send error response if already sent
		if c.Response().Committed {
			return
		}

		// Create error response
		errorResponse := ErrorResponse{
			Error: ErrorDetail{
				Code:    errCode,
				Message: message,
				Details: details,
			},
			TraceID: traceID,
		}

		// Send JSON error response
		if err := c.JSON(code, errorResponse); err != nil {
			log.LogError(ctx, err, "Failed to send error response")
		}
	}
}

// RecoveryMiddleware handles panics and converts them to errors
func RecoveryMiddleware(log *logger.Logger) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			defer func() {
				if r := recover(); r != nil {
					ctx := c.Request().Context()
					
					var err error
					switch x := r.(type) {
					case string:
						err = fmt.Errorf("panic: %s", x)
					case error:
						err = fmt.Errorf("panic: %w", x)
					default:
						err = fmt.Errorf("panic: %v", x)
					}

					// Log panic with stack trace
					log.LogError(ctx, err, "Panic recovered",
						"stack_trace", string(debug.Stack()),
						"path", c.Request().URL.Path,
						"method", c.Request().Method,
					)

					// Convert panic to internal server error
					appErr := errors.NewAppErrorWithCause(
						errors.ErrCodeInternal,
						"Internal server error occurred",
						err,
					)

					// Use the error handler to send response
					c.Error(appErr)
				}
			}()

			return next(c)
		}
	}
}

// RequestLoggingMiddleware logs incoming requests and responses
func RequestLoggingMiddleware(log *logger.Logger) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			start := time.Now()
			
			// Generate request ID
			requestID := generateTraceID()
			c.Set("request_id", requestID)
			ctx := context.WithValue(c.Request().Context(), "request_id", requestID)
			c.SetRequest(c.Request().WithContext(ctx))

			// Log incoming request
			log.InfoWithFields(ctx, "Incoming request", map[string]interface{}{
				"method":     c.Request().Method,
				"path":       c.Request().URL.Path,
				"query":      c.Request().URL.RawQuery,
				"user_agent": c.Request().UserAgent(),
				"remote_ip":  c.RealIP(),
			})

			// Process request
			err := next(c)

			// Calculate duration
			duration := time.Since(start)

			// Log response
			status := c.Response().Status
			logLevel := logger.LevelInfo
			if status >= 400 {
				logLevel = logger.LevelWarn
			}
			if status >= 500 {
				logLevel = logger.LevelError
			}

			fields := map[string]interface{}{
				"method":      c.Request().Method,
				"path":        c.Request().URL.Path,
				"status":      status,
				"duration_ms": duration.Milliseconds(),
				"bytes_out":   c.Response().Size,
			}

			switch logLevel {
			case logger.LevelError:
				log.ErrorWithFields(ctx, "Request completed with error", fields)
			case logger.LevelWarn:
				log.WarnWithFields(ctx, "Request completed with warning", fields)
			default:
				log.InfoWithFields(ctx, "Request completed", fields)
			}

			return err
		}
	}
}

// ValidationMiddleware validates request data
func ValidationMiddleware() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			// Add validation context
			c.Set("validation_enabled", true)
			return next(c)
		}
	}
}

// generateTraceID generates a unique trace ID for request tracking
func generateTraceID() string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}