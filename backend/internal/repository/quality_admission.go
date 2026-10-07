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

func lockAdmissionRules(ctx context.Context, tx *sql.Tx) error {
	var id int
	return tx.QueryRowContext(ctx, `SELECT id FROM quality_admission_policy WHERE id=1 FOR UPDATE`).Scan(&id)
}

func readAdmissionRules(ctx context.Context, exec sqlExecutor, suffix string, args ...any) ([]service.QualityAdmissionPolicy, error) {
	rows, err := exec.QueryContext(ctx, `SELECT id,config FROM quality_admission_rules WHERE deleted_at IS NULL `+suffix, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []service.QualityAdmissionPolicy{}
	for rows.Next() {
		policy := service.DefaultQualityAdmissionPolicy()
		var id int64
		var raw []byte
		if err = rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &policy); err != nil {
			return nil, err
		}
		policy.ID = id
		items = append(items, policy)
	}
	return items, rows.Err()
}

func readAdmissionRule(ctx context.Context, exec sqlExecutor, id int64) (*service.QualityAdmissionPolicy, error) {
	items, err := readAdmissionRules(ctx, exec, `AND id=$1`, id)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, infraerrors.NotFound("QUALITY_ADMISSION_NOT_FOUND", "筛选规则不存在")
	}
	return &items[0], nil
}

func (r *qualityAdmissionRepository) ListRules(ctx context.Context) ([]service.QualityAdmissionPolicy, error) {
	return readAdmissionRules(ctx, r.db, `ORDER BY id`)
}

func (r *qualityAdmissionRepository) GetRule(ctx context.Context, id int64) (*service.QualityAdmissionPolicy, error) {
	return readAdmissionRule(ctx, r.db, id)
}

func (r *qualityAdmissionRepository) GetPolicy(ctx context.Context) (*service.QualityAdmissionPolicy, error) {
	return r.GetRule(ctx, 1)
}

func (r *qualityAdmissionRepository) SavePolicy(ctx context.Context, input *service.QualityAdmissionPolicy) (*service.QualityAdmissionPolicy, error) {
	if input == nil {
		return nil, infraerrors.BadRequest("QUALITY_ADMISSION_INVALID", "缺少筛选规则")
	}
	policy := *input
	policy.ID = 1
	return r.SaveRule(ctx, &policy)
}

func (r *qualityAdmissionRepository) SaveRule(ctx context.Context, input *service.QualityAdmissionPolicy) (*service.QualityAdmissionPolicy, error) {
	if input == nil {
		return nil, infraerrors.BadRequest("QUALITY_ADMISSION_INVALID", "缺少筛选规则")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = lockAdmissionRules(ctx, tx); err != nil {
		return nil, err
	}
	previous := service.DefaultQualityAdmissionPolicy()
	policy := *input
	if policy.ID > 0 {
		old, err := readAdmissionRule(ctx, tx, policy.ID)
		if err != nil {
			return nil, err
		}
		previous = *old
	}
	if policy.Revision != previous.Revision {
		return nil, infraerrors.Conflict("QUALITY_ADMISSION_REVISION", "规则已被修改，请刷新后重试")
	}
	if err = validateAdmissionRule(ctx, tx, &policy, &previous); err != nil {
		return nil, err
	}
	if policy.ID == 0 {
		if err = tx.QueryRowContext(ctx, `INSERT INTO quality_admission_rules DEFAULT VALUES RETURNING id`).Scan(&policy.ID); err != nil {
			return nil, err
		}
	}
	policy.Revision, policy.Generation, policy.ActivatedAt = previous.Revision+1, previous.Generation, previous.ActivatedAt
	if policy.Enabled && policy.ActivatedAt == nil {
		now := time.Now().UTC()
		policy.ActivatedAt = &now
	}
	if err = resetAdmissionPolicy(ctx, tx, &previous, &policy); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE quality_admission_rules SET config=$2::jsonb,updated_at=NOW() WHERE id=$1`, policy.ID, string(raw)); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &policy, nil
}

func admissionInvalidGroup() error {
	return infraerrors.BadRequest("QUALITY_ADMISSION_GROUP", "分组必须是可用的 OpenAI 标准计费分组，且允许检测模型")
}

func admissionConflict(candidate *admissionCandidate, reason string) {
	candidate.Status, candidate.Reason = "conflict", reason
	candidate.Lease, candidate.LeaseUntil, candidate.NextCheckAt = "", nil, nil
	candidate.Membership.RoutingPending = false
}

func admissionNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
