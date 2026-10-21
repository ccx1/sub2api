package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// 凭据交给 VM 之后，refresh token 由 VM 自己刷新轮换，sub2api 手里的副本随时可能已经作废。
// 这里的规则只有一个目的：同一份凭据只推一次，并且绝不用更旧的凭据覆盖 VM 里更新的登录。

// vm2apiSecretCredentialKeys 是交接时真正需要推给 VM 的令牌字段；摘要只看这些，改名、改备注不触发重推。
var vm2apiSecretCredentialKeys = []string{"access_token", "refresh_token", "id_token", "api_key", "session_key", "sessionKey"}

const (
	// 导入请求的结果可能丢失（超时、网关 504），但 vm2api 仍在后台完成导入；
	// 这段时间内 VM 还没有凭据时先等待，不并发再推一份。
	vm2apiImportSettleWindow = vm2apiLongCallTimeout
	// 两边时钟、令牌签发时间的允许误差。
	vm2apiExpirySkew = 2 * time.Minute
	// imported_digest 里记录“已经尝试推送过这份凭据”，格式 attempt:<unix 秒>:<凭据摘要>，免迁移。
	vm2apiImportAttemptPrefix = "attempt:"
)

func vm2apiCredentialDigest(a *Account) string {
	tokens := map[string]string{}
	for _, key := range vm2apiSecretCredentialKeys {
		if value := strings.TrimSpace(a.GetCredential(key)); value != "" {
			tokens[key] = value
		}
	}
	raw, _ := json.Marshal(map[string]any{"platform": a.Platform, "type": a.Type, "tokens": tokens})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// 升级前的摘要覆盖整个导出（含账号名），只用于识别旧绑定，避免算法切换时把同一份令牌再推一次。
func vm2apiLegacyCredentialDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func vm2apiImportAttemptMarker(at time.Time, digest string) string {
	return vm2apiImportAttemptPrefix + strconv.FormatInt(at.Unix(), 10) + ":" + digest
}

// vm2apiImportAttempt 报告绑定上是否记录了对当前凭据摘要的推送尝试，以及尝试时间。
func vm2apiImportAttempt(b *VM2APIAccountBinding) (time.Time, bool) {
	rest, ok := strings.CutPrefix(b.ImportedDigest, vm2apiImportAttemptPrefix)
	if !ok {
		return time.Time{}, false
	}
	unix, digest, ok := strings.Cut(rest, ":")
	if !ok || digest != b.CredentialDigest || digest == "" {
		return time.Time{}, false
	}
	seconds, err := strconv.ParseInt(unix, 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(seconds, 0), true
}

type vm2apiImportPlan int

const (
	vm2apiImportPush vm2apiImportPlan = iota
	vm2apiImportAdopt
	vm2apiImportWait
)

// vm2apiPlanImport 决定是否把本地凭据推给 VM。
//   - VM 还没有凭据：直接推；但刚推过、结果未知时先等 vm2api 完成，避免两次导入交错。
//   - VM 持有的是另一个上游账号，或它的凭据已经刷新失败：用本地凭据替换。
//   - 已经推过这份凭据且 VM 不比它旧：说明上次已生效（之后 VM 可能已自行刷新），采纳而不重推。
//   - 第一次推这份凭据（重新授权、会话导入）：VM 持有同一账号且更新，或本地缺少 VM 已有的 refresh token 时，不覆盖。
func vm2apiPlanImport(b *VM2APIAccountBinding, vm vm2apiVM, a *Account, now time.Time) vm2apiImportPlan {
	attemptAt, attempted := vm2apiImportAttempt(b)
	if !vm.HasToken {
		if attempted && now.Sub(attemptAt) < vm2apiImportSettleWindow {
			return vm2apiImportWait
		}
		return vm2apiImportPush
	}
	if vm2apiIdentityConflict(vm, a) || vm.refreshFailed() {
		return vm2apiImportPush
	}
	ours, theirs := vm2apiCredentialExpiry(a), vm.ExpiresAt.Time()
	if attempted {
		switch {
		case ours.IsZero():
			// 本地凭据没有过期时间，无法比较新旧；已经推过就不再重推。
			return vm2apiImportAdopt
		case theirs.IsZero(), theirs.Before(ours.Add(-vm2apiExpirySkew)):
			// 导入会带上过期时间；VM 没有或仍是更旧的，说明上次没有生效。
			return vm2apiImportPush
		default:
			return vm2apiImportAdopt
		}
	}
	if !ours.IsZero() && !theirs.IsZero() && theirs.After(ours.Add(vm2apiExpirySkew)) {
		return vm2apiImportAdopt
	}
	if a.Type == AccountTypeOAuth && vm.HasRefresh && strings.TrimSpace(a.GetCredential("refresh_token")) == "" {
		return vm2apiImportAdopt
	}
	return vm2apiImportPush
}

// vm2apiIdentityConflict 只在两边都有值且不相同时判定为不同账号；缺失的字段不作结论。
func vm2apiIdentityConflict(vm vm2apiVM, a *Account) bool {
	differs := func(remote, local string) bool {
		remote, local = strings.TrimSpace(remote), strings.TrimSpace(local)
		return remote != "" && local != "" && !strings.EqualFold(remote, local)
	}
	email := a.GetCredential("email")
	if email == "" {
		email = a.GetCredential("email_address")
	}
	if differs(vm.Email, email) {
		return true
	}
	if a.Platform == PlatformOpenAI {
		// vm2api 把 Codex 槽的 chatgpt_account_id 放在 org_uuid 字段里展示。
		return differs(vm.OrgUUID, vm2apiOpenAIAccountID(a))
	}
	return differs(vm.AccountUUID, a.GetCredential("account_uuid")) || differs(vm.OrgUUID, a.GetCredential("org_uuid"))
}

func vm2apiOpenAIAccountID(a *Account) string {
	if id := strings.TrimSpace(a.GetCredential("chatgpt_account_id")); id != "" {
		return id
	}
	for _, key := range []string{"access_token", "id_token"} {
		if claims := sharedOpenAIPlanClaims(a.GetCredential(key)); claims != nil && strings.TrimSpace(claims.ChatGPTAccountID) != "" {
			return strings.TrimSpace(claims.ChatGPTAccountID)
		}
	}
	return ""
}

// vm2apiCredentialExpiry 读取本地 access token 的过期时间；字段缺失时回退到 JWT 的 exp。
func vm2apiCredentialExpiry(a *Account) time.Time {
	if raw := strings.TrimSpace(a.GetCredential("expires_at")); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			return t
		}
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			return vm2apiEpochTime(n)
		}
	}
	return vm2apiJWTExpiry(a.GetCredential("access_token"))
}

func vm2apiEpochTime(n int64) time.Time {
	if n > 100_000_000_000 {
		return time.UnixMilli(n)
	}
	return time.Unix(n, 0)
}

func vm2apiJWTExpiry(token string) time.Time {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 || len(token) > 32768 {
		return time.Time{}
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return time.Time{}
	}
	var claims struct {
		Exp json.Number `json:"exp"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return time.Time{}
	}
	exp, err := claims.Exp.Int64()
	if err != nil || exp <= 0 {
		return time.Time{}
	}
	return time.Unix(exp, 0)
}

// vm2apiImportBody 组装 /vms/import 请求。vm2api 的 Codex 导入只在请求顶层读取账号 ID、邮箱和过期时间，
// 嵌套在 sub2api 导出里的这些字段会被忽略，所以 OpenAI 账号要在顶层再带一份。
func vm2apiImportBody(vmID string, a *Account, export json.RawMessage) map[string]any {
	body := map[string]any{"vm_id": vmID, "sub2api": export}
	if a.Platform != PlatformOpenAI {
		return body
	}
	if id := vm2apiOpenAIAccountID(a); id != "" {
		body["chatgpt_account_id"] = id
	}
	if email := strings.TrimSpace(a.GetCredential("email")); email != "" {
		body["email"] = email
	}
	if expiry := vm2apiCredentialExpiry(a); !expiry.IsZero() {
		// 与 vm2api 刷新后写入 codex-credentials.json 的单位一致（毫秒）。
		body["expires_at"] = expiry.UnixMilli()
	}
	return body
}

// importCredentials 按 vm2apiPlanImport 的结论推送或采纳凭据。
func (s *VM2APIService) importCredentials(ctx context.Context, w *VM2APIWork, a *Account, vm *vm2apiVMReply, client *vm2apiClient) error {
	switch vm2apiPlanImport(w.Binding, vm.VM, a, time.Now()) {
	case vm2apiImportAdopt:
		w.Binding.ImportedDigest = w.Binding.CredentialDigest
		return s.repo.SaveBinding(ctx, w.Lease, w.Binding)
	case vm2apiImportWait:
		return vm2apiFailure("import_credentials", "import_pending", "VM 正在导入账号凭据，等待 vm2api 完成后继续", true)
	}
	plain, err := s.encryptor.Decrypt(w.Binding.HandoffCiphertext)
	if err != nil || plain == "" {
		return vm2apiFailure("import_credentials", "credentials_invalid", "VM 导入凭证解密失败", false)
	}
	previous := w.Binding.ImportedDigest
	// 先记下“正在推这份凭据”，响应丢失时下一轮据此判断是否已经生效。
	w.Binding.ImportedDigest = vm2apiImportAttemptMarker(time.Now(), w.Binding.CredentialDigest)
	if err = s.repo.SaveBinding(ctx, w.Lease, w.Binding); err != nil {
		return err
	}
	body := vm2apiImportBody(w.Binding.VMID, a, json.RawMessage(plain))
	sent := false
	err = s.mutate(ctx, w, func(ctx context.Context) error {
		sent = true
		return client.call(ctx, http.MethodPost, "/vms/import", body, nil)
	})
	if err == nil {
		w.Binding.ImportedDigest = w.Binding.CredentialDigest
		return s.repo.SaveBinding(ctx, w.Lease, w.Binding)
	}
	if marker, settled := vm2apiSettledImport(err, sent, previous, w.Binding.CredentialDigest); settled {
		w.Binding.ImportedDigest = marker
		// 保存失败只会让下一轮多等一会儿，报告导入本身的错误更有用。
		_ = s.repo.SaveBinding(ctx, w.Lease, w.Binding)
	}
	return err
}

// vm2apiSettledImport 判断失败的导入请求是否已有结论，并给出应写回的 imported_digest。
//   - 请求没有发出（校验未过、本地排队、连不上）或 vm2api 明确拒绝（4xx）：导入没有生效，恢复原值，下一轮直接重推。
//   - vm2api 返回 5xx：请求已经结束，但可能写了一半（例如凭据已写入、启动失败）；记为“推过但已结束”，
//     下一轮 VM 没有凭据就立即重推，有凭据就按新旧判断，不再等待。
//   - 超时、连接中断：vm2api 可能还在后台导入，保留带时间的标记，等待它完成（见 vm2apiPlanImport）。
func vm2apiSettledImport(err error, sent bool, previous, digest string) (string, bool) {
	if !sent {
		return previous, true
	}
	var transport *vm2apiTransportError
	if errors.As(err, &transport) {
		return previous, transport.Unsent
	}
	var remote *vm2apiHTTPError
	if errors.As(err, &remote) {
		if remote.Code == vm2apiLocalCooldownCode || remote.Code == vm2apiLocalPacingCode || remote.Status < http.StatusInternalServerError {
			return previous, true
		}
	}
	return vm2apiImportAttemptMarker(time.Unix(0, 0), digest), true
}

// vm2apiIdentityKeyed 只在有用户级标识时才做重复判断：团队空间的 chatgpt_account_id 是多人共用的。
func vm2apiIdentityKeyed(a *Account) bool {
	for _, key := range []string{"account_uuid", "chatgpt_user_id", "email", "email_address"} {
		if strings.TrimSpace(a.GetCredential(key)) != "" {
			return true
		}
	}
	return false
}

// rejectDuplicateIdentity 拦住第二个托管同一上游账号的绑定：两台 VM 各自刷新同一个 RT 会互相把对方顶掉。
// 只拦后来者——对方必须已经推送过凭据，被拦下、从未导入的重复账号不会反过来卡住原账号。
func (s *VM2APIService) rejectDuplicateIdentity(ctx context.Context, w *VM2APIWork, a *Account) error {
	if w.Binding.IdentityDigest == "" || !vm2apiIdentityKeyed(a) {
		return nil
	}
	bindings, err := s.repo.ListAccountBindings(ctx)
	if err != nil {
		return err
	}
	for _, other := range bindings {
		if other.AccountID == w.Binding.AccountID || other.IdentityDigest != w.Binding.IdentityDigest || other.ImportedDigest == "" {
			continue
		}
		if other.DesiredState == "deleted" || other.ObservedState == "deleted" {
			continue
		}
		return vm2apiFailure("import_credentials", "duplicate_account",
			fmt.Sprintf("同一上游账号已由账号 #%d 的 VM 托管，两台 VM 会互相顶掉登录；请删除其中一个账号", other.AccountID), false)
	}
	return nil
}
