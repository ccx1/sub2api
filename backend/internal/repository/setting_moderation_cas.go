package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/ent/setting"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 遵循分组后配置的既有锁顺序，拒绝覆盖别的实例已经提交的配置。
func (r *settingRepository) CompareAndSetContentModerationConfig(ctx context.Context, value, previous string, groupIDs []int64) error {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	client := tx.Client()
	if err := lockLiveGroups(ctx, client, groupIDs); err != nil {
		return err
	}
	if previous == "" {
		if err := client.Setting.Create().SetKey(service.SettingKeyContentModerationConfig).SetValue("").OnConflictColumns(setting.FieldKey).Ignore().Exec(ctx); err != nil {
			return err
		}
	}
	count, err := client.Setting.Update().Where(setting.KeyEQ(service.SettingKeyContentModerationConfig), setting.ValueEQ(previous)).SetValue(value).SetUpdatedAt(time.Now()).Save(ctx)
	if err != nil {
		return err
	}
	if count != 1 {
		return service.ErrContentModerationConfigConflict
	}
	return tx.Commit()
}
