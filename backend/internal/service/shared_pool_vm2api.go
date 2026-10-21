package service

import "context"

type VM2APIAccountStatus struct {
	VMID          string           `json:"vm_id"`
	DesiredState  string           `json:"desired_state"`
	ObservedState string           `json:"observed_state"`
	LastError     string           `json:"last_error"`
	SyncStatus    string           `json:"sync_status,omitempty"`
	SyncError     *VM2APISyncError `json:"sync_error,omitempty"`
}

func (s *SharedPoolService) sharedVM2APIStatus(ctx context.Context, a *Account, view *SharedPoolAccountView) error {
	if !a.IsVM2APIExecution() {
		return nil
	}
	view.VM2API = &VM2APIAccountStatus{ObservedState: "pending"}
	runtime := s.vm2apiRuntime()
	if runtime != nil && runtime.repo != nil {
		binding, err := runtime.repo.GetBinding(ctx, a.ID)
		if err != nil {
			return err
		}
		if binding != nil {
			syncStatus, diagnostic, message := binding.syncStatus()
			view.VM2API = &VM2APIAccountStatus{VMID: binding.VMID, DesiredState: binding.DesiredState,
				ObservedState: binding.ObservedState, LastError: message, SyncStatus: syncStatus, SyncError: diagnostic}
		}
	}
	view.VM2APIState, view.VM2APIVMID = view.VM2API.ObservedState, view.VM2API.VMID
	return nil
}

func (s *SharedPoolService) vm2apiRuntime() *VM2APIService {
	if s != nil {
		if admin, ok := s.admin.(*adminServiceImpl); ok {
			return admin.settingService.VM2APIService()
		}
	}
	return nil
}

type VM2APIConnectionChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *SharedPoolService) VM2APIConnections(ctx context.Context) ([]VM2APIConnectionChoice, error) {
	out := []VM2APIConnectionChoice{}
	runtime := s.vm2apiRuntime()
	if runtime == nil {
		return out, nil
	}
	enabled, err := runtime.FeatureEnabled(ctx)
	if err != nil || !enabled {
		return out, err
	}
	connections, err := runtime.ListConnections(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range connections {
		if c.Enabled {
			out = append(out, VM2APIConnectionChoice{ID: c.ID, Name: c.Name})
		}
	}
	return out, nil
}
