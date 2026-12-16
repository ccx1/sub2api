//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIRecoveryShadowLargeImageInput(t *testing.T) {
	data := strings.Repeat("A", OpenAIReadableShadowMaxBytes+1)
	for _, kind := range []string{`"role":"user"`, `"type":"message","role":"user"`} {
		body := []byte(`{"input":[{` + kind + `,"content":[{"type":"input_text","text":"describe"},{"type":"input_image","image_url":"data:image/png;base64,` + data + `"}]}]}`)
		original := bytes.Clone(body)
		require.Nil(t, openAIReadableShadowCandidate(body))
		require.Equal(t, original, body)
	}
	body := []byte(`{"input":[{"type":"agent_message","encrypted_content":"` + data + `"},{"role":"user","content":"input_image"}]}`)
	original := bytes.Clone(body)
	snapshot := openAIReadableShadowCandidate(body)
	require.NotNil(t, snapshot)
	require.Equal(t, "input_image", gjson.GetBytes(snapshot.Input, "0.content").String())
	require.LessOrEqual(t, len(snapshot.Input), OpenAIReadableShadowMaxBytes)
	require.Equal(t, original, body)
}

func TestOpenAIRecoveryShadowCandidateBoundaries(t *testing.T) {
	for name, input := range map[string]string{
		"unknown item":       `[{"role":"user","content":"continue"},{"type":"future_item","content":"unrecognized"}]`,
		"orphan result":      `[{"role":"user","content":"continue"},{"type":"function_call_output","call_id":"a","output":"done"}]`,
		"duplicate call":     `[{"role":"user","content":"continue"},{"type":"function_call","call_id":"a"},{"type":"function_call","call_id":"a"}]`,
		"incomplete call":    `[{"role":"user","content":"continue"},{"type":"function_call","call_id":"a","status":"running"},{"type":"function_call_output","call_id":"a","output":"done"}]`,
		"latest opaque user": `[{"role":"user","content":"old"},{"role":"user","content":[{"type":"encrypted_content","encrypted_content":"new"}]}]`,
		"escaped image type": `[{"role":"user","content":[{"type":"input_text","text":"describe"},{"type":"inpu\u0074_image","image_url":"fixture"}]}]`,
	} {
		t.Run(name, func(t *testing.T) {
			body := []byte(`{"input":` + input + `}`)
			original := bytes.Clone(body)
			require.Nil(t, openAIReadableShadowCandidate(body))
			require.Equal(t, original, body)
		})
	}
}

func TestOpenAIRecoveryShadowReparsesProjectedInput(t *testing.T) {
	body := []byte(`{"input":[{"type":"agent_message","encrypted_content":"discard"},{"role":"user","content":"continue"},{"type":"agent_message","encrypted_content":"omit","summary":[{"type":"summary_text","text":"finding"}]},{"type":"function_call","call_id":"a","arguments":"{}"},{"type":"function_call_output","call_id":"a","output":"done"}]}`)
	snapshot := openAIReadableShadowCandidate(body)
	require.NotNil(t, snapshot)
	require.Equal(t, "continue", gjson.GetBytes(snapshot.Input, "0.content").String())
	require.Equal(t, "assistant", gjson.GetBytes(snapshot.Input, "1.role").String())
	require.Contains(t, gjson.GetBytes(snapshot.Input, "1.content").Raw, "finding")
	require.Equal(t, "a", gjson.GetBytes(snapshot.Input, "2.call_id").String())
	require.Equal(t, "done", gjson.GetBytes(snapshot.Input, "3.output").String())
	require.Len(t, gjson.ParseBytes(snapshot.Input).Array(), 4)

	stringInput := openAIReadableShadowCandidate([]byte(`{"input":"fresh task"}`))
	require.NotNil(t, stringInput)
	require.Equal(t, "user", gjson.GetBytes(stringInput.Input, "0.role").String())
	require.Equal(t, "fresh task", gjson.GetBytes(stringInput.Input, "0.content").String())
}

func TestOpenAIRecoveryShadowCiphertextCanShrink(t *testing.T) {
	body := []byte(`{"input":[{"type":"agent_message","encrypted_content":"` + strings.Repeat("A", OpenAIReadableShadowMaxBytes+1) + `","summary":"retained finding"},{"role":"user","content":"input_image"}]}`)
	snapshot := openAIReadableShadowCandidate(body)
	require.NotNil(t, snapshot)
	require.Equal(t, "assistant", gjson.GetBytes(snapshot.Input, "0.role").String())
	require.Contains(t, string(snapshot.Input), "retained finding")
	require.Equal(t, "input_image", gjson.GetBytes(snapshot.Input, "1.content").String())
	require.LessOrEqual(t, len(snapshot.Input), OpenAIReadableShadowMaxBytes)
}

func TestOpenAIRecoveryShadowSizeLimit(t *testing.T) {
	prefix, suffix := `[{"role":"user","content":"`, `"}]`
	for _, excess := range []int{0, 1} {
		input := prefix + strings.Repeat("a", OpenAIReadableShadowMaxBytes-len(prefix)-len(suffix)+excess) + suffix
		snapshot := openAIReadableShadowCandidate([]byte(`{"input":` + input + `}`))
		if excess == 0 {
			require.NotNil(t, snapshot)
			require.Len(t, snapshot.Input, OpenAIReadableShadowMaxBytes)
		} else {
			require.Nil(t, snapshot)
		}
	}
}

func TestOpenAIRecoveryShadowSkippedImageStillForwards(t *testing.T) {
	image := "data:image/png;base64," + strings.Repeat("A", OpenAIReadableShadowMaxBytes+1)
	body := []byte(`{"model":"gpt-6-astra","input":[{"role":"user","content":[{"type":"input_text","text":"describe"},{"type":"input_image","image_url":"` + image + `"}]}]}`)
	original := bytes.Clone(body)
	calls := 0
	upstream := &codexTicketFuncUpstream{do: func(req *http.Request) (*http.Response, error) {
		calls++
		wire, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.Equal(t, image, gjson.GetBytes(wire, "input.0.content.1.image_url").String())
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"resp_image","status":"completed","model":"gpt-6-astra","output":[],"usage":{"input_tokens":4,"output_tokens":2}}`))}, nil
	}}
	svc := newStreamLineageHTTPService(upstream)
	svc.settingService = NewSettingService(&recoveryInputShadowSettings{codexPolicyMigrationRepoStub{values: map[string]string{SettingKeyOpenAI409OmitEncryptedHistoryEnabled: "true"}}}, nil)
	svc.cache = &recoveryInputShadowCache{}
	c, _ := newStreamLineageTestContext("large-image-shadow")
	c.Set("api_key", &APIKey{ID: 715, AllowLongContext: true})
	SetOpenAIWSRecoveryPrincipal(c, 71, 715)
	ctx := svc.WithOpenAIAgentMessageRecovery(context.Background(), c, body, "large-image-shadow", "gpt-6-astra")
	r := openAIAgentRecoveryFromContext(ctx)
	require.True(t, r.shadowReadableIntent)
	require.Nil(t, openAIReadableShadowCandidate(body))
	c.Request = c.Request.WithContext(ctx)
	result, err := svc.Forward(ctx, c, newStreamLineageHTTPAccount(), body)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 1, calls)
	require.Nil(t, r.shadowCandidate)
	require.Equal(t, original, body)
}

type recoveryInputShadowCache struct {
	GatewayCache
	sessions map[string]int64
}

func (c *recoveryInputShadowCache) GetSessionAccountID(_ context.Context, _ int64, session string) (int64, error) {
	if id := c.sessions[session]; id > 0 {
		return id, nil
	}
	return 0, ErrStickySessionNotFound
}

func (c *recoveryInputShadowCache) SetSessionAccountID(_ context.Context, _ int64, session string, id int64, _ time.Duration) error {
	if c.sessions == nil {
		c.sessions = map[string]int64{}
	}
	c.sessions[session] = id
	return nil
}

func (*recoveryInputShadowCache) RefreshSessionTTL(context.Context, int64, string, time.Duration) error {
	return nil
}

func (c *recoveryInputShadowCache) DeleteSessionAccountID(_ context.Context, _ int64, session string) error {
	delete(c.sessions, session)
	return nil
}

func (*recoveryInputShadowCache) GetOpenAIReadableShadow(context.Context, string, string) (string, error) {
	return "", nil
}

func (*recoveryInputShadowCache) PutOpenAIReadableShadow(context.Context, string, string, string, time.Duration) error {
	return nil
}

func (*recoveryInputShadowCache) InvalidateOpenAIReadableShadow(context.Context, string, string) error {
	return nil
}

type recoveryInputShadowSettings struct{ codexPolicyMigrationRepoStub }

func (r *recoveryInputShadowSettings) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		values[key] = r.values[key]
	}
	return values, nil
}
