package service

import (
	"context"
	"errors"
	"time"
)

var (
	ErrVM2APINotReady = errors.New("VM 托管账号尚未就绪")
	ErrVM2APIChanged  = errors.New("VM 托管账号状态已变更，请重试")
)

type VM2APIConnection struct {
	ID                      string `json:"id"`
	Name                    string `json:"name"`
	BaseURL                 string `json:"base_url"`
	ManagementKey           string `json:"management_key,omitempty"`
	ManagementKeySet        bool   `json:"management_key_set"`
	ManagementKeyCiphertext string `json:"-"`
	TenantUserID            string `json:"tenant_user_id"`
	RuntimeType             string `json:"runtime_type"`
	ProxyID                 string `json:"proxy_id"`
	Enabled                 bool   `json:"enabled"`
}

type VM2APIAccountBinding struct {
	AccountID         int64      `json:"account_id"`
	ConnectionID      string     `json:"connection_id"`
	VMID              string     `json:"vm_id"`
	KeyID             string     `json:"key_id"`
	KeyCiphertext     string     `json:"-"`
	HandoffCiphertext string     `json:"-"`
	CredentialDigest  string     `json:"-"`
	ImportedDigest    string     `json:"-"`
	IdentityDigest    string     `json:"-"`
	DesiredState      string     `json:"desired_state"`
	ObservedState     string     `json:"observed_state"`
	Generation        int64      `json:"generation"`
	LastError         string     `json:"last_error"`
	LastSyncAt        *time.Time `json:"last_sync_at"`
	Attempts          int        `json:"attempts"`
}

type VM2APILease struct {
	AccountID, Generation int64
	WorkerID              string
}
type VM2APIAccountState struct {
	Account *Account
	Deleted bool
}
type VM2APIWork struct {
	Binding *VM2APIAccountBinding
	Lease   VM2APILease
}
type VM2APIResolvedAccount struct{ BaseURL, APIKey, VMID string }

type VM2APIRepository interface {
	ListConnections(context.Context) ([]VM2APIConnection, error)
	GetConnection(context.Context, string) (*VM2APIConnection, error)
	SaveConnection(context.Context, *VM2APIConnection) error
	ListAccountBindings(context.Context) ([]VM2APIAccountBinding, error)
	GetBinding(context.Context, int64) (*VM2APIAccountBinding, error)
	DiscoverAccounts(context.Context) error
	ClaimWork(context.Context, string, time.Duration) (*VM2APIWork, error)
	CurrentAccount(context.Context, int64) (*VM2APIAccountState, error)
	SaveBinding(context.Context, VM2APILease, *VM2APIAccountBinding) error
	CompleteReady(context.Context, VM2APILease, *VM2APIAccountBinding) error
	FinishWork(context.Context, VM2APILease, time.Duration, string) error
	ReconcileAccount(context.Context, int64) error
}

func VM2APIDesiredState(state *VM2APIAccountState) string {
	if state == nil || state.Deleted || state.Account == nil || !state.Account.IsVM2APIExecution() {
		return "deleted"
	}
	a := state.Account
	if a.Status != StatusActive || !a.Schedulable || !SharedPoolSharingAllowed(a) {
		return "stopped"
	}
	return "ready"
}

// 连接停用同样是远端停止指令，不能仅在请求入口拒绝本地调度。
func VM2APIEffectiveDesiredState(state *VM2APIAccountState, connection *VM2APIConnection) string {
	desired := VM2APIDesiredState(state)
	if desired == "ready" && (connection == nil || !connection.Enabled) {
		return "stopped"
	}
	return desired
}
