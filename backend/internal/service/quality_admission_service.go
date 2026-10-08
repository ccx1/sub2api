package service

import (
	"context"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type QualityAdmissionDependencies struct {
	Repository QualityAdmissionRepository
	Tests      *AccountTestService
	Judge      *QualityJudgeService
	Accounts   AccountRepository
	Groups     GroupRepository
	Slots      *ConcurrencyService
}

type qualityAdmissionAccounts interface {
	GetByID(context.Context, int64) (*Account, error)
}
type qualityAdmissionGroups interface {
	GetByID(context.Context, int64) (*Group, error)
}

type QualityAdmissionService struct {
	repo         QualityAdmissionRepository
	accounts     qualityAdmissionAccounts
	groups       qualityAdmissionGroups
	slots        qualityJudgeSlots
	runProbe     func(context.Context, int64, string, *PelicanTestConfig) (*ScheduledTestResult, error)
	judgeProbe   func(context.Context, int64, *PelicanTestConfig, string) *QualityJudgment
	mu           sync.Mutex
	cancel       context.CancelFunc
	done         chan struct{}
	tickInterval time.Duration
}

func NewQualityAdmissionService(d QualityAdmissionDependencies) *QualityAdmissionService {
	s := &QualityAdmissionService{repo: d.Repository, accounts: d.Accounts, groups: d.Groups, tickInterval: 15 * time.Second}
	if d.Slots != nil {
		s.slots = d.Slots
	}
	if d.Tests != nil {
		s.runProbe = d.Tests.RunPelicanBackground
	}
	if d.Judge != nil {
		s.judgeProbe = d.Judge.Judge
	}
	return s
}

func (s *QualityAdmissionService) Get(ctx context.Context, page, size int) (*QualityAdmissionSnapshot, error) {
	if page < 1 || size < 1 || size > 100 {
		return nil, admissionInvalid("分页参数无效")
	}
	if s == nil || s.repo == nil {
		return nil, qualityAdmissionUnavailable()
	}
	if _, ok := s.repo.(QualityAdmissionRuleRepository); ok {
		return s.GetRule(ctx, 1, page, size)
	}
	return s.repo.Snapshot(ctx, page, size)
}

func (s *QualityAdmissionService) Save(ctx context.Context, input *QualityAdmissionPolicy) (*QualityAdmissionPolicy, error) {
	if s == nil || s.repo == nil {
		return nil, qualityAdmissionUnavailable()
	}
	if input == nil {
		return nil, admissionInvalid("自动筛选配置不能为空")
	}
	p := *input
	if p.ID != 0 && p.ID != 1 {
		return nil, admissionInvalid("旧接口只能操作规则 1")
	}
	p.ID = 1
	if _, ok := s.repo.(QualityAdmissionRuleRepository); ok {
		return s.SaveRule(ctx, &p)
	}
	if err := normalizeQualityAdmissionPolicy(&p); err != nil {
		return nil, err
	}
	current, err := s.repo.GetPolicy(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.validateRuleGroups(ctx, &p, current); err != nil {
		return nil, err
	}
	// 生命周期字段只由持久化层在策略锁内生成，客户端仅提交预期 revision。
	p.ActivatedAt, p.Generation = nil, 0
	return s.repo.SavePolicy(ctx, &p)
}

func (s *QualityAdmissionService) validateGroup(ctx context.Context, id int64, model string, target bool) error {
	if s.groups == nil {
		return qualityAdmissionUnavailable()
	}
	g, err := s.groups.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if g == nil || !g.IsActive() || g.SubscriptionType == SubscriptionTypeSubscription {
		return admissionInvalid("请选择有效的非订阅分组")
	}
	if target && (g.Platform != PlatformOpenAI || g.SubscriptionType != SubscriptionTypeStandard || g.ExclusiveOwnerUserID != nil) {
		return admissionInvalid("分流分组必须是 OpenAI 标准计费分组")
	}
	if err := ValidateSharedPoolGroup(g); err != nil {
		return err
	}
	if model != "" && g.ModelAllowlistEnabled() && !g.ModelAllowlist.Allows(model) {
		return admissionInvalid("分组模型白名单不支持所选模型")
	}
	return nil
}

func qualityAdmissionUnavailable() error {
	return infraerrors.ServiceUnavailable("QUALITY_ADMISSION_UNAVAILABLE", "自动筛选服务不可用")
}

// QualityAdmissionAccountEligible is also used by transactional admission checks.
func QualityAdmissionAccountEligible(a *Account, p QualityAdmissionPolicy) bool {
	return qualityAdmissionAccountReason(a, p) == ""
}

// 只判断账号和当前模型的原生传输能力；冷却、停调和共享授权由运行期另行检查。
func QualityAdmissionSupportsNativeProbe(a *Account, model string) bool {
	return qualityAdmissionNativeProbeReason(a, model) == ""
}

func qualityAdmissionAccountReason(a *Account, p QualityAdmissionPolicy) string {
	if !QualityAdmissionSupportsNativeProbe(a, p.ModelID) {
		return qualityAdmissionNativeProbeReason(a, p.ModelID)
	}
	if !qualityAdmissionSchedulable(a) || a.ExpiresAt != nil && !time.Now().Before(*a.ExpiresAt) {
		return "account_unavailable"
	}
	if !qualityAdmissionSharingAuthorized(a) {
		return "shared_dispatch_not_authorized"
	}
	return ""
}

func qualityAdmissionNativeProbeReason(a *Account, model string) string {
	if a == nil || !a.IsOpenAIOAuth() || a.IsShadow() {
		return "account_ineligible"
	}
	if a.IsSyntheticUITest() || a.IsOpenAIAgentIdentity() || a.IsOpenAIPersonalAccessToken() || a.IsPrismBrowserEnabledForModel(model) || a.IsExcelBPSEnabledForModel(model) {
		return "native_probe_unsupported"
	}
	if model == "" || !a.IsModelSupported(model) || a.GetMappedModel(model) != model {
		return "model_unsupported"
	}
	return ""
}
