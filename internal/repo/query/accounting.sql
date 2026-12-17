-- name: CreateAccount :one
INSERT INTO accounts (code, name, type, normal_balance, parent_id, is_active, description)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetAccount :one
SELECT * FROM accounts WHERE id = $1;

-- name: GetAccountForUpdate :one
SELECT * FROM accounts WHERE id = $1 FOR UPDATE;

-- name: GetAccountByCode :one
SELECT * FROM accounts WHERE code = $1;

-- name: GetAccountByCodeOrName :one
SELECT * FROM accounts
WHERE LOWER(code) = LOWER($1) OR LOWER(name) = LOWER($1)
ORDER BY CASE WHEN LOWER(code) = LOWER($1) THEN 0 ELSE 1 END
LIMIT 1;

-- name: ListAccounts :many
SELECT * FROM accounts ORDER BY code;

-- name: ListActiveAccounts :many
SELECT * FROM accounts WHERE is_active = true ORDER BY code;

-- name: CountActiveChildAccounts :one
SELECT COUNT(*) FROM accounts WHERE parent_id = $1 AND is_active = true;

-- name: UpdateAccount :one
UPDATE accounts
SET name = $2, description = $3, parent_id = $4, is_active = $5, updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;

-- name: DeactivateAccount :exec
UPDATE accounts
SET is_active = false, updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: UpdateAccountBalance :one
UPDATE accounts
SET balance = balance + $2, updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;

-- name: CreateJournalEntry :one
INSERT INTO journal_entries (
    date, description, reference, status, entry_type,
    created_by, reversed_entry_id, reversal_reason, posted_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetJournalEntry :one
SELECT * FROM journal_entries WHERE id = $1;

-- name: GetJournalEntryForUpdate :one
SELECT * FROM journal_entries WHERE id = $1 FOR UPDATE;

-- name: MarkJournalEntryPosted :one
UPDATE journal_entries
SET status = 'posted', posted_at = $2, updated_at = CURRENT_TIMESTAMP
WHERE id = $1 AND status = 'draft'
RETURNING *;

-- name: MarkJournalEntryReversed :one
UPDATE journal_entries
SET status = 'reversed', reversed_by_entry_id = $2, reversal_reason = $3, updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;

-- name: CreateEntryLine :one
INSERT INTO entry_lines (journal_entry_id, account_id, debit, credit, description, reference)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetEntryLinesByJournalEntryID :many
SELECT el.*, a.code AS account_code, a.name AS account_name
FROM entry_lines el
JOIN accounts a ON a.id = el.account_id
WHERE el.journal_entry_id = $1
ORDER BY el.id;

-- name: ListJournalEntries :many
SELECT je.*, COALESCE(json_agg(el.*) FILTER (WHERE el.id IS NOT NULL), '[]') AS lines
FROM journal_entries je
LEFT JOIN entry_lines el ON je.id = el.journal_entry_id
GROUP BY je.id
ORDER BY je.date DESC, je.created_at DESC;

-- name: ListClosingEntries :many
SELECT je.*, COALESCE(json_agg(el.*) FILTER (WHERE el.id IS NOT NULL), '[]') AS lines
FROM journal_entries je
LEFT JOIN entry_lines el ON je.id = el.journal_entry_id
WHERE je.entry_type = 'closing' AND je.date >= $1 AND je.date <= $2
GROUP BY je.id
ORDER BY je.date DESC, je.created_at DESC;

-- name: GetTrialBalance :many
SELECT code, name, type, normal_balance, balance
FROM accounts
ORDER BY code;

-- name: GetAccountOpeningActivity :one
SELECT
    COALESCE(SUM(el.debit), 0)::BIGINT AS total_debit,
    COALESCE(SUM(el.credit), 0)::BIGINT AS total_credit
FROM entry_lines el
JOIN journal_entries je ON je.id = el.journal_entry_id
WHERE el.account_id = $1
  AND je.status IN ('posted', 'reversed')
  AND je.date < $2;

-- name: GetAccountLedgerLines :many
SELECT
    el.id AS line_id,
    je.id AS journal_entry_id,
    je.date AS entry_date,
    je.description AS entry_description,
    je.reference AS entry_reference,
    je.status AS entry_status,
    je.entry_type AS entry_type,
    el.debit,
    el.credit,
    el.description AS line_description,
    el.reference AS line_reference
FROM entry_lines el
JOIN journal_entries je ON je.id = el.journal_entry_id
WHERE el.account_id = $1
  AND je.status IN ('posted', 'reversed')
  AND je.date >= $2
  AND je.date <= $3
ORDER BY je.date ASC, je.created_at ASC, el.id ASC;

-- name: GetAccountBalancesAsOfDate :many
SELECT
    a.id,
    a.code,
    a.name,
    a.type,
    a.normal_balance,
    a.is_active,
    COALESCE(SUM(el.debit) FILTER (WHERE je.id IS NOT NULL), 0)::BIGINT AS total_debit,
    COALESCE(SUM(el.credit) FILTER (WHERE je.id IS NOT NULL), 0)::BIGINT AS total_credit
FROM accounts a
LEFT JOIN entry_lines el ON a.id = el.account_id
LEFT JOIN journal_entries je ON je.id = el.journal_entry_id
    AND je.status IN ('posted', 'reversed')
    AND je.date <= $1
GROUP BY a.id, a.code, a.name, a.type, a.normal_balance, a.is_active
ORDER BY a.code;

-- name: GetPeriodActivityByAccount :many
SELECT
    a.id,
    a.code,
    a.name,
    a.type,
    a.normal_balance,
    COALESCE(SUM(el.debit) FILTER (WHERE je.id IS NOT NULL), 0)::BIGINT AS total_debit,
    COALESCE(SUM(el.credit) FILTER (WHERE je.id IS NOT NULL), 0)::BIGINT AS total_credit
FROM accounts a
LEFT JOIN entry_lines el ON a.id = el.account_id
LEFT JOIN journal_entries je ON je.id = el.journal_entry_id
    AND je.status IN ('posted', 'reversed')
    AND je.entry_type <> 'closing'
    AND je.date >= $1
    AND je.date <= $2
GROUP BY a.id, a.code, a.name, a.type, a.normal_balance
ORDER BY a.code;

-- name: GetCashFlowEntries :many
SELECT
    je.id AS journal_entry_id,
    je.date AS entry_date,
    je.description AS entry_description,
    je.reference AS entry_reference,
    el.account_id,
    a.code AS account_code,
    a.name AS account_name,
    a.type AS account_type,
    el.debit,
    el.credit
FROM journal_entries je
JOIN entry_lines el ON el.journal_entry_id = je.id
JOIN accounts a ON a.id = el.account_id
WHERE je.status IN ('posted', 'reversed')
  AND je.entry_type <> 'closing'
  AND je.date >= $1
  AND je.date <= $2
  AND EXISTS (
      SELECT 1
      FROM entry_lines cel
      JOIN accounts ca ON ca.id = cel.account_id
      WHERE cel.journal_entry_id = je.id
        AND (ca.code = '1000' OR LOWER(ca.name) LIKE '%cash%')
  )
ORDER BY je.date ASC, je.created_at ASC, el.id ASC;

-- name: CreateAccountBalanceHistory :one
INSERT INTO account_balances_history (account_id, balance, balance_date, journal_entry_id)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListAccountBalanceHistory :many
SELECT * FROM account_balances_history
WHERE account_id = $1
ORDER BY balance_date DESC, created_at DESC;

-- name: CreateFiscalPeriod :one
INSERT INTO fiscal_periods (name, type, start_date, end_date, status)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetFiscalPeriod :one
SELECT * FROM fiscal_periods WHERE id = $1;

-- name: GetFiscalPeriodForDate :one
SELECT * FROM fiscal_periods
WHERE start_date <= $1 AND end_date >= $1
ORDER BY CASE WHEN status = 'locked' THEN 0 WHEN status = 'closed' THEN 1 ELSE 2 END, start_date DESC
LIMIT 1;

-- name: GetFiscalPeriodByEndDate :one
SELECT * FROM fiscal_periods
WHERE end_date >= $1 AND end_date <= $2
ORDER BY end_date DESC
LIMIT 1;

-- name: ListFiscalPeriods :many
SELECT * FROM fiscal_periods
ORDER BY start_date DESC;

-- name: UpdateFiscalPeriodStatus :one
UPDATE fiscal_periods
SET status = $2, closed_at = $3
WHERE id = $1
RETURNING *;

-- name: CreateAuditLog :one
INSERT INTO audit_logs (
    entity_type, entity_id, action, user_id, user_name,
    old_values, new_values, changes, ip_address, user_agent, timestamp
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetAuditTrailByEntity :many
SELECT * FROM audit_logs
WHERE entity_type = $1 AND entity_id = $2
ORDER BY timestamp DESC;

-- name: ListAuditLogs :many
SELECT * FROM audit_logs
WHERE timestamp >= $1 AND timestamp <= $2
  AND ($3::TEXT = '' OR entity_type = $3)
  AND ($4::TEXT = '' OR action = $4)
  AND ($5::TEXT = '' OR user_id = $5)
ORDER BY timestamp DESC
LIMIT $6;
