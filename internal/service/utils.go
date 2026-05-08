package service

import (
	"math"
	"strings"

	"github.com/google/uuid"
)

func toCents(amount float64) int64 {
	return int64(math.Round(amount * 100))
}

func fromCents(cents int64) float64 {
	return float64(cents) / 100.0
}

func parseUUID(s string) (uuid.UUID, error) {
	return uuid.Parse(s)
}

func isNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	errStr := err.Error()
	return strings.Contains(errStr, "no rows") || 
		   strings.Contains(errStr, "not found") ||
		   strings.Contains(errStr, "sql: no rows in result set")
}
