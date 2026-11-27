package service

import (
	"crypto/sha256"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

func codexTicketLeaf(ticket *openAICodexTicket) *openAICodexTicket {
	if ticket == nil {
		return nil
	}
	copy := *ticket
	copy.Astra = cloneAstraTicketMaterial(ticket.Astra)
	// 发送投影不进入库存或候选；原票仍按完整凭据复验。
	copy.CookieMode, copy.CookiePolicyVerified, copy.CookiePolicyProofKey = "", false, ""
	copy.CookieSessionKeys = append([]string(nil), ticket.CookieSessionKeys...)
	copy.Cookies = nil
	for _, cookie := range ticket.Cookies {
		if cookie != nil {
			value := *cookie
			copy.Cookies = append(copy.Cookies, &value)
		}
	}
	copy.Standby = nil
	copy.Reserve = nil
	copy.RouteRotation = nil
	return &copy
}

func cloneCodexTicketInventory(ticket *openAICodexTicket) *openAICodexTicket {
	copy := codexTicketLeaf(ticket)
	if copy != nil {
		copy.RouteRotation = cloneCodexTicketRouteRotation(ticket.RouteRotation)
		copy.Standby = codexTicketLeaf(ticket.Standby)
		for _, reserve := range ticket.Reserve {
			copy.Reserve = append(copy.Reserve, codexTicketLeaf(reserve))
		}
	}
	return copy
}

func cloneCodexTicketRouteRotation(state *codexTicketRouteRotation) *codexTicketRouteRotation {
	if state == nil {
		return nil
	}
	copy := *state
	if state.Cooldowns != nil {
		copy.Cooldowns = make(map[string]time.Time, len(state.Cooldowns))
		for id, until := range state.Cooldowns {
			copy.Cooldowns[id] = until
		}
	}
	return &copy
}

func codexTicketRouteRotationActive(inventory *openAICodexTicket) (string, string) {
	if inventory == nil || inventory.RouteRotation == nil {
		return "", ""
	}
	return inventory.RouteRotation.ActiveLineageID, inventory.RouteRotation.ActiveHost
}

func codexTicketRouteRotationCooldownUntil(inventory, ticket *openAICodexTicket, now time.Time) time.Time {
	if inventory == nil || inventory.RouteRotation == nil || ticket == nil {
		return time.Time{}
	}
	until := inventory.RouteRotation.Cooldowns[codexTicketConsumptionID(ticket)]
	if until.After(now) {
		return until
	}
	return time.Time{}
}

func codexTicketRouteRotationCool(inventory, ticket *openAICodexTicket, until time.Time) bool {
	if inventory == nil || ticket == nil || !until.After(time.Now()) {
		return false
	}
	id := codexTicketConsumptionID(ticket)
	if id == "" {
		return false
	}
	if inventory.RouteRotation == nil {
		inventory.RouteRotation = &codexTicketRouteRotation{}
	}
	state := inventory.RouteRotation
	if !until.After(state.Cooldowns[id]) {
		return false
	}
	if state.Cooldowns == nil {
		state.Cooldowns = make(map[string]time.Time)
	}
	state.Cooldowns[id] = until
	advanceCodexTicketRouteRotationTime(state)
	return true
}

func codexTicketRouteRotationSetActive(inventory, ticket *openAICodexTicket, host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if inventory == nil || ticket == nil || host == "" {
		return false
	}
	id := codexTicketConsumptionID(ticket)
	if id == "" {
		return false
	}
	if inventory.RouteRotation == nil {
		inventory.RouteRotation = &codexTicketRouteRotation{}
	}
	state := inventory.RouteRotation
	if state.ActiveLineageID == id && state.ActiveHost == host {
		return false
	}
	state.ActiveLineageID, state.ActiveHost = id, host
	delete(state.Cooldowns, id)
	advanceCodexTicketRouteRotationTime(state)
	return true
}

func advanceCodexTicketRouteRotationTime(state *codexTicketRouteRotation) {
	now := time.Now().UTC()
	if !now.After(state.UpdatedAt) {
		now = state.UpdatedAt.Add(time.Nanosecond)
	}
	state.UpdatedAt = now
}

// lineageCapturedAt 返回凭据谱系的稳定采集时间：软复验刷新 CapturedAt 时，
// OriginCapturedAt 仍指向首次采集时间。旧数据没有该字段时回退到 CapturedAt。
func (t *openAICodexTicket) lineageCapturedAt() time.Time {
	if t == nil {
		return time.Time{}
	}
	if !t.OriginCapturedAt.IsZero() {
		return t.OriginCapturedAt
	}
	return t.CapturedAt
}

// sameCodexTicketLineage 判断两张票是否属于同一条凭据谱系。用于质量检测与路由
// 状态：它们只关心“同一把票是否仍在服务”，而不应被每约 20s 一次的 Cookie 软复验
// （会改变 credentialIdentity 与 CapturedAt）重置。
func sameCodexTicketLineage(a, b *openAICodexTicket) bool {
	if a == nil || b == nil {
		return false
	}
	if a.AccountID != b.AccountID || a.Model != b.Model || a.SessionID != b.SessionID ||
		a.Egress != b.Egress || a.CredentialMode != b.CredentialMode {
		return false
	}
	origin := a.lineageCapturedAt()
	return !origin.IsZero() && origin.Equal(b.lineageCapturedAt())
}

func sameCodexTicket(a, b *openAICodexTicket) bool {
	return a != nil && b != nil && a.credentialIdentity() == b.credentialIdentity() && a.CapturedAt.Equal(b.CapturedAt)
}

func codexTicketSlots(inventory *openAICodexTicket) []*openAICodexTicket {
	if inventory == nil {
		return nil
	}
	slots := []*openAICodexTicket{inventory}
	if inventory.Standby != nil {
		slots = append(slots, inventory.Standby)
	}
	for _, ticket := range inventory.Reserve {
		if ticket != nil {
			slots = append(slots, ticket)
		}
	}
	return slots
}

func codexTicketInventoryContains(inventory, ticket *openAICodexTicket) bool {
	for _, slot := range codexTicketSlots(inventory) {
		if sameCodexTicket(slot, ticket) {
			return true
		}
	}
	return false
}

func codexTicketInventoryTime(inventory *openAICodexTicket) time.Time {
	var latest time.Time
	for _, slot := range codexTicketSlots(inventory) {
		if slot != nil && slot.CapturedAt.After(latest) {
			latest = slot.CapturedAt
		}
	}
	return latest
}

// 只返回实际发送的叶票，receipt 不能携带之后可能变化的库存关系。
func selectOpenAICodexTicket(inventory *openAICodexTicket, account *Account, cfg config.OpenAICodexTicketConfig, now time.Time) *openAICodexTicket {
	for _, slot := range codexTicketUsageCandidates(inventory, account, cfg, now) {
		selected := codexTicketLeaf(slot)
		if config.CodexTicketUsageAgedEnabled(cfg) {
			selected.historicalExpiresAt = selected.historicalExpires(cfg)
		}
		return selected
	}
	return nil
}

type codexTicketRevocationKey struct {
	state    [32]byte
	captured string
}

type codexTicketRevocationIndexKey string

func codexTicketExactRevocationKey(ticket *openAICodexTicket) codexTicketRevocationKey {
	return codexTicketRevocationKey{sha256.Sum256([]byte(ticket.credentialIdentity())), ticket.CapturedAt.UTC().Format(time.RFC3339Nano)}
}

func (s *OpenAIGatewayService) rememberCodexTicketRevocation(key string, ticket *openAICodexTicket) {
	if ticket == nil {
		return
	}
	indexKey := codexTicketRevocationIndexKey(key)
	index := make(map[codexTicketRevocationKey]time.Time)
	if raw, ok := s.openaiCodexTicketRevoked.Load(indexKey); ok {
		for identity, expires := range raw.(map[codexTicketRevocationKey]time.Time) {
			if expires.After(time.Now()) {
				index[identity] = expires
			}
		}
	}
	index[codexTicketExactRevocationKey(ticket)] = ticket.ExpiresAt
	s.openaiCodexTicketRevoked.Store(indexKey, index)
	// 兼容历史观测水位；是否撤票只按精确身份判断，不能误杀更早采集的备用。
	if cutoff, ok := s.openaiCodexTicketRevoked.Load(key); !ok || ticket.CapturedAt.After(cutoff.(time.Time)) {
		s.openaiCodexTicketRevoked.Store(key, ticket.CapturedAt)
	}
}

// 调用者持有该账号模型的分片锁。备用变更也参与新旧判断；撤票信息只合并命中槽。
func (s *OpenAIGatewayService) codexTicketInventoryLocked(account *Account, model string) *openAICodexTicket {
	key := openAICodexTicketKey(account.ID, model)
	var mem *openAICodexTicket
	if raw, ok := s.openaiCodexTickets.Load(key); ok {
		mem, _ = raw.(*openAICodexTicket)
	}
	extra := parseOpenAICodexTicketFromAny(account.ID, model, account.Extra[openAICodexTicketExtraKey(model)])
	current := mem
	if current == nil || codexTicketInventoryTime(extra).After(codexTicketInventoryTime(current)) {
		current = extra
	}
	current = cloneCodexTicketInventory(current)
	if current != nil && extra != nil && extra.RouteRotation != nil &&
		(current.RouteRotation == nil || extra.RouteRotation.UpdatedAt.After(current.RouteRotation.UpdatedAt)) {
		current.RouteRotation = cloneCodexTicketRouteRotation(extra.RouteRotation)
	}
	s.mergeCodexTicketConsumptionLedger(account)
	if current != nil {
		markCodexTicketSlotsConsumed(current, codexTicketConsumptionLedgerFromAccount(account, time.Now()))
	}
	refreshCodexTicketAccountBindings(current, extra, account)
	for _, source := range []*openAICodexTicket{mem, extra} {
		for _, old := range codexTicketSlots(source) {
			if old == nil || !old.Revoked {
				continue
			}
			s.rememberCodexTicketRevocation(key, old)
			for _, slot := range codexTicketSlots(current) {
				if sameCodexTicket(slot, old) {
					slot.Revoked = true
				}
			}
		}
	}
	if current != nil {
		s.openaiCodexTickets.Store(key, current)
	}
	return current
}

func limitCodexTicketInventory(inventory *openAICodexTicket, capacity int) {
	if inventory == nil || capacity < 1 {
		return
	}
	slots := codexTicketSlots(inventory)
	if len(slots) <= capacity {
		return
	}
	inventory.Standby = nil
	inventory.Reserve = nil
	if capacity > 1 {
		inventory.Standby = codexTicketLeaf(slots[1])
	}
	if capacity > 2 {
		for _, slot := range slots[2:capacity] {
			inventory.Reserve = append(inventory.Reserve, codexTicketLeaf(slot))
		}
	}
}

// 保护更新不改变采集时间；相同票的持久绑定可刷新旧缓存，撤销状态仍在下方合并。
func refreshCodexTicketAccountBindings(inventory, persisted *openAICodexTicket, account *Account) {
	for _, ticket := range codexTicketSlots(inventory) {
		if ticket.accountCompatible(account) {
			continue
		}
		for _, updated := range codexTicketSlots(persisted) {
			if sameCodexTicket(ticket, updated) && updated.accountCompatible(account) {
				ticket.AccountBinding = updated.AccountBinding
				break
			}
		}
	}
}

func (s *OpenAIGatewayService) availableCodexTicketInventory(key string, inventory *openAICodexTicket) *openAICodexTicket {
	copy := cloneCodexTicketInventory(inventory)
	for _, slot := range codexTicketSlots(copy) {
		if slot != nil && s.codexTicketRevoked(key, slot) {
			slot.Revoked = true
		}
	}
	if accountID, ok := codexTicketKeyAccountID(key); ok {
		if index := s.codexTicketConsumptionIndex(accountID, false); index != nil {
			index.mu.Lock()
			for _, slot := range codexTicketSlots(copy) {
				if index.consumedLocked(codexTicketConsumptionID(slot), time.Now()) {
					slot.consumed = true
				}
			}
			index.mu.Unlock()
		}
	}
	return copy
}

func (s *OpenAIGatewayService) codexTicketInventoryNeedsRefresh(account *Account, model string, cfg config.OpenAICodexTicketConfig, now time.Time) bool {
	if s == nil || account == nil {
		return false
	}
	if !OpenAICodexTicketAccountEnabled(account) || !codexTicketConfigGatesModel(cfg, model) {
		return false
	}
	key := openAICodexTicketKey(account.ID, model)
	lock := s.codexTicketLock(key)
	lock.Lock()
	defer lock.Unlock()
	inventory := s.availableCodexTicketInventory(key, s.codexTicketInventoryLocked(account, model))
	limitCodexTicketInventory(inventory, config.CodexTicketModelCapacity(cfg, model))
	if cfg.RefreshStrategy != config.CodexTicketRefreshReplace &&
		!(config.CodexTicketUsageAgedEnabled(cfg) && cfg.CookieRefreshMode == config.CodexTicketCookieFreshPerTicket) {
		if pending := s.pendingCodexTicketCookies(account.ID, model); pending != nil && codexTicketInventoryContains(inventory, pending.Ticket) {
			return true
		}
	}
	if config.CodexTicketUsageAgedEnabled(cfg) && cfg.SkipSameRouteHost &&
		selectOpenAICodexTicket(inventory, account, cfg, now) == nil {
		return true
	}
	if cfg.UsageMode == config.CodexTicketUsageLatestOnly &&
		selectOpenAICodexTicket(inventory, account, cfg, now) == nil {
		return true
	}
	return codexTicketPoolNeedsRefresh(inventory, account, cfg, now)
}

func revokeCodexTicketSlot(inventory, used *openAICodexTicket) *openAICodexTicket {
	copy := cloneCodexTicketInventory(inventory)
	for _, slot := range codexTicketSlots(copy) {
		if sameCodexTicket(slot, used) {
			slot.Revoked, slot.Invalidation = true, used.Invalidation
		}
	}
	return copy
}

func mergeCodexTicketPublication(inventory, incoming *openAICodexTicket, account *Account, cfg config.OpenAICodexTicketConfig) *openAICodexTicket {
	cfg = resolveCodexTicketCredentialConfig(account, config.NormalizeOpenAICodexTicketConfig(cfg))
	now := time.Now()
	var rotation *codexTicketRouteRotation
	if inventory != nil {
		rotation = inventory.RouteRotation
	}
	tickets := usableCodexTicketPool(inventory, account, cfg, now)
	for index, ticket := range tickets {
		if ticket.credentialIdentity() != incoming.credentialIdentity() {
			continue
		}
		// 重复采集不能延长旧票有效期或改变在途请求对应的票据身份。
		if sameCodexTicket(ticket, incoming) {
			tickets[index] = incoming
		}
		return composeCodexTicketPoolWithRouteRotation(tickets, cfg, rotation)
	}
	if cfg.RefreshStrategy == config.CodexTicketRefreshReplace && !(config.CodexTicketUsageAgedEnabled(cfg) && cfg.CookieRefreshMode == config.CodexTicketCookieFreshPerTicket) {
		for index, ticket := range tickets {
			hydrateCodexTicketSoftRevalidate(ticket, cfg)
			if ticket.needsRefresh(now, time.Duration(cfg.RefreshBeforeSeconds)*time.Second) {
				// 按软期限原位更新；仅按硬期限淘汰会丢掉新票并持续触发新采。
				tickets[index] = incoming
				return composeCodexTicketPoolWithRouteRotation(tickets, cfg, rotation)
			}
		}
	}
	if config.CodexTicketUsageAgedEnabled(cfg) && cfg.CookieRefreshMode == config.CodexTicketCookieFreshPerTicket &&
		len(tickets) >= config.CodexTicketModelCapacity(cfg, incoming.Model) {
		oldest := -1
		for index, ticket := range tickets {
			if now.Sub(ticket.lineageCapturedAt()) < time.Duration(cfg.MinTicketAgeSeconds)*time.Second {
				continue
			}
			if oldest < 0 || ticket.lineageCapturedAt().Before(tickets[oldest].lineageCapturedAt()) {
				oldest = index
			}
		}
		if oldest < 0 {
			return composeCodexTicketPoolWithRouteRotation(tickets, cfg, rotation)
		}
		tickets = slices.Delete(tickets, oldest, oldest+1)
	}
	return composeCodexTicketPoolWithRouteRotation(append(tickets, incoming), cfg, rotation)
}
