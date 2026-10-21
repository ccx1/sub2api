package service

import "context"

type monitorV3RouteStep struct{ account *Account }
type monitorV3RouterFake struct {
	steps    []monitorV3RouteStep
	released []int64
	calls    int
}

func (r *monitorV3RouterFake) route(_ context.Context, _ *Group, model string, excluded map[int64]struct{}) (*channelMonitorV3ProbeRoute, error) {
	r.calls++
	for _, step := range r.steps {
		if _, skip := excluded[step.account.ID]; skip {
			continue
		}
		return &channelMonitorV3ProbeRoute{account: step.account, model: model, release: func() { r.released = append(r.released, step.account.ID) }}, nil
	}
	return nil, ErrNoAvailableAccounts
}
func monitorV3Account(id int64, name string) *Account {
	return &Account{ID: id, Name: name, Platform: PlatformOpenAI, Status: StatusActive}
}
