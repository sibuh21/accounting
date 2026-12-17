package service

import (
	"accounting/internal/domain"
	"accounting/internal/errors"
	"accounting/internal/logger"
	"accounting/internal/repo"
	"accounting/internal/repo/db"
	"accounting/internal/validation"
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type AccountService struct {
	store     repo.DataStore
	validator *validation.Validator
	logger    *logger.Logger
	auditSvc  *AuditService
}

func NewAccountService(store repo.DataStore, validator *validation.Validator, logger *logger.Logger, auditSvc ...*AuditService) *AccountService {
	svc := &AccountService{
		store:     store,
		validator: validator,
		logger:    logger,
	}
	if len(auditSvc) > 0 {
		svc.auditSvc = auditSvc[0]
	}
	return svc
}

func (s *AccountService) CreateAccount(ctx context.Context, req domain.CreateAccountRequest) (*db.Account, error) {
	if err := s.validator.ValidateCreateAccountRequest(req); err != nil {
		s.logger.WarnWithFields(ctx, "Account creation validation failed", map[string]interface{}{
			"code": req.Code,
			"name": req.Name,
			"type": req.Type,
		})
		return nil, err
	}

	trimmedCode := strings.TrimSpace(req.Code)
	trimmedName := strings.TrimSpace(req.Name)

	// Check for duplicate account code
	existingAccounts, err := s.store.Queries().ListAccounts(ctx)
	if err != nil {
		s.logger.LogError(ctx, err, "Failed to check existing accounts")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to validate account uniqueness",
			err,
		)
	}

	existingCodes := make([]string, len(existingAccounts))
	for i, acc := range existingAccounts {
		existingCodes[i] = acc.Code
	}

	if err := s.validator.ValidateAccountUniqueness(trimmedCode, existingCodes); err != nil {
		s.logger.WarnWithFields(ctx, "Duplicate account code", map[string]interface{}{
			"code": trimmedCode,
		})
		return nil, err
	}

	// Validate parent account if specified
	var parentUUID pgtype.UUID
	if req.ParentID != nil && strings.TrimSpace(*req.ParentID) != "" {
		parsedParent, err := s.validateParentAccount(ctx, *req.ParentID, req.Type)
		if err != nil {
			return nil, err
		}
		parentUUID = toPgUUID(parsedParent)
	}

	// Determine normal balance (allowing explicit override for contra accounts)
	normalBalance := string(domain.DefaultNormalBalance(req.Type))
	if req.NormalBalance != "" {
		normalBalance = string(req.NormalBalance)
	}

	acc, err := s.store.Queries().CreateAccount(ctx, db.CreateAccountParams{
		Code:          trimmedCode,
		Name:          trimmedName,
		Type:          string(req.Type),
		NormalBalance: normalBalance,
		ParentID:      parentUUID,
		IsActive:      true,
		Description:   toPgText(req.Description),
	})
	if err != nil {
		s.logger.LogError(ctx, err, "Failed to create account",
			"code", trimmedCode,
			"name", trimmedName,
		)
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to create account",
			err,
		)
	}

	s.recordAudit(ctx, s.store.Queries(), "account", acc.ID.String(), domain.AuditActionCreate, "", nil, map[string]interface{}{
		"code":           acc.Code,
		"name":           acc.Name,
		"type":           acc.Type,
		"normal_balance": acc.NormalBalance,
		"is_active":      acc.IsActive,
	})

	s.logger.LogBusinessEvent(ctx, "account_created", map[string]interface{}{
		"account_id":     acc.ID,
		"account_code":   acc.Code,
		"account_name":   acc.Name,
		"account_type":   acc.Type,
		"normal_balance": acc.NormalBalance,
	})

	return &acc, nil
}

func (s *AccountService) ListAccounts(ctx context.Context) ([]db.Account, error) {
	accounts, err := s.store.Queries().ListAccounts(ctx)
	if err != nil {
		s.logger.LogError(ctx, err, "Failed to list accounts")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to retrieve accounts",
			err,
		)
	}

	s.logger.InfoWithFields(ctx, "Accounts retrieved", map[string]interface{}{
		"count": len(accounts),
	})

	return accounts, nil
}

func (s *AccountService) ListActiveAccounts(ctx context.Context) ([]db.Account, error) {
	accounts, err := s.store.Queries().ListActiveAccounts(ctx)
	if err != nil {
		s.logger.LogError(ctx, err, "Failed to list active accounts")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to retrieve active accounts",
			err,
		)
	}
	return accounts, nil
}

func (s *AccountService) GetAccount(ctx context.Context, accountID string) (*db.Account, error) {
	if strings.TrimSpace(accountID) == "" {
		return nil, errors.NewValidationError("account_id", "account ID is required")
	}

	accountUUID, err := parseUUID(accountID)
	if err != nil {
		return nil, errors.NewValidationError("account_id", "invalid account ID format")
	}

	acc, err := s.store.Queries().GetAccount(ctx, accountUUID)
	if err != nil {
		if isNotFoundError(err) {
			s.logger.WarnWithFields(ctx, "Account not found", map[string]interface{}{
				"account_id": accountID,
			})
			return nil, errors.ErrAccountNotFound.WithDetail("account_id", accountID)
		}

		s.logger.LogError(ctx, err, "Failed to get account", "account_id", accountID)
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to retrieve account",
			err,
		)
	}

	return &acc, nil
}

func (s *AccountService) GetAccountByCode(ctx context.Context, code string) (*db.Account, error) {
	if err := s.validator.ValidateAccountCode(code); err != nil {
		return nil, err
	}

	acc, err := s.store.Queries().GetAccountByCode(ctx, code)
	if err != nil {
		if isNotFoundError(err) {
			s.logger.WarnWithFields(ctx, "Account not found by code", map[string]interface{}{
				"account_code": code,
			})
			return nil, errors.ErrAccountNotFound.WithDetail("account_code", code)
		}

		s.logger.LogError(ctx, err, "Failed to get account by code", "account_code", code)
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to retrieve account",
			err,
		)
	}

	return &acc, nil
}

func (s *AccountService) UpdateAccount(ctx context.Context, accountID string, updates map[string]interface{}) (*db.Account, error) {
	existingAcc, err := s.GetAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}

	// Disallow changing accounting-critical immutable fields
	for _, forbidden := range []string{"code", "type", "normal_balance", "balance"} {
		if _, exists := updates[forbidden]; exists {
			return nil, errors.NewBusinessRuleError(
				"immutable_account_field",
				fmt.Sprintf("Field '%s' cannot be modified after account creation", forbidden),
			).WithDetail("field", forbidden)
		}
	}

	newName := existingAcc.Name
	if name, ok := updates["name"]; ok {
		nameStr, isStr := name.(string)
		if !isStr || strings.TrimSpace(nameStr) == "" {
			return nil, errors.NewValidationError("name", "account name cannot be empty")
		}
		if len(strings.TrimSpace(nameStr)) > 100 {
			return nil, errors.NewValidationError("name", "account name must be 100 characters or less")
		}
		newName = strings.TrimSpace(nameStr)
	}

	newDesc := existingAcc.Description
	if desc, ok := updates["description"]; ok {
		if desc == nil {
			newDesc = pgtype.Text{}
		} else if descStr, isStr := desc.(string); isStr {
			if len(descStr) > 500 {
				return nil, errors.NewValidationError("description", "description must be 500 characters or less")
			}
			newDesc = toPgText(descStr)
		} else {
			return nil, errors.NewValidationError("description", "description must be a string")
		}
	}

	newParent := existingAcc.ParentID
	if parentVal, ok := updates["parent_id"]; ok {
		if parentVal == nil || parentVal == "" {
			newParent = pgtype.UUID{}
		} else if parentStr, isStr := parentVal.(string); isStr {
			if strings.EqualFold(strings.TrimSpace(parentStr), existingAcc.ID.String()) {
				return nil, errors.NewBusinessRuleError("circular_parent", "Account cannot be its own parent")
			}
			parsedParent, err := s.validateParentAccount(ctx, parentStr, domain.AccountType(existingAcc.Type))
			if err != nil {
				return nil, err
			}
			if err := s.checkNoParentCycle(ctx, existingAcc.ID, parsedParent); err != nil {
				return nil, err
			}
			newParent = toPgUUID(parsedParent)
		} else {
			return nil, errors.NewValidationError("parent_id", "parent_id must be a UUID string")
		}
	}

	newIsActive := existingAcc.IsActive
	if activeVal, ok := updates["is_active"]; ok {
		activeBool, isBool := activeVal.(bool)
		if !isBool {
			return nil, errors.NewValidationError("is_active", "is_active must be a boolean")
		}
		if !activeBool && existingAcc.Balance != 0 {
			return nil, errors.NewBusinessRuleError(
				"account_has_balance",
				"Cannot deactivate account with non-zero balance",
			).WithDetail("account_id", accountID).
				WithDetail("balance", fromCents(existingAcc.Balance))
		}
		newIsActive = activeBool
	}

	updatedAcc, err := s.store.Queries().UpdateAccount(ctx, db.UpdateAccountParams{
		ID:          existingAcc.ID,
		Name:        newName,
		Description: newDesc,
		ParentID:    newParent,
		IsActive:    newIsActive,
	})
	if err != nil {
		s.logger.LogError(ctx, err, "Failed to update account", "account_id", accountID)
		return nil, errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to update account", err)
	}

	s.recordAudit(ctx, s.store.Queries(), "account", accountID, domain.AuditActionUpdate, "",
		map[string]interface{}{
			"name":        existingAcc.Name,
			"description": fromPgText(existingAcc.Description),
			"is_active":   existingAcc.IsActive,
		},
		map[string]interface{}{
			"name":        updatedAcc.Name,
			"description": fromPgText(updatedAcc.Description),
			"is_active":   updatedAcc.IsActive,
		},
	)

	s.logger.LogBusinessEvent(ctx, "account_updated", map[string]interface{}{
		"account_id":   accountID,
		"account_code": updatedAcc.Code,
		"updates":      updates,
	})

	return &updatedAcc, nil
}

func (s *AccountService) DeactivateAccount(ctx context.Context, accountID string) error {
	acc, err := s.GetAccount(ctx, accountID)
	if err != nil {
		return err
	}

	if !acc.IsActive {
		return errors.NewBusinessRuleError("already_inactive", "Account is already inactive").
			WithDetail("account_id", accountID)
	}

	if acc.Balance != 0 {
		return errors.NewBusinessRuleError(
			"account_has_balance",
			"Cannot deactivate account with non-zero balance",
		).WithDetail("account_id", accountID).
			WithDetail("balance", fromCents(acc.Balance))
	}

	activeChildren, err := s.store.Queries().CountActiveChildAccounts(ctx, toPgUUID(acc.ID))
	if err != nil {
		return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to check child accounts", err)
	}
	if activeChildren > 0 {
		return errors.NewBusinessRuleError(
			"account_has_active_children",
			"Cannot deactivate account with active child accounts",
		).WithDetail("account_id", accountID).
			WithDetail("active_children", activeChildren)
	}

	if err := s.store.Queries().DeactivateAccount(ctx, acc.ID); err != nil {
		s.logger.LogError(ctx, err, "Failed to deactivate account", "account_id", accountID)
		return errors.NewAppErrorWithCause(errors.ErrCodeDatabase, "Failed to deactivate account", err)
	}

	s.recordAudit(ctx, s.store.Queries(), "account", accountID, domain.AuditActionDelete, "",
		map[string]interface{}{"is_active": true},
		map[string]interface{}{"is_active": false},
	)

	s.logger.LogBusinessEvent(ctx, "account_deactivated", map[string]interface{}{
		"account_id":   accountID,
		"account_code": acc.Code,
		"account_name": acc.Name,
	})

	return nil
}

func (s *AccountService) GetEntries(ctx context.Context) ([]db.ListJournalEntriesRow, error) {
	entries, err := s.store.Queries().ListJournalEntries(ctx)
	if err != nil {
		s.logger.LogError(ctx, err, "Failed to list journal entries")
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to retrieve journal entries",
			err,
		)
	}

	s.logger.InfoWithFields(ctx, "Journal entries retrieved", map[string]interface{}{
		"count": len(entries),
	})

	return entries, nil
}

// Helper methods

func (s *AccountService) validateParentAccount(ctx context.Context, parentID string, childType domain.AccountType) (uuid.UUID, error) {
	parent, err := s.GetAccount(ctx, parentID)
	if err != nil {
		return uuid.Nil, errors.NewValidationError("parent_id", "parent account not found")
	}

	if !parent.IsActive {
		return uuid.Nil, errors.NewBusinessRuleError("inactive_parent_account", "Parent account is inactive")
	}

	parentType := domain.AccountType(parent.Type)
	if parentType != childType {
		return uuid.Nil, errors.NewBusinessRuleError(
			"incompatible_account_types",
			fmt.Sprintf("Parent account type (%s) must match child account type (%s)", parentType, childType),
		).WithDetail("parent_type", parentType).
			WithDetail("child_type", childType)
	}

	return parent.ID, nil
}

func (s *AccountService) checkNoParentCycle(ctx context.Context, accountID, candidateParentID uuid.UUID) error {
	visited := map[uuid.UUID]bool{accountID: true}
	curr := candidateParentID
	for i := 0; i < 50; i++ {
		if visited[curr] {
			return errors.NewBusinessRuleError("circular_parent", "Parent hierarchy cannot form a cycle")
		}
		visited[curr] = true
		parentAcc, err := s.store.Queries().GetAccount(ctx, curr)
		if err != nil || !parentAcc.ParentID.Valid {
			return nil
		}
		curr = uuid.UUID(parentAcc.ParentID.Bytes)
	}
	return errors.NewBusinessRuleError("hierarchy_too_deep", "Account hierarchy exceeds maximum depth")
}

func (s *AccountService) recordAudit(ctx context.Context, q db.Querier, entityType, entityID string, action domain.AuditAction, userID string, oldVals, newVals map[string]interface{}) {
	if s.auditSvc == nil {
		return
	}
	al := domain.NewAuditLog(entityType, entityID, action, userID).WithChanges(oldVals, newVals)
	_ = s.auditSvc.LogAuditEventWithQuerier(ctx, q, al)
}
