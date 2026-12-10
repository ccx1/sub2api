package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestDeepseekLegacyFileAliasesCannotHideForeignReference(t *testing.T) {
	cache := &testDeepseekFileCache{}
	require.NoError(t, cache.SaveDeepseekFile(context.Background(), 7, DeepseekFile{
		ID: "owned", AccountID: 42, Origin: "https://api.deepseek.com",
	}))
	svc := &OpenAIGatewayService{cfg: &config.Config{}, cache: cache}
	for _, body := range []string{
		`{"model":"deepseek-chat","messages":[{"role":"user","content":[{"type":"file","file_id":"owned","file":{"file_id":"foreign"}}]}]}`,
		`{"model":"deepseek-chat","messages":[{"role":"user","content":[{"type":"file","file_id":"owned","file_id":"foreign"}]}]}`,
		`{"model":"deepseek-chat","messages":[{"role":"user","content":[{"type":"file","file_id":"owned","file\u005fid":"foreign"}]}]}`,
	} {
		_, _, err := svc.PrepareDeepseekFileIngress(t.Context(), PlatformDeepseek, APIProtocolResponses, 7, []byte(body))
		require.Error(t, err)
	}
}
