package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	OpenAIVideoEndpointCreate      GrokMediaEndpoint        = "openai_video_create"
	OpenAIVideoEndpointStatus      GrokMediaEndpoint        = "openai_video_status"
	OpenAIVideoEndpointContent     GrokMediaEndpoint        = "openai_video_content"
	OpenAIEndpointCapabilityVideos OpenAIEndpointCapability = "videos"
	openAIVideoTaskPrefix                                   = "video_proxy_"
)

func (e GrokMediaEndpoint) IsOpenAIVideo() bool {
	return e == OpenAIVideoEndpointCreate || e == OpenAIVideoEndpointStatus || e == OpenAIVideoEndpointContent
}

func IsOpenAIVideoTaskID(id string) bool {
	raw, ok := strings.CutPrefix(id, openAIVideoTaskPrefix)
	if !ok || len(raw) != 36 {
		return false
	}
	_, err := uuid.Parse(raw)
	return err == nil
}

// 只有与已验证任务号一致的字段才是别名；独立追踪号和元数据保持原值。
func rewriteOpenAIVideoTask(body []byte, upstreamID, publicID, contentURL string) ([]byte, error) {
	root := gjson.ParseBytes(body)
	for _, prefix := range []string{"", "data."} {
		obj := root
		if prefix != "" {
			obj = root.Get("data")
			if !obj.IsObject() {
				continue
			}
		}
		for _, key := range []string{"id", "task_id", "request_id", "url", "status_url", "poll_url", "task_url"} {
			value := obj.Get(key)
			if value.Type != gjson.String {
				continue
			}
			replacement := publicID
			if key == "id" || key == "task_id" || key == "request_id" {
				if value.Str != upstreamID {
					continue
				}
			} else {
				u, err := url.Parse(value.Str)
				if err != nil || contentURL == "" {
					continue
				}
				path := strings.TrimSuffix(u.Path, "/")
				if !strings.HasSuffix(path, "/videos/"+upstreamID) && !strings.HasSuffix(path, "/videos/generations/"+upstreamID) {
					continue
				}
				replacement = strings.TrimSuffix(contentURL, "/content")
			}
			var err error
			body, err = sjson.SetBytes(body, prefix+key, replacement)
			if err != nil {
				return nil, err
			}
		}
	}
	return rewriteGrokMediaVideoContentURLs(body, upstreamID, contentURL), nil
}

func (s *OpenAIGatewayService) HasOpenAIVideoAccount(ctx context.Context, groupID *int64, platform string) (bool, error) {
	accounts, err := s.listSchedulableAccounts(ctx, groupID, platform)
	if err != nil {
		return false, err
	}
	for i := range accounts {
		if accounts[i].SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideos) {
			return true, nil
		}
	}
	return false, nil
}

func (r *OpenAIForwardResult) VideoBillingDuration() int {
	if IsOpenAIVideoTaskID(r.ResponseID) && r.VideoDurationSeconds > 0 {
		return r.VideoDurationSeconds
	}
	return NormalizeVideoBillingDurationSecondsOrDefault(r.VideoDurationSeconds)
}

// OpenAIVideoCreation defers the acknowledgement until the task binding and
// billing snapshot are saved. A client may start polling as soon as it has an ID.
type OpenAIVideoCreation struct {
	UpstreamTaskID        string
	ConnectionFingerprint string
	WriteResponse         func()
}

// OpenAIVideoAccountFingerprint 仅绑定影响任务归属的连接字段，不保存凭据原文。
func OpenAIVideoAccountFingerprint(account *Account) string {
	if account == nil {
		return ""
	}
	value := strings.Join([]string{account.Platform, account.GetCredential("base_url"), account.GetCredential("api_key"), account.GetCredential("qwen_video_protocol")}, "\x00")
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

type openAIVideoBindingKey struct{}

func WithOpenAIVideoBinding(ctx context.Context, fingerprint string) context.Context {
	return context.WithValue(ctx, openAIVideoBindingKey{}, fingerprint)
}

func (s *OpenAIGatewayService) ForwardOpenAIVideo(
	ctx context.Context, c *gin.Context, account *Account, endpoint GrokMediaEndpoint,
	taskID, upstreamTaskID string, body []byte, contentType string, info GrokMediaRequestInfo,
) (*OpenAIForwardResult, *OpenAIVideoCreation, error) {
	if account == nil {
		return nil, nil, fmt.Errorf("video account is required")
	}
	if err := validateSharedPoolMediaBilling(account, endpoint); err != nil {
		return nil, nil, err
	}
	latest, admissionErr := s.admitOpenAITurn(ctx, c, account, info.Model)
	if admissionErr != nil {
		return nil, nil, admissionErr
	}
	account = latest
	if bound, _ := ctx.Value(openAIVideoBindingKey{}).(string); bound != "" && bound != OpenAIVideoAccountFingerprint(account) {
		return nil, nil, fmt.Errorf("video account connection changed after task creation")
	}
	if err := CheckUpstreamModeration(ctx, c, account); err != nil {
		return nil, nil, err
	}
	if !endpoint.IsOpenAIVideo() || !account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideos) {
		return nil, nil, fmt.Errorf("OpenAI Videos requires an enabled API Key account")
	}
	if account.Platform == PlatformQwen {
		return s.forwardWanVideo(ctx, c, account, endpoint, taskID, upstreamTaskID, body, info)
	}
	base, err := s.validateUpstreamBaseURL(account.GetCredential("base_url"))
	if err != nil {
		return nil, nil, err
	}
	upstreamEndpoint := "/v1/videos"
	if endpoint == OpenAIVideoEndpointCreate {
		upstreamEndpoint, err = openAIVideoCreatePath(account)
		if err != nil {
			return nil, nil, err
		}
	}
	target, err := url.Parse(buildOpenAIEndpointURL(base, upstreamEndpoint))
	if err != nil {
		return nil, nil, err
	}
	result := &OpenAIForwardResult{ResponseID: taskID}
	method := http.MethodGet
	if endpoint == OpenAIVideoEndpointCreate {
		method = http.MethodPost
		result.Model, result.BillingModel = info.Model, info.Model
		result.UpstreamModel = account.GetMappedModel(info.Model)
		result.VideoResolution, result.VideoDurationSeconds = info.Resolution, info.DurationSeconds
		if result.UpstreamModel != info.Model {
			body, contentType, err = rewriteOpenAIImagesModel(body, contentType, result.UpstreamModel)
			if err != nil {
				return nil, nil, err
			}
		}
	} else {
		if err := validateUpstreamPathSegment("video task ID", upstreamTaskID); err != nil {
			return nil, nil, err
		}
		target.Path += "/" + upstreamTaskID
		if endpoint == OpenAIVideoEndpointContent {
			target.Path += "/content"
		}
	}
	token := strings.TrimSpace(account.GetCredential("api_key"))
	if token == "" {
		return nil, nil, fmt.Errorf("OpenAI Videos account missing api_key")
	}

	start := time.Now()
	req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(ctx), method, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		if contentType == "" {
			contentType = "application/json"
		}
		req.Header.Set("Content-Type", contentType)
	}
	if endpoint == OpenAIVideoEndpointContent {
		req.Header.Set("Accept", "video/*, application/octet-stream")
		if value := c.GetHeader("Range"); value != "" {
			req.Header.Set("Range", value)
		}
	}
	proxy := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxy = account.Proxy.URL()
	}
	SetActualOpenAIUpstreamEndpoint(c, upstreamEndpoint)
	resp, err := s.doOpenAIUpstream(req, proxy, account)
	SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, time.Since(start).Milliseconds())
	if err != nil {
		// The relay may already have accepted a paid job. Do not retry the POST.
		return nil, nil, fmt.Errorf("OpenAI Videos upstream transport failed")
	}
	defer func() { _ = resp.Body.Close() }()
	result.Duration, result.ResponseHeaders = time.Since(start), resp.Header.Clone()
	c.Header("Cache-Control", "private, no-store")
	if endpoint == OpenAIVideoEndpointContent {
		switch resp.StatusCode {
		case http.StatusOK, http.StatusPartialContent:
			mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
			if !strings.HasPrefix(mediaType, "video/") && mediaType != "application/octet-stream" {
				return nil, nil, fmt.Errorf("invalid OpenAI Videos content type")
			}
			result.VideoCount = 1
			return result, nil, writeGrokMediaContentResponse(c, resp)
		case http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect:
			location, err := resp.Location()
			if err != nil || location.Scheme != "https" || location.Hostname() == "" || location.User != nil {
				return nil, nil, fmt.Errorf("invalid OpenAI Videos content redirect")
			}
			// Do not follow the redirect with the upstream API key.
			c.Header("Location", location.String())
			c.Status(resp.StatusCode)
			result.VideoCount = 1
			return result, nil, nil
		}
	}
	responseBody, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode >= 400 {
		code := extractUpstreamErrorCode(responseBody)
		switch code {
		case "quota_exhausted", "rate_limit_exceeded", "insufficient_quota", "context_length_exceeded",
			"model_not_found", "invalid_request_error", "content_policy_violation", "invalid_api_key":
		default:
			code = ""
		}
		writeGrokMediaErrorResponse(c, resp.StatusCode, "upstream_error", "Video upstream rejected the request", code)
		return nil, nil, fmt.Errorf("OpenAI Videos upstream status %d", resp.StatusCode)
	}
	if resp.StatusCode >= 300 || endpoint == OpenAIVideoEndpointContent ||
		!gjson.ValidBytes(responseBody) || !gjson.ParseBytes(responseBody).IsObject() {
		return nil, nil, fmt.Errorf("invalid OpenAI Videos response")
	}

	id := gjson.GetBytes(responseBody, "id")
	if id.Type != gjson.String || id.String() != strings.TrimSpace(id.String()) || validateUpstreamPathSegment("video task ID", id.String()) != nil {
		return nil, nil, fmt.Errorf("invalid OpenAI Videos task ID")
	}
	if endpoint == OpenAIVideoEndpointCreate {
		result.ResponseID = openAIVideoTaskPrefix + uuid.NewString()
		upstreamTaskID = id.String()
	} else if id.String() != upstreamTaskID {
		return nil, nil, fmt.Errorf("OpenAI Videos returned a different task ID")
	}

	contentURL := grokMediaContentProxyURL(c, result.ResponseID)
	responseBody, err = rewriteOpenAIVideoTask(responseBody, upstreamTaskID, result.ResponseID, contentURL)
	if err != nil {
		return nil, nil, err
	}
	for _, field := range []string{"url", "metadata.url", "download_url", "video_url"} {
		if value := gjson.GetBytes(responseBody, field); value.Type == gjson.String && strings.TrimSpace(value.String()) != "" && value.Str != strings.TrimSuffix(contentURL, "/content") {
			responseBody, err = sjson.SetBytes(responseBody, field, contentURL)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	resp.Header.Del("Content-Length")
	if resp.Header.Get("Location") != "" {
		resp.Header.Set("Location", strings.TrimSuffix(contentURL, "/content"))
	}
	if endpoint == OpenAIVideoEndpointCreate {
		// 即时完成的供应商也必须经绑定后的查询结算，创建响应不泄露原始下载地址。
		responseBody, err = sjson.SetBytes(responseBody, "status", "queued")
		if err != nil {
			return nil, nil, err
		}
		return result, &OpenAIVideoCreation{
			UpstreamTaskID:        upstreamTaskID,
			ConnectionFingerprint: OpenAIVideoAccountFingerprint(account),
			WriteResponse:         func() { writeGrokMediaResponse(c, resp, responseBody, s.responseHeaderFilter) },
		}, nil
	}
	if gjson.GetBytes(responseBody, "status").String() == "completed" {
		result.VideoCount = 1
	}
	writeGrokMediaResponse(c, resp, responseBody, s.responseHeaderFilter)
	return result, nil, nil
}
