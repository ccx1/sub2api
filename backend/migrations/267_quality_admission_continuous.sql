-- Continuous admission checks are stored in the rule JSON and candidate
-- membership JSON, preserving compatibility with existing installations.
-- This partial index keeps due admitted members cheap to claim when the
-- optional post-admission checker is enabled.
CREATE INDEX IF NOT EXISTS quality_admission_candidates_admitted_due_idx
    ON quality_admission_candidates(rule_id, next_check_at, account_id)
    WHERE status = 'admitted';
