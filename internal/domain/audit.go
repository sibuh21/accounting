package domain

import (
	"encoding/json"
	"fmt"
	"time"
)

// AuditLog represents an audit trail entry
type AuditLog struct {
	ID         string                 `json:"id"`
	EntityType string                 `json:"entity_type"`
	EntityID   string                 `json:"entity_id"`
	Action     AuditAction            `json:"action"`
	UserID     string                 `json:"user_id,omitempty"`
	UserName   string                 `json:"user_name,omitempty"`
	OldValues  map[string]interface{} `json:"old_values,omitempty"`
	NewValues  map[string]interface{} `json:"new_values,omitempty"`
	Changes    []FieldChange          `json:"changes,omitempty"`
	Timestamp  time.Time              `json:"timestamp"`
	IPAddress  string                 `json:"ip_address,omitempty"`
	UserAgent  string                 `json:"user_agent,omitempty"`
}

type AuditAction string

const (
	AuditActionCreate AuditAction = "create"
	AuditActionUpdate AuditAction = "update"
	AuditActionDelete AuditAction = "delete"
	AuditActionPost   AuditAction = "post"
	AuditActionReverse AuditAction = "reverse"
	AuditActionClose  AuditAction = "close"
)

type FieldChange struct {
	Field    string      `json:"field"`
	OldValue interface{} `json:"old_value"`
	NewValue interface{} `json:"new_value"`
}

// NewAuditLog creates a new audit log entry
func NewAuditLog(entityType, entityID string, action AuditAction, userID string) *AuditLog {
	return &AuditLog{
		ID:         fmt.Sprintf("audit_%d", time.Now().UnixNano()),
		EntityType: entityType,
		EntityID:   entityID,
		Action:     action,
		UserID:     userID,
		Timestamp:  time.Now(),
	}
}

// WithUser adds user information to the audit log
func (al *AuditLog) WithUser(userID, userName string) *AuditLog {
	al.UserID = userID
	al.UserName = userName
	return al
}

// WithRequest adds request information to the audit log
func (al *AuditLog) WithRequest(ipAddress, userAgent string) *AuditLog {
	al.IPAddress = ipAddress
	al.UserAgent = userAgent
	return al
}

// WithChanges adds field changes to the audit log
func (al *AuditLog) WithChanges(oldValues, newValues map[string]interface{}) *AuditLog {
	al.OldValues = oldValues
	al.NewValues = newValues
	
	// Calculate field changes
	changes := []FieldChange{}
	
	// Check for modified and new fields
	for field, newValue := range newValues {
		if oldValue, exists := oldValues[field]; exists {
			if !isEqual(oldValue, newValue) {
				changes = append(changes, FieldChange{
					Field:    field,
					OldValue: oldValue,
					NewValue: newValue,
				})
			}
		} else {
			changes = append(changes, FieldChange{
				Field:    field,
				OldValue: nil,
				NewValue: newValue,
			})
		}
	}
	
	// Check for deleted fields
	for field, oldValue := range oldValues {
		if _, exists := newValues[field]; !exists {
			changes = append(changes, FieldChange{
				Field:    field,
				OldValue: oldValue,
				NewValue: nil,
			})
		}
	}
	
	al.Changes = changes
	return al
}

// GetSummary returns a human-readable summary of the audit log
func (al *AuditLog) GetSummary() string {
	switch al.Action {
	case AuditActionCreate:
		return fmt.Sprintf("Created %s %s", al.EntityType, al.EntityID)
	case AuditActionUpdate:
		return fmt.Sprintf("Updated %s %s", al.EntityType, al.EntityID)
	case AuditActionDelete:
		return fmt.Sprintf("Deleted %s %s", al.EntityType, al.EntityID)
	case AuditActionPost:
		return fmt.Sprintf("Posted %s %s", al.EntityType, al.EntityID)
	case AuditActionReverse:
		return fmt.Sprintf("Reversed %s %s", al.EntityType, al.EntityID)
	case AuditActionClose:
		return fmt.Sprintf("Closed %s %s", al.EntityType, al.EntityID)
	default:
		return fmt.Sprintf("Performed %s on %s %s", al.Action, al.EntityType, al.EntityID)
	}
}

// isEqual compares two values for equality
func isEqual(a, b interface{}) bool {
	aJSON, _ := json.Marshal(a)
	bJSON, _ := json.Marshal(b)
	return string(aJSON) == string(bJSON)
}

// AuditableEntity interface for entities that support auditing
type AuditableEntity interface {
	GetEntityType() string
	GetEntityID() string
	GetAuditableFields() map[string]interface{}
}

// Implement AuditableEntity for Account
func (a *Account) GetEntityType() string {
	return "account"
}

func (a *Account) GetEntityID() string {
	return a.ID
}

func (a *Account) GetAuditableFields() map[string]interface{} {
	return map[string]interface{}{
		"code":           a.Code,
		"name":           a.Name,
		"type":           a.Type,
		"normal_balance": a.NormalBalance,
		"balance":        a.Balance,
		"parent_id":      a.ParentID,
		"is_active":      a.IsActive,
		"description":    a.Description,
	}
}

// Implement AuditableEntity for JournalEntry
func (je *JournalEntry) GetEntityType() string {
	return "journal_entry"
}

func (je *JournalEntry) GetEntityID() string {
	return je.ID
}

func (je *JournalEntry) GetAuditableFields() map[string]interface{} {
	return map[string]interface{}{
		"date":        je.Date,
		"description": je.Description,
		"reference":   je.Reference,
		"status":      je.Status,
		"created_by":  je.CreatedBy,
		"lines_count": len(je.Lines),
		"total_debit": je.GetTotalDebits(),
	}
}