package repository

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 分组首次出现时继承代表账号的有效 episode，避免升级重发低余额告警。
// 仅原凭证与阈值均一致时继承；凭证轮换或规则变化仍建立新的判断基线。
func adoptAccountOpsLegacyEpisode(ctx context.Context, tx *sql.Tx, e service.AccountOpsEvent, groupID string) error {
	legacyID := "account:" + strconv.FormatInt(e.AccountID, 10)
	if legacyID == groupID || e.LegacyIdentity == "" || e.LegacyCriteria == "" {
		return nil
	}
	var episode string
	err := tx.QueryRowContext(ctx, `SELECT episode_id FROM account_ops_threshold_monitors
 WHERE group_id=$1 AND kind=$2 AND identity=$3 AND (criteria=$4 OR criteria='')
 FOR UPDATE`, legacyID, e.Kind, e.LegacyIdentity, e.LegacyCriteria).Scan(&episode)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE account_ops_threshold_monitors target
 SET episode_id=source.episode_id,adverse=source.adverse,eligible=source.eligible,
 healthy_since=source.healthy_since,checked_at=source.checked_at
 FROM account_ops_threshold_monitors source
 WHERE target.group_id=$1 AND source.group_id=$2 AND target.kind=$3 AND source.kind=$3`,
		groupID, legacyID, e.Kind); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE account_ops_threshold_events
 SET group_id=$1,group_name=$2,identity=$3,criteria=$4 WHERE group_id=$5 AND kind=$6 AND episode_id=$7`,
		groupID, e.GroupName, e.Identity, e.Criteria, legacyID, e.Kind, episode); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE account_ops_threshold_monitors SET eligible=FALSE,criteria='invalid'
 WHERE group_id=$1 AND kind=$2`, legacyID, e.Kind)
	return err
}
