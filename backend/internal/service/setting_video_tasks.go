package service

import "context"

// IsVideoTasksEnabled 仅控制用户视频任务面板，不影响视频生成与历史采集。
func (s *SettingService) IsVideoTasksEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return false
	}
	value, err := s.settingRepo.GetValue(ctx, SettingKeyVideoTasksEnabled)
	return err == nil && value == "true"
}
