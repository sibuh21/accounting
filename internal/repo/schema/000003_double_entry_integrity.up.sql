-- Double-entry bookkeeping integrity enhancements

-- Extend journal_entries for entry types, reversals, and posting timestamps
ALTER TABLE journal_entries ADD COLUMN IF NOT EXISTS entry_type TEXT NOT NULL DEFAULT 'standard';
ALTER TABLE journal_entries ADD COLUMN IF NOT EXISTS reversed_entry_id UUID REFERENCES journal_entries(id);
ALTER TABLE journal_entries ADD COLUMN IF NOT EXISTS reversed_by_entry_id UUID REFERENCES journal_entries(id);
ALTER TABLE journal_entries ADD COLUMN IF NOT EXISTS reversal_reason TEXT;
ALTER TABLE journal_entries ADD COLUMN IF NOT EXISTS posted_at TIMESTAMP WITH TIME ZONE;

CREATE INDEX IF NOT EXISTS idx_journal_entries_entry_type ON journal_entries(entry_type);
CREATE INDEX IF NOT EXISTS idx_journal_entries_reversed_entry_id ON journal_entries(reversed_entry_id);

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_entry_type') THEN
        ALTER TABLE journal_entries ADD CONSTRAINT chk_entry_type
            CHECK (entry_type IN ('standard', 'adjusting', 'closing', 'reversing'));
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_entry_line_non_negative') THEN
        ALTER TABLE entry_lines ADD CONSTRAINT chk_entry_line_non_negative
            CHECK (debit >= 0 AND credit >= 0);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_entry_line_single_sided') THEN
        ALTER TABLE entry_lines ADD CONSTRAINT chk_entry_line_single_sided
            CHECK ((debit > 0 AND credit = 0) OR (credit > 0 AND debit = 0));
    END IF;
END $$;

-- Enforce double-entry balance (SUM(debit) = SUM(credit), >= 2 lines, > 0) for posted/reversed entries
CREATE OR REPLACE FUNCTION check_journal_entry_balance()
RETURNS TRIGGER AS $$
DECLARE
    v_entry_id UUID;
    v_status TEXT;
    v_total_debit BIGINT;
    v_total_credit BIGINT;
    v_line_count INT;
BEGIN
    IF TG_TABLE_NAME = 'entry_lines' THEN
        v_entry_id := COALESCE(NEW.journal_entry_id, OLD.journal_entry_id);
    ELSE
        v_entry_id := COALESCE(NEW.id, OLD.id);
    END IF;

    SELECT status INTO v_status FROM journal_entries WHERE id = v_entry_id;

    -- Entry may have been deleted while in draft
    IF v_status IS NULL THEN
        RETURN NULL;
    END IF;

    IF v_status IN ('posted', 'reversed') THEN
        SELECT
            COALESCE(SUM(debit), 0),
            COALESCE(SUM(credit), 0),
            COUNT(*)
        INTO v_total_debit, v_total_credit, v_line_count
        FROM entry_lines
        WHERE journal_entry_id = v_entry_id;

        IF v_line_count < 2 THEN
            RAISE EXCEPTION 'double-entry violation: journal entry % must have at least 2 lines (got %)', v_entry_id, v_line_count;
        END IF;

        IF v_total_debit <= 0 OR v_total_debit <> v_total_credit THEN
            RAISE EXCEPTION 'double-entry violation: journal entry % is unbalanced (debits=%, credits=%)', v_entry_id, v_total_debit, v_total_credit;
        END IF;
    END IF;

    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_check_entry_lines_balance ON entry_lines;
CREATE CONSTRAINT TRIGGER trg_check_entry_lines_balance
    AFTER INSERT OR UPDATE OR DELETE ON entry_lines
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_journal_entry_balance();

DROP TRIGGER IF EXISTS trg_check_journal_entry_balance ON journal_entries;
CREATE CONSTRAINT TRIGGER trg_check_journal_entry_balance
    AFTER INSERT OR UPDATE OF status ON journal_entries
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_journal_entry_balance();

-- Enforce immutability of posted/reversed journal entries and their lines
CREATE OR REPLACE FUNCTION prevent_posted_entry_mutation()
RETURNS TRIGGER AS $$
DECLARE
    v_status TEXT;
BEGIN
    IF TG_TABLE_NAME = 'entry_lines' THEN
        SELECT status INTO v_status FROM journal_entries WHERE id = COALESCE(OLD.journal_entry_id, NEW.journal_entry_id);
        IF v_status IN ('posted', 'reversed') THEN
            RAISE EXCEPTION 'immutability violation: cannot modify or delete lines of % journal entry', v_status;
        END IF;
        RETURN COALESCE(NEW, OLD);
    END IF;

    IF TG_OP = 'DELETE' THEN
        IF OLD.status IN ('posted', 'reversed') THEN
            RAISE EXCEPTION 'immutability violation: cannot delete % journal entry; use a reversing entry', OLD.status;
        END IF;
        RETURN OLD;
    END IF;

    IF TG_OP = 'UPDATE' AND OLD.status IN ('posted', 'reversed') THEN
        -- Only allow transitioning from posted -> reversed with reversal metadata
        IF OLD.status = 'posted' AND NEW.status = 'reversed'
           AND NEW.date = OLD.date
           AND NEW.description = OLD.description
           AND NEW.entry_type = OLD.entry_type THEN
            RETURN NEW;
        END IF;
        RAISE EXCEPTION 'immutability violation: cannot modify % journal entry; use a reversing entry', OLD.status;
    END IF;

    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_immutable_entry_lines ON entry_lines;
CREATE TRIGGER trg_immutable_entry_lines
    BEFORE UPDATE OR DELETE ON entry_lines
    FOR EACH ROW EXECUTE FUNCTION prevent_posted_entry_mutation();

DROP TRIGGER IF EXISTS trg_immutable_journal_entries ON journal_entries;
CREATE TRIGGER trg_immutable_journal_entries
    BEFORE UPDATE OR DELETE ON journal_entries
    FOR EACH ROW EXECUTE FUNCTION prevent_posted_entry_mutation();
