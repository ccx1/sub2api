package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsOfficialGeminiAPIBaseURL(t *testing.T) {
	tests := []struct {
		name string
		base string
		want bool
	}{
		{"default", "", true},
		{"blank", " \t\n", true},
		{"official", "https://generativelanguage.googleapis.com", true},
		{"root_slash", "https://generativelanguage.googleapis.com/", true},
		{"case_and_whitespace", " HTTPS://GENERATIVELANGUAGE.GOOGLEAPIS.COM/ ", true},
		{"relay", "https://relay.example.com", false},
		{"http", "http://generativelanguage.googleapis.com", false},
		{"port", "https://generativelanguage.googleapis.com:443", false},
		{"empty_port", "https://generativelanguage.googleapis.com:", false},
		{"escaped_root", "https://generativelanguage.googleapis.com/%2f", false},
		{"path_prefix", "https://generativelanguage.googleapis.com/proxy", false},
		{"query", "https://generativelanguage.googleapis.com?key=value", false},
		{"empty_query", "https://generativelanguage.googleapis.com?", false},
		{"fragment", "https://generativelanguage.googleapis.com#relay", false},
		{"empty_fragment", "https://generativelanguage.googleapis.com#", false},
		{"userinfo", "https://user@generativelanguage.googleapis.com", false},
		{"host_suffix", "https://generativelanguage.googleapis.com.example.com", false},
		{"host_prefix", "https://relay.generativelanguage.googleapis.com", false},
		{"relative", "//generativelanguage.googleapis.com", false},
		{"malformed", "https://%zz", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, isOfficialGeminiAPIBaseURL(tt.base))
		})
	}
}

func TestBuildGeminiAIStudioModelActionURL(t *testing.T) {
	const base = "https://generativelanguage.googleapis.com"

	got, err := buildGeminiAIStudioModelActionURL(base, "gemini-2.5-pro", "generateContent", false)
	require.NoError(t, err)
	require.Equal(t, base+"/v1beta/models/gemini-2.5-pro:generateContent", got)

	got, err = buildGeminiAIStudioModelActionURL(base+"/", " gemini-2.5-flash ", "streamGenerateContent", true)
	require.NoError(t, err)
	require.Equal(t, base+"/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse", got)

	got, err = buildGeminiAIStudioModelActionURL(base, "gemini-2.5-pro", "countTokens", false)
	require.NoError(t, err)
	require.Equal(t, base+"/v1beta/models/gemini-2.5-pro:countTokens", got)
}

// TestBuildGeminiAIStudioModelActionURLRejectsNonConformingModel 锁定不变式：
// 模型名来自客户端（native 路由的 URL 片段 / compat 路由的请求体），
// 只有合规的路径片段才允许拼进上游 URL。
func TestBuildGeminiAIStudioModelActionURLRejectsNonConformingModel(t *testing.T) {
	const base = "https://generativelanguage.googleapis.com"

	for _, model := range []string{
		"../../x/y",
		"..",
		".",
		"gemini-2.5-pro/../../x",
		`..\..\x`,
		"gemini-2.5-pro?a=b",
		"gemini-2.5-pro#frag",
		"gemini-2.5-pro%2f..",
		"gemini 2.5 pro",
		"gemini\x00pro",
		"gemini-2.5-pro@001",
		"gemini~pro",
		"models/gemini-2.5-pro",
		"...",
		"",
		"   ",
	} {
		t.Run("model_"+model, func(t *testing.T) {
			_, err := buildGeminiAIStudioModelActionURL(base, model, "generateContent", false)
			require.Error(t, err, "model %q must be rejected", model)
			require.False(t, IsSafeGeminiModelPathSegment(model))
		})
	}

	// action 只允许已知取值，避免未来把可变字符串拼进 path。
	_, err := buildGeminiAIStudioModelActionURL(base, "gemini-2.5-pro", "deleteModel", false)
	require.Error(t, err)

	_, err = buildGeminiAIStudioModelActionURL("", "gemini-2.5-pro", "generateContent", false)
	require.Error(t, err)
}
