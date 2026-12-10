package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func oauthAddressRequest(h *SettingHandler, method, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, "/api/v1/admin/settings/oauth-address-policy", bytes.NewBufferString(body))
	if method == http.MethodGet {
		h.GetOAuthAddressPolicy(c)
	} else {
		h.UpdateOAuthAddressPolicy(c)
	}
	return w
}

func TestOAuthAddressPolicyHandlerRoundTrip(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{"unrelated": "preserved"})
	initial := oauthAddressRequest(h, http.MethodGet, "")
	require.Equal(t, http.StatusOK, initial.Code)
	put := oauthAddressRequest(h, http.MethodPut, `{"key":"openai.responses","url":"https://relay.example/full/responses?custom=1"}`)
	require.Equal(t, http.StatusOK, put.Code, put.Body.String())
	var updated struct {
		Data service.OAuthAddressEndpoint `json:"data"`
	}
	require.NoError(t, json.Unmarshal(put.Body.Bytes(), &updated))
	require.Equal(t, "https://relay.example/full/responses?custom=1", updated.Data.CurrentURL)
	require.True(t, updated.Data.Configured)
	get := oauthAddressRequest(h, http.MethodGet, "")
	var loaded struct {
		Data service.OAuthAddressPolicy `json:"data"`
	}
	require.NoError(t, json.Unmarshal(get.Body.Bytes(), &loaded))
	require.Equal(t, updated.Data, loaded.Data.Endpoints[2])
	require.Equal(t, "preserved", repo.values["unrelated"])
	require.Len(t, repo.values, 2)
	reset := oauthAddressRequest(h, http.MethodPut, `{"key":"openai.responses","url":""}`)
	require.Equal(t, http.StatusOK, reset.Code)
	require.NoError(t, json.Unmarshal(reset.Body.Bytes(), &updated))
	require.False(t, updated.Data.Configured)
	require.Equal(t, updated.Data.DefaultURL, updated.Data.CurrentURL)
	require.Len(t, updated.Data.History, 2)
}

func TestOAuthAddressPolicyHandlerRejectsInvalidPayload(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, nil)
	for _, body := range []string{
		`{}`, `null`, `{"key":"openai.responses"}`, `{"key":"openai.responses","url":null}`,
		`{"key":"openai.responses","url":"https://relay.example/responses","history":[]}`,
		`{"key":"openai.responses","url":"https://relay.example/responses"} {}`,
		`{"key":"openai.responses","url":"https://u:p@relay.example/responses"}`,
		`{"key":"unknown","url":"https://relay.example/responses"}`,
	} {
		put := oauthAddressRequest(h, http.MethodPut, body)
		require.Equal(t, http.StatusBadRequest, put.Code, body)
		require.Empty(t, repo.values)
	}
}
