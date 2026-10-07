package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type admissionGroupBinding struct {
	GroupID       int64           `json:"group_id"`
	Priority      int             `json:"priority"`
	AllowedModels json.RawMessage `json:"allowed_models,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
}

type admissionMembership struct {
	Mode           string                  `json:"mode,omitempty"`
	Target         *admissionGroupBinding  `json:"target,omitempty"`
	Original       []admissionGroupBinding `json:"original,omitempty"`
	Captured       bool                    `json:"captured,omitempty"`
	Prechecked     bool                    `json:"prechecked,omitempty"`
	Before         []admissionGroupBinding `json:"before,omitempty"`
	Added          []admissionGroupBinding `json:"added,omitempty"`
	Removed        []admissionGroupBinding `json:"removed,omitempty"`
	Source         *admissionGroupBinding  `json:"source,omitempty"`
	After          []admissionGroupBinding `json:"after,omitempty"`
	RoutingPending bool                    `json:"routing_pending,omitempty"`
	// ContinuousChecking marks a lease owned by the post-admission checker.
	// It is persisted with membership so an expired lease can be safely reclaimed
	// without confusing it with an initial qualification attempt.
	ContinuousChecking bool `json:"continuous_checking,omitempty"`
	ContinuousAttempts int  `json:"continuous_attempts,omitempty"`
}

func (m admissionMembership) ownsBindings() bool {
	return m.Target != nil || len(m.Added) > 0 || len(m.Removed) > 0
}

type admissionCandidate struct {
	service.QualityAdmissionCandidate
	Generation    int64
	Lease         string
	LeaseRevision int64
	LeaseUntil    *time.Time
	Membership    admissionMembership
}

const admissionCandidateColumns = `account_id,rule_id,generation,status,consecutive_passes,attempts,reason,
	last_checked_at,next_check_at,qualified_at,admitted_at,updated_at,lease,lease_revision,lease_until,membership`

func admissionCandidates(ctx context.Context, tx sqlExecutor, suffix string, args ...any) ([]*admissionCandidate, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+admissionCandidateColumns+` FROM quality_admission_candidates `+suffix, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []*admissionCandidate{}
	for rows.Next() {
		item, err := scanAdmissionCandidate(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanAdmissionCandidate(rows *sql.Rows) (*admissionCandidate, error) {
	item := &admissionCandidate{}
	var raw []byte
	err := rows.Scan(&item.AccountID, &item.RuleID, &item.Generation, &item.Status, &item.ConsecutivePasses, &item.Attempts, &item.Reason,
		&item.LastCheckedAt, &item.NextCheckAt, &item.QualifiedAt, &item.AdmittedAt, &item.UpdatedAt,
		&item.Lease, &item.LeaseRevision, &item.LeaseUntil, &raw)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &item.Membership); err != nil {
		return nil, err
	}
	return item, nil
}

func saveAdmissionCandidate(ctx context.Context, tx *sql.Tx, candidate *admissionCandidate) error {
	raw, err := json.Marshal(candidate.Membership)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE quality_admission_candidates SET generation=$2,status=$3,
		consecutive_passes=$4,attempts=$5,reason=$6,last_checked_at=$7,next_check_at=$8,
		qualified_at=$9,admitted_at=$10,lease=$11,lease_revision=$12,lease_until=$13,membership=$14::jsonb,
		updated_at=NOW() WHERE account_id=$1 AND rule_id=$15`, candidate.AccountID, candidate.Generation, candidate.Status,
		candidate.ConsecutivePasses, candidate.Attempts, candidate.Reason, candidate.LastCheckedAt,
		candidate.NextCheckAt, candidate.QualifiedAt, candidate.AdmittedAt, candidate.Lease,
		candidate.LeaseRevision, candidate.LeaseUntil, string(raw), candidate.RuleID)
	return err
}

func admissionBindings(ctx context.Context, tx *sql.Tx, accountID int64) ([]admissionGroupBinding, error) {
	rows, err := tx.QueryContext(ctx, `SELECT group_id,priority,allowed_models,created_at
		FROM account_groups WHERE account_id=$1 ORDER BY group_id FOR UPDATE`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bindings := []admissionGroupBinding{}
	for rows.Next() {
		var item admissionGroupBinding
		var models []byte
		if err = rows.Scan(&item.GroupID, &item.Priority, &models, &item.CreatedAt); err != nil {
			return nil, err
		}
		item.AllowedModels = models
		bindings = append(bindings, item)
	}
	return bindings, rows.Err()
}

func admissionBindingIDs(bindings []admissionGroupBinding) []int64 {
	ids := make([]int64, 0, len(bindings))
	for _, binding := range bindings {
		ids = append(ids, binding.GroupID)
	}
	return ids
}

func admissionGroupChanged(ctx context.Context, tx *sql.Tx, accountID int64, ids []int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE shared_pool_accounts SET assigned=assigned OR EXISTS(
		SELECT 1 FROM account_groups WHERE account_id=$1),updated_at=NOW() WHERE account_id=$1`, accountID); err != nil {
		return err
	}
	return enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountGroupsChanged, &accountID, nil, buildSchedulerGroupPayload(ids))
}
