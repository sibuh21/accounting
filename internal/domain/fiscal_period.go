package domain

import (
	"fmt"
	"time"
)

// FiscalPeriod represents a fiscal period (month, quarter, year)
type FiscalPeriod struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Type      FiscalPeriodType `json:"type"`
	StartDate time.Time        `json:"start_date"`
	EndDate   time.Time        `json:"end_date"`
	Status    PeriodStatus     `json:"status"`
	CreatedAt time.Time        `json:"created_at"`
	ClosedAt  *time.Time       `json:"closed_at,omitempty"`
}

type FiscalPeriodType string

const (
	PeriodTypeMonth   FiscalPeriodType = "month"
	PeriodTypeQuarter FiscalPeriodType = "quarter"
	PeriodTypeYear    FiscalPeriodType = "year"
)

type PeriodStatus string

const (
	PeriodStatusOpen   PeriodStatus = "open"
	PeriodStatusClosed PeriodStatus = "closed"
	PeriodStatusLocked PeriodStatus = "locked"
)

// NewFiscalPeriod creates a new fiscal period
func NewFiscalPeriod(name string, periodType FiscalPeriodType, startDate, endDate time.Time) *FiscalPeriod {
	return &FiscalPeriod{
		ID:        fmt.Sprintf("fp_%d", time.Now().UnixNano()),
		Name:      name,
		Type:      periodType,
		StartDate: startDate,
		EndDate:   endDate,
		Status:    PeriodStatusOpen,
		CreatedAt: time.Now(),
	}
}

// IsActive checks if the period is currently active
func (fp *FiscalPeriod) IsActive() bool {
	now := time.Now()
	return now.After(fp.StartDate) && now.Before(fp.EndDate) && fp.Status == PeriodStatusOpen
}

// CanPostEntries checks if entries can be posted to this period
func (fp *FiscalPeriod) CanPostEntries() bool {
	return fp.Status == PeriodStatusOpen
}

// Close closes the fiscal period
func (fp *FiscalPeriod) Close() error {
	if fp.Status != PeriodStatusOpen {
		return fmt.Errorf("cannot close period with status: %s", fp.Status)
	}
	
	now := time.Now()
	fp.Status = PeriodStatusClosed
	fp.ClosedAt = &now
	return nil
}

// CreateFiscalPeriodRequest represents a request to create a fiscal period
type CreateFiscalPeriodRequest struct {
	Name      string           `json:"name" validate:"required,max=100"`
	Type      FiscalPeriodType `json:"type" validate:"required"`
	StartDate time.Time        `json:"start_date" validate:"required"`
	EndDate   time.Time        `json:"end_date" validate:"required"`
}

// Validate validates the fiscal period request
func (req *CreateFiscalPeriodRequest) Validate() error {
	if req.StartDate.After(req.EndDate) {
		return fmt.Errorf("start date must be before end date")
	}
	
	if req.StartDate.Before(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)) {
		return fmt.Errorf("start date is too far in the past")
	}
	
	return nil
}