package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type indexedCyberTestStore struct {
	*comboCacheAndStore
	lengths []int
	scope   string
}

func (s *indexedCyberTestStore) SetIndexedCyberSessionBlocked(ctx context.Context, block CyberSessionBlock, ttl time.Duration) error {
	s.lengths = block.TranscriptLengths
	s.scope = block.ScopeKey
	return s.SetCyberSessionBlocked(ctx, block.ScopeKey, block.Keys, ttl)
}
func (s *indexedCyberTestStore) CyberSessionTranscriptLengths(_ context.Context, _ int64, scope string) ([]int, error) {
	if scope != s.scope {
		return nil, nil
	}
	return s.lengths, nil
}

func TestCyberTranscriptFallbackMatchesLongHistoryWithoutWeakeningIdentity(t *testing.T) {
	ctx := context.Background()
	settings := &SettingService{settingRepo: &fakeSettingRepo{vals: map[string]string{SettingKeyCyberSessionBlockEnabled: "true", SettingKeyCyberSessionTranscriptFallbackEnabled: "true"}}}
	store := &indexedCyberTestStore{comboCacheAndStore: &comboCacheAndStore{store: fakeCyberBlockStore{}}}
	svc := &OpenAIGatewayService{settingService: settings, cache: store}
	body := []byte(`{"messages":[{"role":"user","content":"start"},{"role":"assistant","content":"unique history"},{"role":"user","content":"blocked"}]}`)
	svc.MarkCyberSessionTranscriptBlocked(ctx, 7, body, "ip", "client/1")
	items := []string{`{"role":"user","content":"start"}`, `{"role":"assistant","content":"unique history"}`, `{"role":"user","content":"blocked"}`}
	for i := 0; i < 600; i++ {
		items = append(items, fmt.Sprintf(`{"role":"user","content":"append %d"}`, i))
	}
	long := []byte(`{"messages":[` + strings.Join(items, ",") + `]}`)
	missing := CyberSessionIdentityResolution{Metadata: OpenAIClientSessionIdentityMetadata{Status: OpenAIClientSessionIdentityMissing}}
	require.NotEmpty(t, svc.FindCyberSessionTranscriptBlocked(ctx, 7, long, "ip", "client/1", missing))
	require.Empty(t, svc.FindCyberSessionTranscriptBlocked(ctx, 8, long, "ip", "client/1", missing))
	c, _ := newCyberBlockTestCtx(map[string]string{"thread_id": "separate"}, string(long))
	require.Empty(t, svc.FindCyberSessionTranscriptBlocked(ctx, 7, long, "ip", "client/1", ResolveCyberSessionIdentity(7, c, long)))
	entry, _ := settings.cyberSessionBlockRuntimeCache.Load().(*cachedCyberSessionBlockRuntime)
	entry.strict = true
	require.Empty(t, svc.FindCyberSessionTranscriptBlocked(ctx, 7, long, "ip", "client/1", missing))
}
