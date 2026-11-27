//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const functionOutputError = `{"type":"invalid_request_error","code":"invalid_encrypted_content","message":"Encrypted function output content could not be decrypted or decoded."}`
const functionOutputHistory = `[{"role":"user","content":"continue"},{"type":"function_call","call_id":"call_test","name":"inspect","arguments":"{}"},{"type":"function_call_output","call_id":"call_test","output":"keep this result"}]`

type encryptedFunctionHTTPClient struct {
	service.HTTPUpstream
	client *http.Client
}

func (u encryptedFunctionHTTPClient) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return u.client.Do(req)
}

type encryptedFunctionHandlerRepo struct{ grokCredentialHandlerRepo }

func (r *encryptedFunctionHandlerRepo) GetOpenAITurnAdmission(ctx context.Context, id int64) (*service.Account, *service.Account, error) {
	account, err := r.GetByID(ctx, id)
	return account, account, err
}

func newEncryptedFunctionHandler(t *testing.T, server *httptest.Server, passthrough bool) (*OpenAIGatewayHandler, *encryptedFunctionHandlerRepo) {
	t.Helper()
	repo := &encryptedFunctionHandlerRepo{}
	for i := range 4 {
		repo.accounts = append(repo.accounts, service.Account{
			ID: int64(i + 1), Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
			Status: service.StatusActive, Schedulable: true, Priority: i, GroupIDs: []int64{3132},
			Credentials: map[string]any{"api_key": "synthetic-" + string(rune('a'+i)), "base_url": server.URL, "pool_mode": true},
			Extra:       map[string]any{"openai_passthrough": passthrough},
		})
	}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	cfg.Security.URLAllowlist.AllowPrivateHosts = true
	gateway := service.NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, nil, nil, cfg,
		nil, nil, nil, nil, nil, encryptedFunctionHTTPClient{client: server.Client()}, nil, nil, nil, nil, nil, nil, nil, nil)
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billing,
		service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)
	h.maxAccountSwitches = 10
	return h, repo
}

func TestEncryptedFunctionOutputHandlerSwitchesAccount(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		for _, kind := range []string{"http400", "http500", "failed", "error", "nonstream_failed", "exhausted", "changed_error", "retry_twice_success"} {
			t.Run(kind+"/passthrough="+map[bool]string{true: "true", false: "false"}[passthrough], func(t *testing.T) {
				testEncryptedFunctionSwitch(t, passthrough, kind)
			})
		}
	}
}

func testEncryptedFunctionSwitch(t *testing.T, passthrough bool, kind string) {
	t.Helper()
	var mu sync.Mutex
	var identities, bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		identities = append(identities, r.Header.Get("Authorization"))
		bodies = append(bodies, string(body))
		attempt := len(identities)
		mu.Unlock()
		if r.URL.Path != "/v1/responses" {
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		if attempt > 1 && kind == "changed_error" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":{"message":"temporary failure"}}`)
			return
		}
		if attempt == 1 || kind == "exhausted" || (kind == "retry_twice_success" && attempt == 2) {
			writeEncryptedFunctionRejection(w, kind)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: "+`{"type":"response.completed","response":{"id":"accepted","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}}`+"\n\n")
	}))
	defer server.Close()
	h, repo := newEncryptedFunctionHandler(t, server, passthrough)
	stream := "true"
	if kind == "nonstream_failed" {
		stream = "false"
	}
	c, rec := newAstraProFailoverContext(t, `{"model":"gpt-5.1","stream":`+stream+`,"input":`+functionOutputHistory+`}`)
	start := time.Now()
	h.Responses(c)
	mu.Lock()
	defer mu.Unlock()
	expected := []string{"Bearer synthetic-a", "Bearer synthetic-b"}
	if kind == "exhausted" || kind == "changed_error" || kind == "retry_twice_success" {
		expected = append(expected, "Bearer synthetic-c")
	}
	require.Equal(t, expected, identities)
	for _, body := range bodies {
		require.JSONEq(t, functionOutputHistory, gjson.Get(body, "input").Raw)
	}
	repo.mu.Lock()
	defer repo.mu.Unlock()
	require.Contains(t, repo.setTempIDs, int64(1))
	require.Empty(t, repo.setErrorIDs)
	until := repo.accounts[0].TempUnschedulableUntil
	require.NotNil(t, until)
	require.WithinRange(t, *until, start.Add(5*time.Second), time.Now().Add(5*time.Second))
	if kind != "exhausted" && kind != "changed_error" {
		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Body.String(), "accepted")
		require.NotContains(t, rec.Body.String(), "could not be decrypted")
	} else {
		require.NotContains(t, rec.Body.String(), "accepted")
	}
}

func writeEncryptedFunctionRejection(w http.ResponseWriter, kind string) {
	if strings.HasPrefix(kind, "http") || kind == "exhausted" {
		w.Header().Set("Content-Type", "application/json")
		status := http.StatusBadRequest
		if kind == "http500" {
			status = http.StatusInternalServerError
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":`+functionOutputError+`}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	if kind == "error" {
		_, _ = io.WriteString(w, "data: "+`{"type":"error","error":`+functionOutputError+`}`+"\n\n")
	} else {
		_, _ = io.WriteString(w, "data: "+`{"type":"response.failed","response":{"error":`+functionOutputError+`}}`+"\n\n")
	}
}
