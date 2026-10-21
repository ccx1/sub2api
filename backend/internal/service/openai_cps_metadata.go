package service

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

var openAICPSIdentityFields = []string{"authorization", "Authorization", "cookie", "Cookie", "chatgpt-account-id", "chatgpt_account_id", "chatgptAccountId", "account_id", "accountId", "user_id", "userId", "chatgpt_user_id", "chatgptUserId", "access_token", "accessToken", "session_token", "sessionToken", "refresh_token", "refreshToken", "id_token", "idToken", "token", "cookies", "cookie_header", "cookieHeader", "cf_clearance"}
var openAICPSInstallationFields = []string{"installation_id", "installationId", "x-codex-installation-id"}
var openAICPSTurnFields = []string{"turnState", "turn_state", "x-codex-turn-state"}
var openAICPSTurnMetadataFields = []string{"turnMetadata", "turn_metadata", "x-codex-turn-metadata"}
var openAICPSAccountBoundStateFields = []string{"previous_response_id", "previousResponseId", "response_id", "responseId", "conversation"}

func openAICPSInstallationID(a *Account) string {
	// 适配原版账号持久化 UUID：使用本地账号和上游账号身份稳定派生，避免借用客户端安装身份。
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("sub2api/cps/"+strconv.FormatInt(a.ID, 10)+"/"+a.GetCredential("chatgpt_account_id"))).String()
}

func (s *OpenAIGatewayService) openAICPSAccountStateKnown(c *gin.Context, a *Account, body []byte) bool {
	if id := gjson.GetBytes(body, "previous_response_id").String(); id != "" {
		_, err := s.openAICPSContinuationFor(c, a, body)
		return err == nil
	}
	raw, ok := s.openaiCodexTurnStateOrigins.Load(openAICodexTurnStateSeed(c))
	if !ok {
		return false
	}
	origin, ok := raw.(openAICodexTurnStateOrigin)
	return ok && origin.accountID == a.ID && time.Now().Before(origin.expiresAt)
}

func (s *OpenAIGatewayService) scopeOpenAICPSBody(c *gin.Context, a *Account, body []byte) ([]byte, error) {
	same := s.openAICPSAccountStateKnown(c, a, body)
	installation := openAICPSInstallationID(a)
	var err error
	fields := make(map[string]gjson.Result)
	gjson.ParseBytes(body).ForEach(func(key, value gjson.Result) bool { fields[key.String()] = value; return true })
	metadataFields := make(map[string]gjson.Result)
	fields["client_metadata"].ForEach(func(key, value gjson.Result) bool { metadataFields[key.String()] = value; return true })
	for _, prefix := range []string{"", "client_metadata."} {
		currentFields := fields
		if prefix != "" {
			currentFields = metadataFields
		}
		if prefix != "" && !fields["client_metadata"].IsObject() {
			continue
		}
		for _, key := range openAICPSIdentityFields {
			if _, exists := currentFields[key]; !same && exists {
				body, err = sjson.DeleteBytes(body, prefix+key)
				if err != nil {
					return nil, err
				}
			}
		}
		for _, key := range openAICPSInstallationFields {
			if currentFields[key].Exists() {
				if currentFields[key].String() == installation {
					continue
				}
				body, err = sjson.SetBytes(body, prefix+key, installation)
				if err != nil {
					return nil, err
				}
			}
		}
		for _, key := range openAICPSTurnFields {
			if _, exists := currentFields[key]; !same && exists {
				body, err = sjson.DeleteBytes(body, prefix+key)
				if err != nil {
					return nil, err
				}
			}
		}
		if !same {
			for _, key := range openAICPSAccountBoundStateFields {
				if _, exists := currentFields[key]; !exists {
					continue
				}
				body, err = sjson.DeleteBytes(body, prefix+key)
				if err != nil {
					return nil, err
				}
			}
		}
		if _, exists := currentFields["parent_response_id"]; !same && prefix != "" && exists {
			body, err = sjson.DeleteBytes(body, prefix+"parent_response_id")
			if err != nil {
				return nil, err
			}
		}
		for _, key := range openAICPSTurnMetadataFields {
			value := currentFields[key]
			if value.Type != gjson.String {
				continue
			}
			metadata, keep := scopeOpenAICPSTurnMetadata(value.String(), installation, same)
			if keep {
				body, err = sjson.SetBytes(body, prefix+key, metadata)
			} else {
				body, err = sjson.DeleteBytes(body, prefix+key)
			}
			if err != nil {
				return nil, err
			}
		}
	}
	metadata := gjson.GetBytes(body, "client_metadata")
	if !metadata.Exists() || metadata.IsObject() {
		if metadata.Get("x-codex-installation-id").String() == installation {
			return body, nil
		}
		return sjson.SetBytes(body, "client_metadata.x-codex-installation-id", installation)
	}
	return body, nil
}

func scopeOpenAICPSTurnMetadata(raw, installation string, same bool) (string, bool) {
	if !gjson.Valid(raw) || !gjson.Parse(raw).IsObject() {
		return raw, same
	}
	if !same {
		for _, key := range append(append([]string{}, openAICPSIdentityFields...), openAICPSTurnFields...) {
			raw, _ = sjson.Delete(raw, key)
		}
		for _, key := range append(append([]string{}, openAICPSTurnMetadataFields...), "previous_response_id", "previousResponseId", "response_id", "responseId", "conversation") {
			raw, _ = sjson.Delete(raw, key)
		}
	}
	for _, key := range openAICPSInstallationFields {
		if gjson.Get(raw, key).Exists() {
			raw, _ = sjson.Set(raw, key, installation)
		}
	}
	return openAICPSASCIIJSON(raw), true
}

func openAICPSASCIIJSON(raw string) string {
	var result strings.Builder
	for _, r := range raw {
		if r < 128 {
			result.WriteRune(r)
			continue
		}
		for _, unit := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&result, "\\u%04x", unit)
		}
	}
	return result.String()
}

func (s *OpenAIGatewayService) scopeOpenAICPSHeaders(c *gin.Context, a *Account, h http.Header, payload ...[]byte) {
	body := openAICPSRequestBody(c, nil)
	if len(payload) > 0 {
		body = payload[0]
	}
	known := s.openAICPSAccountStateKnown(c, a, body)
	if !known {
		h.Del(openAICodexTurnStateHeader)
	}
	if value := h.Get("x-codex-turn-metadata"); value != "" {
		metadata, keep := scopeOpenAICPSTurnMetadata(value, openAICPSInstallationID(a), known)
		if keep {
			h.Set("x-codex-turn-metadata", metadata)
		} else {
			h.Del("x-codex-turn-metadata")
		}
	}
	if h.Get("x-client-request-id") == "" {
		value := h.Get("thread-id")
		if value == "" {
			value = h.Get("session-id")
		}
		if value == "" {
			value = uuid.NewString()
		}
		h.Set("x-client-request-id", value)
	}
}

func projectOpenAICPSWSMetadata(body []byte, h http.Header) ([]byte, error) {
	metadata := gjson.GetBytes(body, "client_metadata")
	if metadata.Exists() && !metadata.IsObject() {
		return body, nil
	}
	current := extractOpenAICPSWSFrameContext(body)
	var err error
	if current.turnStatePresent {
		body, err = sjson.SetBytes(body, "client_metadata.x-codex-turn-state", current.TurnState)
	} else if state := h.Get("x-codex-turn-state"); state != "" {
		body, err = sjson.SetBytes(body, "client_metadata.x-codex-turn-state", state)
	} else {
		body, err = sjson.DeleteBytes(body, "client_metadata.x-codex-turn-state")
	}
	if err != nil {
		return nil, err
	}
	// Lite 只使用官方 header 投影键，当前 payload 已有值时保留它（包括非字符串）。
	if !gjson.GetBytes(body, "client_metadata."+openAICPSResponsesLiteMetadataKey).Exists() {
		if lite := h.Get(openAICPSResponsesLiteHeader); lite != "" {
			body, err = sjson.SetBytes(body, "client_metadata."+openAICPSResponsesLiteMetadataKey, lite)
			if err != nil {
				return nil, err
			}
		}
	}
	return sjson.SetBytes(body, "client_metadata.x-codex-ws-stream-request-start-ms", strconv.FormatInt(time.Now().UnixMilli(), 10))
}

func openAICPSMetadataHeader(body []byte, key string) string {
	value := gjson.GetBytes(body, "client_metadata."+key)
	if value.Type == gjson.String {
		return value.String()
	}
	return ""
}
