package service

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIResponsesIngressScanMatchesOnlyVerifiedBytes(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	body := []byte(`{"model":"one","stream":true,"input":"hi"}`)
	fields, ok := ReadOpenAIResponsesIngress(c, body)
	require.True(t, ok)
	require.Equal(t, "one", fields.Model)
	first := openAIIngressScan(c)
	_, ok = ReadOpenAIResponsesIngress(c, bytes.Clone(body))
	require.True(t, ok)
	require.Same(t, first, openAIIngressScan(c))
	out, changed, err := normalizeOpenAIResponsesLegacyIngressScanned(nil, body, first)
	require.NoError(t, err)
	require.False(t, changed)
	require.Equal(t, body, out)

	// An in-place change keeps the pointer and length identical.
	body[len(body)-1] = ']'
	_, _, err = normalizeOpenAIResponsesLegacyIngressScanned(nil, body, first)
	require.Error(t, err)
	_, ok = ReadOpenAIResponsesIngress(c, body)
	require.False(t, ok)
	body[len(body)-1] = '}'
	copy(body[bytes.Index(body, []byte("one")):], "two")
	fields, ok = ReadOpenAIResponsesIngress(c, body)
	require.True(t, ok)
	require.Equal(t, "two", fields.Model)
	require.NotSame(t, first, openAIIngressScan(c))
	require.Equal(t, "one", first.fields.Model)
}

func TestOpenAIResponsesIngressScanPreservesFieldAndLegacySemantics(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	body := []byte(`{"model":"m","model":2,"stream":null,"stream":true,"previous_response_id":" resp_x ","service_tier":false,"prompt":"hi"}`)
	fields, ok := ReadOpenAIResponsesIngress(c, body)
	require.True(t, ok)
	require.Equal(t, "m", fields.Model)
	require.False(t, fields.StreamValid)
	require.Equal(t, "resp_x", fields.PreviousResponseID)
	require.Error(t, fields.ServiceTierError)
	out, changed, err := normalizeOpenAIResponsesLegacyIngressScanned(nil, body, openAIIngressScan(c))
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, "hi", gjson.GetBytes(out, "input").String())
	require.False(t, gjson.GetBytes(out, "prompt").Exists())
}

func BenchmarkOpenAIContentSessionHashes4MiB(b *testing.B) {
	body := []byte(`{"model":"m","tools":[{"name":"t"}],"input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + strings.Repeat("a", 4<<20) + `"}]}]}`)
	b.Run("legacy", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			deriveOpenAISessionHashes(deriveOpenAIContentSessionSeed(body))
		}
	})
	b.Run("streaming", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			deriveOpenAIBodySessionHashes(body, false)
		}
	})
}
