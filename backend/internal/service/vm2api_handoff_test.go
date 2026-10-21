package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func vm2apiHandoffWork(repo *vm2apiMemoryRepo) *VM2APIWork {
	b := *repo.binding
	return &VM2APIWork{Binding: &b, Lease: VM2APILease{AccountID: b.AccountID, Generation: b.Generation, WorkerID: "worker"}}
}

func vm2apiTestJWT(t *testing.T, exp time.Time) string {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"exp": exp.Unix()})
	require.NoError(t, err)
	return "e30." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"
}

func TestVM2APICredentialDigestIgnoresAccountMetadata(t *testing.T) {
	a := &Account{Name: "first", Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "at", "refresh_token": "rt", "email": "a@example.com", "plan_type": "plus"}}
	digest := vm2apiCredentialDigest(a)
	a.Name = "renamed"
	a.Credentials["plan_type"] = "pro"
	a.Credentials["email"] = "b@example.com"
	require.Equal(t, digest, vm2apiCredentialDigest(a), "改名、改套餐等元数据不应触发重新交接")
	a.Credentials["refresh_token"] = "rt-2"
	require.NotEqual(t, digest, vm2apiCredentialDigest(a))
	a.Credentials["refresh_token"] = "rt"
	a.Type = AccountTypeSetupToken
	require.NotEqual(t, digest, vm2apiCredentialDigest(a))
}

func TestVM2APIPlanImport(t *testing.T) {
	now := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	expiry := now.Add(time.Hour)
	account := func(creds map[string]any) *Account {
		return &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: creds}
	}
	full := func() map[string]any {
		return map[string]any{"access_token": "at", "refresh_token": "rt", "expires_at": expiry.Format(time.RFC3339),
			"email": "user@example.com", "chatgpt_account_id": "acct"}
	}
	digest := "digest"
	attempted := func(at time.Time) *VM2APIAccountBinding {
		return &VM2APIAccountBinding{CredentialDigest: digest, ImportedDigest: vm2apiImportAttemptMarker(at, digest)}
	}
	fresh := &VM2APIAccountBinding{CredentialDigest: digest, ImportedDigest: "older"}
	vmWith := func(mutate func(*vm2apiVM)) vm2apiVM {
		vm := vm2apiVM{HasToken: true, HasRefresh: true, Email: "user@example.com", OrgUUID: "acct"}
		vm.ExpiresAt.at = expiry
		if mutate != nil {
			mutate(&vm)
		}
		return vm
	}
	cases := []struct {
		name    string
		binding *VM2APIAccountBinding
		vm      vm2apiVM
		creds   map[string]any
		want    vm2apiImportPlan
	}{
		{"首次推送，VM 尚无凭据", fresh, vm2apiVM{}, full(), vm2apiImportPush},
		{"刚推过、VM 还没写入：等待", attempted(now.Add(-time.Minute)), vm2apiVM{}, full(), vm2apiImportWait},
		{"推送超过等待窗口仍无凭据：重推", attempted(now.Add(-11 * time.Minute)), vm2apiVM{}, full(), vm2apiImportPush},
		{"远端已结束的尝试（5xx）：不等待", attempted(time.Unix(0, 0)), vm2apiVM{}, full(), vm2apiImportPush},
		{"推过且 VM 持有同一份：采纳", attempted(now.Add(-time.Minute)), vmWith(nil), full(), vm2apiImportAdopt},
		{"推过且 VM 已自行刷新：采纳", attempted(now.Add(-time.Minute)), vmWith(func(v *vm2apiVM) { v.ExpiresAt.at = expiry.Add(time.Hour) }), full(), vm2apiImportAdopt},
		{"推过但 VM 仍是旧登录：重推", attempted(now.Add(-time.Minute)), vmWith(func(v *vm2apiVM) { v.ExpiresAt.at = expiry.Add(-time.Hour) }), full(), vm2apiImportPush},
		{"推过、本地没有过期时间：采纳", attempted(now.Add(-time.Minute)), vmWith(nil), map[string]any{"access_token": "at", "refresh_token": "rt"}, vm2apiImportAdopt},
		{"标记属于另一份凭据：按首次处理", &VM2APIAccountBinding{CredentialDigest: digest, ImportedDigest: vm2apiImportAttemptMarker(now, "other")}, vmWith(nil), full(), vm2apiImportPush},
		{"重新授权，VM 更新：不覆盖", fresh, vmWith(func(v *vm2apiVM) { v.ExpiresAt.at = expiry.Add(time.Hour) }), full(), vm2apiImportAdopt},
		{"重新授权，VM 更旧：推送", fresh, vmWith(func(v *vm2apiVM) { v.ExpiresAt.at = expiry.Add(-time.Hour) }), full(), vm2apiImportPush},
		{"只有 access token 不能清掉 VM 的 RT", fresh, vmWith(func(v *vm2apiVM) { v.ExpiresAt.at = expiry.Add(-time.Hour) }), map[string]any{"access_token": "at", "expires_at": expiry.Format(time.RFC3339)}, vm2apiImportAdopt},
		{"VM 上是另一个账号：替换", fresh, vmWith(func(v *vm2apiVM) { v.Email = "other@example.com"; v.ExpiresAt.at = expiry.Add(time.Hour) }), full(), vm2apiImportPush},
		{"团队空间不同：替换", fresh, vmWith(func(v *vm2apiVM) { v.OrgUUID = "acct-2"; v.ExpiresAt.at = expiry.Add(time.Hour) }), full(), vm2apiImportPush},
		{"VM 刷新失败：替换", fresh, vmWith(func(v *vm2apiVM) {
			v.ExpiresAt.at = expiry.Add(time.Hour)
			v.RefreshError = json.RawMessage(`"invalid_grant"`)
		}), full(), vm2apiImportPush},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, vm2apiPlanImport(tc.binding, tc.vm, account(tc.creds), now))
		})
	}
}

func TestVM2APICredentialExpiryFormats(t *testing.T) {
	at := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC) // = 1792152000
	for _, raw := range []any{at.Format(time.RFC3339), "1792152000", float64(1792152000), "1792152000000"} {
		got := vm2apiCredentialExpiry(&Account{Credentials: map[string]any{"expires_at": raw}})
		require.True(t, got.Equal(at), "%v → %v", raw, got)
	}
	jwt := vm2apiTestJWT(t, at)
	require.True(t, vm2apiCredentialExpiry(&Account{Credentials: map[string]any{"access_token": jwt}}).Equal(at))
	require.True(t, vm2apiCredentialExpiry(&Account{Credentials: map[string]any{"access_token": "opaque"}}).IsZero())

	var flexible struct {
		A vm2apiFlexibleTime `json:"a"`
		B vm2apiFlexibleTime `json:"b"`
		C vm2apiFlexibleTime `json:"c"`
		D vm2apiFlexibleTime `json:"d"`
		N vm2apiFlexibleInt  `json:"n"`
		M vm2apiFlexibleInt  `json:"m"`
	}
	require.NoError(t, json.Unmarshal([]byte(`{"a":1792152000000,"b":"2026-10-16T12:00:00Z","c":null,"d":{"x":1},"n":"4","m":"bad"}`), &flexible))
	require.True(t, flexible.A.Time().Equal(time.UnixMilli(1792152000000)))
	require.True(t, flexible.B.Time().Equal(at))
	require.True(t, flexible.C.Time().IsZero())
	require.True(t, flexible.D.Time().IsZero(), "无法识别的格式按未知处理，不能让整份响应解析失败")
	require.Equal(t, vm2apiFlexibleInt{Value: 4, Known: true}, flexible.N)
	require.False(t, flexible.M.Known)
}

func TestVM2APISettledImport(t *testing.T) {
	digest := "d"
	epoch := vm2apiImportAttemptMarker(time.Unix(0, 0), digest)
	dial := &net.OpError{Op: "dial", Err: errors.New("refused")}
	cases := []struct {
		name    string
		err     error
		sent    bool
		want    string
		settled bool
	}{
		{"状态校验未通过、没发请求", ErrVM2APIChanged, false, "prev", true},
		{"本地排队取消", &vm2apiTransportError{Cause: context.DeadlineExceeded, Unsent: true}, true, "prev", true},
		{"连不上", &vm2apiTransportError{Cause: dial, Unsent: true}, true, "prev", true},
		{"响应丢失：结果未知", &vm2apiTransportError{Cause: errors.New("EOF")}, true, "", false},
		{"本地冷却", &vm2apiHTTPError{Status: http.StatusTooManyRequests, Code: vm2apiLocalCooldownCode}, true, "prev", true},
		{"远端限流", &vm2apiHTTPError{Status: http.StatusTooManyRequests}, true, "prev", true},
		{"远端拒绝", &vm2apiHTTPError{Status: http.StatusBadRequest}, true, "prev", true},
		{"远端 5xx：已结束但可能写了一半", &vm2apiHTTPError{Status: http.StatusBadGateway}, true, epoch, true},
		{"2xx 之后响应读坏", vm2apiFailure("import_credentials", "invalid_response", "x", false), true, epoch, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, settled := vm2apiSettledImport(tc.err, tc.sent, "prev", digest)
			require.Equal(t, tc.settled, settled)
			if settled {
				require.Equal(t, tc.want, got)
			}
		})
	}
}

func TestVM2APIImportResponseLostAfterApplyDoesNotReimport(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	remote.importFailure, remote.importApplies = -1, true
	err := s.processWork(context.Background(), work)
	require.Error(t, err)
	require.Equal(t, 1, remote.imported)
	require.True(t, strings.HasPrefix(repo.binding.ImportedDigest, vm2apiImportAttemptPrefix), "响应丢失时保留尝试标记")
	remote.importFailure = 0
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, 1, remote.imported, "VM 已经持有这份凭据，不能再推一次（可能已被 VM 刷新作废）")
	require.True(t, repo.completed)
	require.Equal(t, repo.binding.CredentialDigest, repo.binding.ImportedDigest)
}

func TestVM2APIImportLostBeforeApplyWaitsThenRetries(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	remote.importFailure = -1
	require.Error(t, s.processWork(context.Background(), work))
	require.Equal(t, 1, remote.imported)
	remote.importFailure = 0
	err := s.processWork(context.Background(), work)
	require.Error(t, err)
	d := vm2apiDescribeError(err)
	require.Equal(t, "import_pending", d.Code)
	require.True(t, d.Retryable)
	require.Equal(t, 1, remote.imported, "vm2api 可能还在后台导入，等待窗口内不并发重推")
	// 等待窗口过后 VM 仍没有凭据：说明上次没有生效，重新推送。
	stale := vm2apiImportAttemptMarker(time.Now().Add(-vm2apiImportSettleWindow-time.Minute), repo.binding.CredentialDigest)
	repo.binding.ImportedDigest, work.Binding.ImportedDigest = stale, stale
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, 2, remote.imported)
	require.True(t, repo.completed)
}

func TestVM2APIImportFailuresWithKnownOutcomeRetryImmediately(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusBadGateway} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			s, repo, remote, work := vm2apiFixture(t)
			remote.importFailure = status
			require.Error(t, s.processWork(context.Background(), work))
			require.Equal(t, 1, remote.imported)
			remote.importFailure = 0
			require.NoError(t, s.processWork(context.Background(), work))
			require.Equal(t, 2, remote.imported, "vm2api 已经给出结论、没有写入凭据，直接重推")
			require.True(t, repo.completed)
		})
	}
}

func TestVM2APIRenameDuringHandoffDoesNotReimport(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	remote.loseKeyReply = true
	require.Error(t, s.processWork(context.Background(), work))
	require.Equal(t, 1, remote.imported)
	require.Equal(t, repo.binding.CredentialDigest, repo.binding.ImportedDigest)
	repo.account.Name = "renamed before ready"
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, 1, remote.imported, "改名不改变令牌，不能重推")
	require.True(t, repo.completed)
}

func TestVM2APILegacyDigestMigratesWithoutReimport(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	raw, err := vm2apiExport(repo.account)
	require.NoError(t, err)
	legacy := vm2apiLegacyCredentialDigest(raw)
	digest := vm2apiCredentialDigest(repo.account)
	for _, b := range []*VM2APIAccountBinding{repo.binding, work.Binding} {
		b.CredentialDigest, b.ImportedDigest, b.HandoffCiphertext = legacy, legacy, "cipher:"+string(raw)
	}
	// 升级前已导入、尚未完成就绪的 VM。
	remote.vm = &vm2apiVM{ID: "slot", Platform: PlatformOpenAI, Status: "stopped", OwnerUserID: "tenant", HasToken: true}
	remote.proxyID = "px-auto"
	require.NoError(t, s.processWork(context.Background(), work))
	require.Zero(t, remote.imported)
	require.Equal(t, digest, repo.binding.CredentialDigest)
	require.Equal(t, digest, repo.binding.ImportedDigest)
	require.True(t, repo.completed)
}

func TestVM2APIImportBodyCarriesCodexIdentity(t *testing.T) {
	expiry := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	s, repo, remote, work := vm2apiFixture(t)
	repo.account.Credentials["email"] = "user@example.com"
	repo.account.Credentials["expires_at"] = expiry.Format(time.RFC3339)
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, "slot", remote.lastImport["vm_id"])
	require.Equal(t, "stable-id", remote.lastImport["chatgpt_account_id"])
	require.Equal(t, "user@example.com", remote.lastImport["email"])
	require.Equal(t, float64(expiry.UnixMilli()), remote.lastImport["expires_at"], "与 vm2api 刷新后写入的毫秒单位一致")

	s, repo, remote, work = vm2apiFixture(t)
	repo.account.Platform = PlatformAnthropic
	repo.account.Credentials["email"] = "user@example.com"
	require.NoError(t, s.processWork(context.Background(), work))
	require.ElementsMatch(t, []string{"vm_id", "sub2api"}, mapKeys(remote.lastImport), "Claude 导入从导出里读取身份，不额外加顶层字段")
}

func mapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	return keys
}

func TestVM2APICreateFailureReportsRemoteReason(t *testing.T) {
	cases := []struct {
		status    int
		code      string
		want      string
		retryable bool
	}{
		{http.StatusConflict, "proxy_unavailable", "proxy_unavailable", true},
		{http.StatusNotFound, "proxy_not_found", "proxy_unavailable", true},
		{http.StatusConflict, "kvm_unavailable", "connection_invalid", false},
		{http.StatusBadRequest, "invalid_create_schedule", "connection_invalid", false},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			s, repo, remote, work := vm2apiFixture(t)
			remote.createFailStatus, remote.createFailCode = tc.status, tc.code
			err := s.processWork(context.Background(), work)
			require.Error(t, err)
			d := vm2apiDescribeError(err)
			require.Equal(t, tc.want, d.Code)
			require.Equal(t, "create_vm", d.Stage)
			require.Equal(t, tc.retryable, d.Retryable)
			require.Zero(t, remote.created)
			require.Zero(t, remote.imported)
			require.False(t, repo.completed)
		})
	}
}

func TestVM2APIDuplicateIdentityBlocksSecondVM(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	repo.account.Credentials["email"] = "dup@example.com"
	require.NoError(t, s.prepareHandoff(context.Background(), work, repo.account))
	other := VM2APIAccountBinding{AccountID: 2, ConnectionID: "conn", VMID: "other", DesiredState: "ready", ObservedState: "ready",
		IdentityDigest: work.Binding.IdentityDigest}

	// 对方从未推送过凭据（例如自己也被拦下）：不能反过来卡住这个账号。
	repo.others = []VM2APIAccountBinding{other}
	s2, repo2, remote2, work2 := vm2apiFixture(t)
	repo2.account.Credentials["email"] = "dup@example.com"
	repo2.others = repo.others
	require.NoError(t, s2.processWork(context.Background(), work2))
	require.Equal(t, 1, remote2.created)

	other.ImportedDigest = "imported"
	repo.others = []VM2APIAccountBinding{other}
	err := s.processWork(context.Background(), work)
	require.Error(t, err)
	d := vm2apiDescribeError(err)
	require.Equal(t, "duplicate_account", d.Code)
	require.False(t, d.Retryable)
	require.Contains(t, d.Message, "#2")
	require.Zero(t, remote.created, "重复账号不能再建第二台 VM")

	other.DesiredState = "deleted"
	repo.others = []VM2APIAccountBinding{other}
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, 1, remote.created)
}

func TestVM2APIReadyCheckAlignsConcurrency(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, float64(2), remote.createRequest["max_concurrency"])
	require.NotNil(t, remote.key.MaxConcurrency)
	require.Equal(t, 2, *remote.key.MaxConcurrency)
	require.Empty(t, remote.vmPatches)

	repo.account.Concurrency = 5
	require.NoError(t, s.processWork(context.Background(), vm2apiHandoffWork(repo)))
	require.Equal(t, 5, remote.vmConcurrency)
	require.Equal(t, 5, *remote.key.MaxConcurrency)
	require.Len(t, remote.vmPatches, 1)
	require.Equal(t, 1, remote.keyConcurPatch)

	require.NoError(t, s.processWork(context.Background(), vm2apiHandoffWork(repo)))
	require.Len(t, remote.vmPatches, 1, "已一致时不再调用管理接口")
	require.Equal(t, 1, remote.keyConcurPatch)

	repo.account.Concurrency = 500
	require.NoError(t, s.processWork(context.Background(), vm2apiHandoffWork(repo)))
	require.Equal(t, 256, remote.vmConcurrency, "VM 槽位上限 256")
	require.Equal(t, 128, *remote.key.MaxConcurrency, "Key 上限 128")
}

func TestVM2APIEligibilityExcludesCredentialsVMCannotRefresh(t *testing.T) {
	base := func(creds map[string]any) *Account {
		return &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: creds}
	}
	require.True(t, VM2APIAccountEligible(base(map[string]any{"client_id": "app_EMoamEEZ73f0CkXaXp7hrann"})))
	require.False(t, VM2APIAccountEligible(base(map[string]any{"client_id": "app_fnr0pYvVwwFDocDumLG3H2Bp"})), "Excel OAuth")
	require.False(t, VM2APIAccountEligible(base(map[string]any{"auth_mode": OpenAIAuthModeAgentIdentity})), "Agent Identity")
	require.False(t, VM2APIAccountEligible(base(map[string]any{"auth_mode": "personalAccessToken"})), "PAT")
	require.False(t, VM2APIAccountEligible(base(map[string]any{"openai_auth_mode": "personal_access_token"})), "PAT（旧字段）")
	require.True(t, VM2APIAccountEligible(&Account{Platform: PlatformAnthropic, Type: AccountTypeSetupToken}))
	excel := base(map[string]any{"client_id": "app_fnr0pYvVwwFDocDumLG3H2Bp"})
	excel.Extra = map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API, VM2APIConnectionIDExtraKey: "conn"}
	require.Error(t, ValidateAccountExecutionPolicy(excel))
	require.True(t, vm2apiPlatformSupported(excel), "收紧前已在 VM 上的账号仍要受迟到刷新保护")
}

func TestDropVM2APILocalProxy(t *testing.T) {
	proxyID := int64(7)
	input := func(flag bool, mode string) *CreateAccountInput {
		return &CreateAccountInput{ProxyID: &proxyID, VM2APIIgnoreLocalProxy: flag, Extra: map[string]any{
			AccountExecutionModeExtraKey: mode, ProxyModeExtraKey: ProxyModeRandom, RandomProxyPoolIDsExtraKey: []any{1},
			ProxyRegionCountryExtraKey: "JP", "openai_request_timezone": "Asia/Tokyo",
		}}
	}
	vm := input(true, AccountExecutionModeVM2API)
	dropVM2APILocalProxy(vm)
	require.Nil(t, vm.ProxyID)
	require.Equal(t, map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API, "openai_request_timezone": "Asia/Tokyo"}, vm.Extra)

	explicit := input(false, AccountExecutionModeVM2API)
	dropVM2APILocalProxy(explicit)
	require.NotNil(t, explicit.ProxyID, "单个创建保持原样，由校验提示管理员")

	local := input(true, AccountExecutionModeLocal)
	dropVM2APILocalProxy(local)
	require.NotNil(t, local.ProxyID)
	require.Equal(t, ProxyModeRandom, local.Extra[ProxyModeExtraKey])
}

func TestVM2APICallTimeoutCoversSlowRemoteSteps(t *testing.T) {
	require.Equal(t, vm2apiLongCallTimeout, vm2apiCallTimeout(vm2apiRequestStage(http.MethodPost, "/api/panel/vms/import")))
	require.Equal(t, vm2apiLongCallTimeout, vm2apiCallTimeout(vm2apiRequestStage(http.MethodPost, "/api/panel/vms/slot/start")))
	require.Equal(t, vm2apiMediumCallTimeout, vm2apiCallTimeout(vm2apiRequestStage(http.MethodPost, "/api/panel/vms/create")))
	require.Equal(t, vm2apiShortCallTimeout, vm2apiCallTimeout(vm2apiRequestStage(http.MethodGet, "/api/panel/vms/slot")))
	require.Equal(t, "set_schedule", vm2apiRequestStage(http.MethodPatch, "/api/panel/vms/slot"))
	require.Greater(t, vm2apiJobTimeout, vm2apiLongCallTimeout)
	require.Greater(t, vm2apiWorkLease, vm2apiJobTimeout, "任务还在运行时租约不能先过期")
}
