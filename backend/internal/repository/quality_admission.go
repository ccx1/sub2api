package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type qualityAdmissionRepository struct{ db *sql.DB }

func NewQualityAdmissionRepository(db *sql.DB) service.QualityAdmissionRepository {
	return &qualityAdmissionRepository{db: db}
}

func readAdmissionPolicy(ctx context.Context, tx sqlExecutor, lock bool) (*service.QualityAdmissionPolicy, error) {
	query := `SELECT config FROM quality_admission_policy WHERE id=1`
	if lock {
		query += ` FOR UPDATE`
	}
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	policy := service.DefaultQualityAdmissionPolicy()
	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return nil, err
		}
		return nil, sql.ErrNoRows
	}
	var raw []byte
	if err = rows.Scan(&raw); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &policy); err != nil {
		return nil, err
	}
	return &policy, rows.Err()
}

func (r *qualityAdmissionRepository) GetPolicy(ctx context.Context) (*service.QualityAdmissionPolicy, error) {
	return readAdmissionPolicy(ctx, r.db, false)
}

func (r *qualityAdmissionRepository) SavePolicy(ctx context.Context, input *service.QualityAdmissionPolicy) (*service.QualityAdmissionPolicy, error) {
	if input == nil {
		return nil, infraerrors.BadRequest("QUALITY_ADMISSION_INVALID", "缺少筛选规则")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	previous, err := readAdmissionPolicy(ctx, tx, true)
	if err != nil {
		return nil, err
	}
	if input.Revision != previous.Revision {
		return nil, infraerrors.Conflict("QUALITY_ADMISSION_REVISION", "规则已被修改，请刷新后重试")
	}
	policy := *input
	policy.Revision, policy.Generation, policy.ActivatedAt = previous.Revision+1, previous.Generation, previous.ActivatedAt
	if policy.Enabled && policy.ActivatedAt == nil {
		now := time.Now().UTC()
		policy.ActivatedAt = &now
	}
	if policy.TargetGroupID > 0 && (policy.Enabled || policy.TargetGroupID != previous.TargetGroupID || policy.ModelID != previous.ModelID) {
		if _, err = admissionTarget(ctx, tx, &policy); err != nil {
			return nil, err
		}
	}
	if err = resetAdmissionPolicy(ctx, tx, previous, &policy); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE quality_admission_policy SET config=$1::jsonb,updated_at=NOW() WHERE id=1`, string(raw)); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &policy, nil
}

func resetAdmissionPolicy(ctx context.Context, tx *sql.Tx, old, next *service.QualityAdmissionPolicy) error {
	if service.QualityAdmissionCriteriaChanged(*old, *next) {
		next.Generation++
		members, err := admissionCandidates(ctx, tx, `WHERE status='admitted' ORDER BY account_id`)
		if err != nil {
			return err
		}
		for _, candidate := range members {
			account, err := lockAdmissionAccount(ctx, tx, candidate.AccountID)
			if err != nil {
				return err
			}
			if err = withdrawAdmission(ctx, tx, candidate, account, "pending", "规则变更，重新检测"); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE quality_admission_candidates SET generation=$1,
			status='pending',consecutive_passes=0,attempts=0,qualified_at=NULL,admitted_at=NULL,
			next_check_at=NOW(),reason='规则变更，重新检测',updated_at=NOW()
			WHERE status<>'conflict'`, next.Generation)
		if err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE quality_admission_candidates SET
		status=CASE WHEN status='checking' THEN 'pending' ELSE status END,
		lease='',lease_until=NULL,updated_at=NOW() WHERE lease<>''`)
	return err
}

func admissionInvalidGroup() error {
	return infraerrors.BadRequest("QUALITY_ADMISSION_GROUP", "目标必须是可用的 OpenAI 标准计费分组，且允许检测模型")
}

func admissionConflict(candidate *admissionCandidate, reason string) {
	candidate.Status, candidate.Reason = "conflict", reason
	candidate.Lease, candidate.LeaseUntil, candidate.NextCheckAt = "", nil, nil
}

func admissionNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
