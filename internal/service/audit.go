package service

import (
	"accounting/internal/domain"
	"accounting/internal/errors"
	"accounting/internal/logger"
	"accounting/internal/repo"
	"accounting/internal/repo/db"
	"context"
	"encoding/json"
	"time"
)

// AuditService handles audit trail persistence and querying.
type AuditService struct {
	store  repo.DataStore
	logger *logger.Logger
}

func NewAuditService(store repo.DataStore, logger *logger.Logger) *AuditService {
	return &AuditService{
		store:  store,
		logger: logger,
	}
}

// LogAuditEvent creates an audit log entry in the database and structured log.
func (as *AuditService) LogAuditEvent(ctx context.Context, auditLog *domain.AuditLog) error {
	return as.LogAuditEventWithQuerier(ctx, as.store.Queries(), auditLog)
}

// LogAuditEventWithQuerier persists an audit log entry using the provided db.Querier (e.g. inside a tx).
func (as *AuditService) LogAuditEventWithQuerier(ctx context.Context, q db.Querier, auditLog *domain.AuditLog) error {
	if auditLog == nil {
		return nil
	}

	oldJSON, err := json.Marshal(auditLog.OldValues)
	if err != nil {
		oldJSON = []byte("null")
	}
	newJSON, err := json.Marshal(auditLog.NewValues)
	if err != nil {
		newJSON = []byte("null")
	}
	changesJSON, err := json.Marshal(auditLog.Changes)
	if err != nil {
		changesJSON = []byte("[]")
	}

	ts := auditLog.Timestamp
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	created, err := q.CreateAuditLog(ctx, db.CreateAuditLogParams{
		EntityType: auditLog.EntityType,
		EntityID:   auditLog.EntityID,
		Action:     string(auditLog.Action),
		UserID:     toPgText(auditLog.UserID),
		UserName:   toPgText(auditLog.UserName),
		OldValues:  oldJSON,
		NewValues:  newJSON,
		Changes:    changesJSON,
		IpAddress:  toPgText(auditLog.IPAddress),
		UserAgent:  toPgText(auditLog.UserAgent),
		Timestamp:  toPgTimestamptz(ts),
	})
	if err != nil {
		as.logger.LogError(ctx, err, "Failed to persist audit log",
			"entity_type", auditLog.EntityType,
			"entity_id", auditLog.EntityID,
			"action", auditLog.Action,
		)
		return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to persist audit log", err)
	}

	auditLog.ID = created.ID.String()

	as.logger.LogAudit(ctx, string(auditLog.Action), auditLog.EntityType, map[string]interface{}{
		"audit_id":   auditLog.ID,
		"entity_id":  auditLog.EntityID,
		"user_id":    auditLog.UserID,
		"user_name":  auditLog.UserName,
		"changes":    auditLog.Changes,
		"ip_address": auditLog.IPAddress,
	})

	return nil
}

// GetAuditTrail retrieves audit trail for an entity.
func (as *AuditService) GetAuditTrail(ctx context.Context, entityType, entityID string) ([]*domain.AuditLog, error) {
	if entityType == "" || entityID == "" {
		return nil, errors.NewValidationError("entity", "entity_type and entity_id are required")
	}

	rows, err := as.store.Queries().GetAuditTrailByEntity(ctx, db.GetAuditTrailByEntityParams{
		EntityType: entityType,
		EntityID:   entityID,
	})
	if err != nil {
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to retrieve audit trail", err)
	}

	return mapAuditLogs(rows), nil
}

// GetAuditHistory retrieves audit history within a date range and optional filters.
func (as *AuditService) GetAuditHistory(ctx context.Context, startDate, endDate time.Time, filters map[string]interface{}) ([]*domain.AuditLog, error) {
	if startDate.IsZero() {
		startDate = time.Now().AddDate(0, -1, 0)
	}
	if endDate.IsZero() {
		endDate = time.Now()
	}
	if startDate.After(endDate) {
		return nil, errors.NewValidationError("date_range", "start date must be before end date")
	}

	var entityType, action, userID string
	limit := int32(100)

	if filters != nil {
		if v, ok := filters["entity_type"].(string); ok {
			entityType = v
		}
		if v, ok := filters["action"].(string); ok {
			action = v
		}
		if v, ok := filters["user_id"].(string); ok {
			userID = v
		}
		if v, ok := filters["limit"].(int); ok && v > 0 && v <= 1000 {
			limit = int32(v)
		}
	}

	rows, err := as.store.Queries().ListAuditLogs(ctx, db.ListAuditLogsParams{
		Timestamp:   toPgTimestamptz(startDate),
		Timestamp_2: toPgTimestamptz(endDate),
		Column3:     entityType,
		Column4:     action,
		Column5:     userID,
		Limit:       limit,
	})
	if err != nil {
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to retrieve audit history", err)
	}

	return mapAuditLogs(rows), nil
}

// AuditEntityChange creates an audit log for entity changes.
func (as *AuditService) AuditEntityChange(ctx context.Context, entity domain.AuditableEntity, action domain.AuditAction, userID string, oldValues map[string]interface{}) error {
	auditLog := domain.NewAuditLog(
		entity.GetEntityType(),
		entity.GetEntityID(),
		action,
		userID,
	)

	newValues := entity.GetAuditableFields()
	auditLog.WithChanges(oldValues, newValues)

	return as.LogAuditEvent(ctx, auditLog)
}

func mapAuditLogs(rows []db.AuditLog) []*domain.AuditLog {
	result := make([]*domain.AuditLog, 0, len(rows))
	for _, r := range rows {
		al := &domain.AuditLog{
			ID:         r.ID.String(),
			EntityType: r.EntityType,
			EntityID:   r.EntityID,
			Action:     domain.AuditAction(r.Action),
			UserID:     fromPgText(r.UserID),
			UserName:   fromPgText(r.UserName),
			IPAddress:  fromPgText(r.IpAddress),
			UserAgent:  fromPgText(r.UserAgent),
			Timestamp:  r.Timestamp.Time,
		}
		if len(r.OldValues) > 0 && string(r.OldValues) != "null" {
			_ = json.Unmarshal(r.OldValues, &al.OldValues)
		}
		if len(r.NewValues) > 0 && string(r.NewValues) != "null" {
			_ = json.Unmarshal(r.NewValues, &al.NewValues)
		}
		if len(r.Changes) > 0 && string(r.Changes) != "null" {
			_ = json.Unmarshal(r.Changes, &al.Changes)
		}
		result = append(result, al)
	}
	return result
}
