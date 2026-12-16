package service

// UpdateStatus 不查询发布源，下载和安装时仍可快速读取进度。
type UpdateStatus struct {
	Version string `json:"version"`
	Operation string `json:"operation"`
	InProgress bool `json:"in_progress"`
	RestartRequired bool `json:"restart_required"`
}

func (s *UpdateService) GetUpdateStatus() UpdateStatus {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return UpdateStatus{Version: s.currentVersion, Operation: s.operation, InProgress: s.inProgress, RestartRequired: s.restartRequired}
}

func (s *UpdateService) beginOperation(operation string) error {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if s.restartRequired {
		return ErrSystemRestartRequired
	}
	if s.inProgress {
		return ErrSystemOperationBusy
	}
	s.operation, s.inProgress = operation, true
	return nil
}

func (s *UpdateService) finishOperation() {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.inProgress = false
}

func (s *UpdateService) requireRestart() {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.restartRequired = true
}
