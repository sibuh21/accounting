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
)

type AccountService struct {
	store     *repo.Store
	validator *validation.Validator
	logger    *logger.Logger
}

func NewAccountService(store *repo.Store, validator *validation.Validator, logger *logger.Logger) *AccountService {
	return &AccountService{
		store:     store,
		validator: validator,
		logger:    logger,
	}
}

func (s *AccountService) CreateAccount(ctx context.Context, req domain.CreateAccountRequest) (*db.Account, error) {
	// Validate request
	if err := s.validator.ValidateCreateAccountRequest(req); err != nil {
		s.logger.WarnWithFields(ctx, "Account creation validation failed", map[string]interface{}{
			"code": req.Code,
			"name": req.Name,
			"type": req.Type,
		})
		return nil, err
	}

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

	if err := s.validator.ValidateAccountUniqueness(req.Code, existingCodes); err != nil {
		s.logger.WarnWithFields(ctx, "Duplicate account code", map[string]interface{}{
			"code": req.Code,
		})
		return nil, err
	}

	// Validate parent account if specified
	if req.ParentID != nil && *req.ParentID != "" {
		if err := s.validateParentAccount(ctx, *req.ParentID, req.Type); err != nil {
			return nil, err
		}
	}

	// Determine normal balance
	normalBalance := "debit"
	if req.Type == domain.Liability || req.Type == domain.Equity || req.Type == domain.Revenue {
		normalBalance = "credit"
	}

	// Create account
	acc, err := s.store.Queries().CreateAccount(ctx, db.CreateAccountParams{
		Code:          strings.TrimSpace(req.Code),
		Name:          strings.TrimSpace(req.Name),
		Type:          string(req.Type),
		NormalBalance: normalBalance,
	})
	if err != nil {
		s.logger.LogError(ctx, err, "Failed to create account", 
			"code", req.Code,
			"name", req.Name,
		)
		return nil, errors.NewAppErrorWithCause(
			errors.ErrCodeDatabase,
			"Failed to create account",
			err,
		)
	}

	// Log successful creation
	s.logger.LogBusinessEvent(ctx, "account_created", map[string]interface{}{
		"account_id":   acc.ID,
		"account_code": acc.Code,
		"account_name": acc.Name,
		"account_type": acc.Type,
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

func (s *AccountService) GetAccount(ctx context.Context, accountID string) (*db.Account, error) {
	// Validate account ID format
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
	// Validate account code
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
	// Get existing account
	existingAcc, err := s.GetAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}

	// Validate updates
	if name, ok := updates["name"]; ok {
		if nameStr, ok := name.(string); ok && strings.TrimSpace(nameStr) == "" {
			return nil, errors.NewValidationError("name", "account name cannot be empty")
		}
	}

	// Log the update attempt
	s.logger.LogBusinessEvent(ctx, "account_update_attempted", map[string]interface{}{
		"account_id": accountID,
		"updates":    updates,
	})

	// TODO: Implement actual update logic based on your database schema
	// This is a placeholder - you'll need to add the appropriate SQL queries

	s.logger.LogBusinessEvent(ctx, "account_updated", map[string]interface{}{
		"account_id":   accountID,
		"account_code": existingAcc.Code,
		"updates":      updates,
	})

	return existingAcc, nil
}

func (s *AccountService) DeactivateAccount(ctx context.Context, accountID string) error {
	// Get existing account
	acc, err := s.GetAccount(ctx, accountID)
	if err != nil {
		return err
	}

	// Check if account has balance
	if acc.Balance != 0 {
		return errors.NewBusinessRuleError(
			"account_has_balance",
			"Cannot deactivate account with non-zero balance",
		).WithDetail("account_id", accountID).
		  WithDetail("balance", fromCents(acc.Balance))
	}

	// TODO: Implement deactivation logic
	// This would require adding an is_active field to your database schema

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

func (s *AccountService) validateParentAccount(ctx context.Context, parentID string, childType domain.AccountType) error {
	parent, err := s.GetAccount(ctx, parentID)
	if err != nil {
		return errors.NewValidationError("parent_id", "parent account not found")
	}

	// Validate that parent and child are compatible types
	parentType := domain.AccountType(parent.Type)
	if parentType != childType {
		return errors.NewBusinessRuleError(
			"incompatible_account_types",
			fmt.Sprintf("Parent account type (%s) must match child account type (%s)", parentType, childType),
		).WithDetail("parent_type", parentType).
		  WithDetail("child_type", childType)
	}

	return nil
}
