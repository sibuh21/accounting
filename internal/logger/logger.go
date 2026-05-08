package logger

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"time"
)

// Logger wraps slog.Logger with additional functionality
type Logger struct {
	*slog.Logger
}

// LogLevel represents log levels
type LogLevel string

const (
	LevelDebug LogLevel = "debug"
	LevelInfo  LogLevel = "info"
	LevelWarn  LogLevel = "warn"
	LevelError LogLevel = "error"
)

// Config holds logger configuration
type Config struct {
	Level  LogLevel `json:"level"`
	Format string   `json:"format"` // "json" or "text"
}

// NewLogger creates a new logger instance
func NewLogger(config Config) *Logger {
	var level slog.Level
	switch config.Level {
	case LevelDebug:
		level = slog.LevelDebug
	case LevelInfo:
		level = slog.LevelInfo
	case LevelWarn:
		level = slog.LevelWarn
	case LevelError:
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{
		Level: level,
		AddSource: true,
	}

	var handler slog.Handler
	if config.Format == "json" {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}

	return &Logger{
		Logger: slog.New(handler),
	}
}

// WithContext adds context information to the logger
func (l *Logger) WithContext(ctx context.Context) *Logger {
	// Extract request ID or other context values if available
	if requestID := ctx.Value("request_id"); requestID != nil {
		return &Logger{
			Logger: l.Logger.With("request_id", requestID),
		}
	}
	return l
}

// WithFields adds structured fields to the logger
func (l *Logger) WithFields(fields map[string]interface{}) *Logger {
	args := make([]interface{}, 0, len(fields)*2)
	for k, v := range fields {
		args = append(args, k, v)
	}
	return &Logger{
		Logger: l.Logger.With(args...),
	}
}

// WithError adds error information to the logger
func (l *Logger) WithError(err error) *Logger {
	return &Logger{
		Logger: l.Logger.With("error", err.Error()),
	}
}

// LogError logs an error with stack trace and additional context
func (l *Logger) LogError(ctx context.Context, err error, message string, fields ...interface{}) {
	// Get caller information
	_, file, line, ok := runtime.Caller(1)
	if ok {
		fields = append(fields, "caller", fmt.Sprintf("%s:%d", file, line))
	}

	fields = append(fields, "error", err.Error())
	fields = append(fields, "timestamp", time.Now().UTC())

	l.WithContext(ctx).Error(message, fields...)
}

// LogBusinessEvent logs important business events
func (l *Logger) LogBusinessEvent(ctx context.Context, event string, data map[string]interface{}) {
	fields := []interface{}{
		"event_type", "business_event",
		"event", event,
		"timestamp", time.Now().UTC(),
	}

	for k, v := range data {
		fields = append(fields, k, v)
	}

	l.WithContext(ctx).Info("Business event", fields...)
}

// LogAudit logs audit events for compliance
func (l *Logger) LogAudit(ctx context.Context, action string, resource string, data map[string]interface{}) {
	fields := []interface{}{
		"event_type", "audit",
		"action", action,
		"resource", resource,
		"timestamp", time.Now().UTC(),
	}

	for k, v := range data {
		fields = append(fields, k, v)
	}

	l.WithContext(ctx).Info("Audit event", fields...)
}

// LogPerformance logs performance metrics
func (l *Logger) LogPerformance(ctx context.Context, operation string, duration time.Duration, data map[string]interface{}) {
	fields := []interface{}{
		"event_type", "performance",
		"operation", operation,
		"duration_ms", duration.Milliseconds(),
		"timestamp", time.Now().UTC(),
	}

	for k, v := range data {
		fields = append(fields, k, v)
	}

	l.WithContext(ctx).Info("Performance metric", fields...)
}

// Structured logging helpers
func (l *Logger) InfoWithFields(ctx context.Context, message string, fields map[string]interface{}) {
	l.WithContext(ctx).WithFields(fields).Info(message)
}

func (l *Logger) WarnWithFields(ctx context.Context, message string, fields map[string]interface{}) {
	l.WithContext(ctx).WithFields(fields).Warn(message)
}

func (l *Logger) ErrorWithFields(ctx context.Context, message string, fields map[string]interface{}) {
	l.WithContext(ctx).WithFields(fields).Error(message)
}

// JSON marshaling helper for complex objects
func (l *Logger) LogJSON(ctx context.Context, level LogLevel, message string, obj interface{}) {
	jsonData, err := json.Marshal(obj)
	if err != nil {
		l.WithContext(ctx).Error("Failed to marshal object to JSON", "error", err.Error())
		return
	}

	switch level {
	case LevelDebug:
		l.WithContext(ctx).Debug(message, "data", string(jsonData))
	case LevelInfo:
		l.WithContext(ctx).Info(message, "data", string(jsonData))
	case LevelWarn:
		l.WithContext(ctx).Warn(message, "data", string(jsonData))
	case LevelError:
		l.WithContext(ctx).Error(message, "data", string(jsonData))
	}
}

// Default logger instance
var defaultLogger *Logger

func init() {
	defaultLogger = NewLogger(Config{
		Level:  LevelInfo,
		Format: "json",
	})
}

// Package-level functions using default logger
func Info(ctx context.Context, message string, fields ...interface{}) {
	defaultLogger.WithContext(ctx).Info(message, fields...)
}

func Warn(ctx context.Context, message string, fields ...interface{}) {
	defaultLogger.WithContext(ctx).Warn(message, fields...)
}

func Error(ctx context.Context, message string, fields ...interface{}) {
	defaultLogger.WithContext(ctx).Error(message, fields...)
}

func Debug(ctx context.Context, message string, fields ...interface{}) {
	defaultLogger.WithContext(ctx).Debug(message, fields...)
}

func LogError(ctx context.Context, err error, message string, fields ...interface{}) {
	defaultLogger.LogError(ctx, err, message, fields...)
}

func LogBusinessEvent(ctx context.Context, event string, data map[string]interface{}) {
	defaultLogger.LogBusinessEvent(ctx, event, data)
}

func LogAudit(ctx context.Context, action string, resource string, data map[string]interface{}) {
	defaultLogger.LogAudit(ctx, action, resource, data)
}