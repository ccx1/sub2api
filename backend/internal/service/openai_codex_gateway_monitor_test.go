package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type codexCheckStub struct {
	*codexVersionSyncGitHubStub
	calls              []string
	unavailable, drift string
}

func (s *codexCheckStub) FetchCodexContract(_ context.Context, version, path string) ([]byte, error) {
	s.calls = append(s.calls, version+"/"+path)
	if s.unavailable == path {
		return nil, errors.New("unavailable")
	}
	if s.drift == path {
		return []byte("changed"), nil
	}
	switch path {
	case "codex-api/src/common.rs":
		return []byte(`pub struct ResponsesApiRequest {
 pub model: String,
 pub input: Vec<ResponseItem>,
 pub stream: bool,
 pub store: bool,
 pub stream_options: Option<StreamOptions>,
 pub tools: Option<ResponsesApiTools>,
 pub tool_choice: String,
 pub parallel_tool_calls: bool,
 pub reasoning: Option<Reasoning>,
}`), nil
	case "codex-api/src/sse/responses.rs":
		return []byte(`pub struct ResponsesStreamEvent {
 pub(crate) kind: String,
 response: Option<Value>,
 delta: Option<String>,
}
"response.completed" "response.incomplete" "response.failed"`), nil
	case "models-manager/models.json":
		return json.Marshal(map[string]any{"models": []any{map[string]any{
			"slug": testCodexTarget, "model_messages": map[string]any{"instructions_template": codexKnownTemplate(testCodexTarget)},
		}}})
	}
	return nil, errors.New("unexpected release file")
}

func TestCodexGatewayReleaseChecks(t *testing.T) {
	monitor := &codexGatewayMonitor
	old := monitor.snapshot(time.Now()).Compatibility
	t.Cleanup(func() { monitor.mu.Lock(); monitor.check = old; monitor.mu.Unlock() })
	repo := newCodexVersionSyncSettingRepoStub(nil)
	release := &GitHubRelease{TagName: "rust-v0.178.0"}
	src := &codexCheckStub{codexVersionSyncGitHubStub: &codexVersionSyncGitHubStub{latest: release}, unavailable: "codex-api/src/sse/responses.rs"}
	syncer := newCodexVersionSyncService(repo, src)
	syncer.runOnce()
	require.Equal(t, []string{"0.178.0"}, repo.syncedWrites())
	check := monitor.snapshot(time.Now()).Compatibility
	require.NotNil(t, check)
	require.Equal(t, "unavailable", check.Status)
	require.Equal(t, "response", check.Reason)
	src.unavailable = ""
	syncer.runOnce()
	require.Equal(t, "passed", monitor.snapshot(time.Now()).Compatibility.Status)
	syncer.runOnce()
	require.Len(t, src.calls, 5)
	require.Equal(t, []string{"0.178.0"}, repo.syncedWrites())
	release.TagName = "rust-v0.179.0"
	src.drift = "codex-api/src/common.rs"
	syncer.runOnce()
	check = monitor.snapshot(time.Now()).Compatibility
	require.Equal(t, "0.179.0", check.Version)
	require.Equal(t, "review", check.Status)
	require.Equal(t, "request", check.Reason)
	require.Equal(t, []string{"0.178.0", "0.179.0"}, repo.syncedWrites())
	disabled := newCodexVersionSyncSettingRepoStub(map[string]string{SettingKeyOpenAICodexVersionAutoSyncEnabled: "false"})
	release.TagName = "rust-v0.180.0"
	newCodexVersionSyncService(disabled, src).runOnce()
	require.Len(t, src.calls, 6)
	require.Empty(t, disabled.syncedWrites())
}

func TestCodexGatewayReleaseDrift(t *testing.T) {
	for file, reason := range map[string]string{"codex-api/src/sse/responses.rs": "response", "models-manager/models.json": "templates"} {
		got := verifyCodexContract(context.Background(), &codexCheckStub{drift: file}, "0.178.0")
		require.Equal(t, "review", got.Status)
		require.Equal(t, reason, got.Reason)
	}
	require.False(t, codexTemplateContract([]byte(`{"models":[{"slug":"gpt-5.5","model_messages":{"instructions_template":"unexpected"}}]}`)))
	manifest, err := (&codexCheckStub{}).FetchCodexContract(context.Background(), "0.178.0", "models-manager/models.json")
	require.NoError(t, err)
	updated, err := sjson.SetBytes(manifest, "models.1.slug", "gpt-99.1")
	require.NoError(t, err)
	require.False(t, codexTemplateContract(updated))
}

func TestCodexGatewayWindow(t *testing.T) {
	var w codexGatewayWindow
	start := time.Unix(1800000000, 0)
	require.Nil(t, w.snapshot(start).TTFTAvgMS)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.record(start, codexGatewaySample{stream: true, ttft: &i, interrupted: i == 0, retried: i%2 == 0})
		}()
	}
	wg.Wait()
	w.record(start.Add(time.Minute), codexGatewaySample{failed: true})
	got := w.snapshot(start.Add(14 * time.Minute))
	require.EqualValues(t, 21, got.Requests)
	require.EqualValues(t, 20, got.Streams)
	require.EqualValues(t, 1, got.Interrupted)
	require.EqualValues(t, 10, got.Retried)
	require.EqualValues(t, 1, got.TransformFailures)
	require.EqualValues(t, 20, got.TTFTSamples)
	require.Equal(t, 9.5, *got.TTFTAvgMS)
	w.record(start.Add(15*time.Minute), codexGatewaySample{})
	w.record(start, codexGatewaySample{failed: true})
	got = w.snapshot(start.Add(15 * time.Minute))
	require.EqualValues(t, 2, got.Requests)
	require.Nil(t, got.TTFTAvgMS)
	require.Zero(t, w.snapshot(start.Add(30*time.Minute)).Requests)
}

func TestCodexGatewayWSTurn(t *testing.T) {
	a := codexProtectedAccount(t, false, AntiDegradeMode2)
	c := &gin.Context{}
	m := codexInstructionMapping{source: testCodexSource, target: testCodexTarget}
	raw, err := json.Marshal(codexCompatPayload(testCodexSource, defaultCodexSynthInstructions(testCodexSource)))
	require.NoError(t, err)
	n := 0
	hooks := codexWSMonitorHooks(context.Background(), c, a, &OpenAIWSIngressHooks{AfterTurn: func(_ int, _ *OpenAIForwardResult, _ error) { n++ }})
	for i := 1; i <= 2; i++ {
		dst, err := m.mapWSFrame(c, a, raw)
		require.NoError(t, err)
		require.True(t, gjson.GetBytes(dst, "input.0.content.0.text").String() == defaultCodexSynthInstructions(testCodexTarget))
		d := codexTurn(c, a)
		info := d.snapshot()
		require.Equal(t, "websocket", info.transport)
		require.Equal(t, "converted", info.action)
		require.Zero(t, info.retries)
		d.retry("ws_retry")
		hooks.AfterTurn(i, &OpenAIForwardResult{}, nil)
		d.retry("ignored")
		require.Equal(t, 1, d.snapshot().retries)
	}
	require.Equal(t, 2, n)
	require.Equal(t, "unknown", safeCodexModelLabel("non-model content"))
	require.Equal(t, "unknown", safeCodexModelLabel("sk-example"))
	for _, kind := range []string{AccountTypeAPIKey, AccountTypeSetupToken} {
		other := &Account{Platform: PlatformOpenAI, Type: kind, ID: a.ID}
		dst, err := m.mapWSFrame(c, other, raw)
		require.NoError(t, err)
		require.Equal(t, raw, dst)
		require.Nil(t, codexTurn(c, other))
	}
}

func TestCodexGatewayStreamOutcomes(t *testing.T) {
	d := &codexGatewayTurn{info: codexTurnInfo{streaming: true}}
	ms := 42
	err := errors.New("read failed")
	d.streamOutcome(false, false, &ms)
	require.True(t, d.snapshot().sample(nil, err).interrupted)
	require.False(t, d.snapshot().sample(nil, context.Canceled).stream)
	require.False(t, d.snapshot().sample(&OpenAIForwardResult{ClientDisconnect: true}, err).stream)
	d.retry("connection_reset")
	require.False(t, d.snapshot().sample(nil, nil).interrupted)
	require.Nil(t, d.snapshot().sample(nil, nil).ttft)
	d.streamOutcome(true, false, &ms)
	require.False(t, d.snapshot().sample(nil, err).interrupted)
	require.Equal(t, ms, *d.snapshot().sample(nil, nil).ttft)
	ws := codexTurnInfo{transport: "websocket", streaming: true}
	require.True(t, ws.sample(nil, errOpenAIWSConnClosed).interrupted)
	require.False(t, ws.sample(&OpenAIForwardResult{FirstTokenMs: &ms, UpstreamTerminalEvent: "response.failed"}, err).interrupted)
}

func TestCodexGatewayOverviewScope(t *testing.T) {
	svc := &OpsService{opsRepo: &opsRepoMock{}}
	id := int64(12)
	for _, tc := range []struct {
		platform string
		group    *int64
		show     bool
	}{
		{"", nil, true}, {PlatformOpenAI, nil, true}, {PlatformOpenAI, &id, false}, {"anthropic", nil, false},
	} {
		now := time.Now()
		got, err := svc.GetDashboardOverview(context.Background(), &OpsDashboardFilter{Platform: tc.platform, GroupID: tc.group, StartTime: now.Add(-time.Hour), EndTime: now})
		require.NoError(t, err)
		require.Equal(t, tc.show, got.CodexOAuth != nil)
		data, err := json.Marshal(got)
		require.NoError(t, err)
		require.Equal(t, tc.show, gjson.GetBytes(data, "codex_oauth").Exists())
	}
}
