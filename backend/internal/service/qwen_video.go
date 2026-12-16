package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const wanVideoModel = "wan3.0-video"

// WanVideoUnitPrice snapshots the configured tariff before an upstream task
// can incur a charge. The effective group multiplier is applied at settlement.
func (s *OpenAIGatewayService) WanVideoUnitPrice(ctx context.Context, key *APIKey, model, resolution string) *float64 {
	price := s.resolveOpenAIChannelPricing(ctx, model, key)
	if price == nil || price.Mode != BillingModeVideo {
		return nil
	}
	unit := s.resolver.GetRequestTierPrice(price, resolution)
	if unit <= 0 {
		unit = price.DefaultPerRequestPrice
	}
	if unit <= 0 {
		return nil
	}
	return &unit
}

func (s *OpenAIGatewayService) forwardWanVideo(ctx context.Context, c *gin.Context, account *Account, endpoint GrokMediaEndpoint, taskID, upstreamID string, body []byte, info GrokMediaRequestInfo) (*OpenAIForwardResult, *OpenAIVideoCreation, error) {
	protocol := account.GetCredential("qwen_video_protocol")
	if protocol == "" {
		protocol = "openai"
	}
	if protocol != "openai" && protocol != "dashscope" && protocol != "fixed_duration" {
		return nil, nil, errors.New("unsupported Qwen video protocol")
	}
	native := protocol == "dashscope"
	base, err := s.validateUpstreamBaseURL(account.GetCredential("base_url"))
	if err != nil {
		return nil, nil, err
	}
	target, err := url.Parse(buildOpenAIEndpointURL(base, "/v1/videos"))
	if err != nil {
		return nil, nil, err
	}
	result := &OpenAIForwardResult{ResponseID: taskID}
	method := http.MethodGet
	if native {
		root := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(strings.TrimRight(base, "/"), "/compatible-mode/v1"), "/api/v1"), "/v1")
		target, err = url.Parse(root + "/api/v1/services/aigc/video-generation/video-synthesis")
		if err != nil {
			return nil, nil, err
		}
	}
	if endpoint == OpenAIVideoEndpointCreate {
		method = http.MethodPost
		input, _, err := parseWanCreate(body)
		if err != nil {
			return nil, nil, err
		}
		result.Model, result.BillingModel, result.UpstreamModel = info.Model, info.Model, account.GetMappedModel(info.Model)
		if result.UpstreamModel != wanVideoModel {
			return nil, nil, errors.New("wan video requires the wan3.0-video model mapping")
		}
		input.Model = result.UpstreamModel
		if protocol == "openai" {
			body, err = sjson.SetBytes(body, "model", result.UpstreamModel)
			if err != nil {
				return nil, nil, err
			}
		}
		if protocol == "fixed_duration" {
			if input.Parameters.Audio != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "This supplier does not support the audio switch"}})
				return nil, nil, errors.New("unsupported audio switch")
			}
			for _, media := range input.Input.Media {
				if media.Type == "reference_video" {
					c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "This video supplier does not report reference video usage"}})
					return nil, nil, errors.New("unmetered reference video")
				}
			}
			// The supplier omits metering on completion. Send the exact duration and tier from the admission quote.
			body, err = input.fixedDurationBody()
			if err != nil {
				return nil, nil, err
			}
		}
		result.VideoResolution, result.VideoDurationSeconds = info.Resolution, info.DurationSeconds
		if native {
			body, err = json.Marshal(input)
			if err != nil {
				return nil, nil, err
			}
		}
	} else {
		if err := validateUpstreamPathSegment("Wan task ID", upstreamID); err != nil {
			return nil, nil, err
		}
		if native {
			target.Path = strings.TrimSuffix(target.Path, "/services/aigc/video-generation/video-synthesis") + "/tasks/" + upstreamID
		} else {
			target.Path += "/" + upstreamID
		}
	}
	token := strings.TrimSpace(account.GetCredential("api_key"))
	if token == "" {
		return nil, nil, errors.New("missing Wan API key")
	}
	req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(ctx), method, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		if native {
			req.Header.Set("X-DashScope-Async", "enable")
		}
	}
	proxy := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxy = account.Proxy.URL()
	}
	start := time.Now()
	resp, err := s.doOpenAIUpstream(req, proxy, account)
	if err != nil {
		return nil, nil, errors.New("wan upstream transport failed")
	}
	defer func() { _ = resp.Body.Close() }()
	result.Duration = time.Since(start)
	SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, result.Duration.Milliseconds())
	raw, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode >= 400 {
		c.JSON(resp.StatusCode, gin.H{"error": gin.H{"type": "upstream_error", "message": "Wan upstream rejected the request"}})
		return nil, nil, fmt.Errorf("wan upstream HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode >= 300 || !gjson.ValidBytes(raw) {
		return nil, nil, errors.New("invalid Wan response")
	}
	if protocol == "fixed_duration" && endpoint != OpenAIVideoEndpointCreate {
		raw, err = wanFixedDurationReceipt(raw, info)
		if err != nil {
			return nil, nil, err
		}
	}
	view, err := parseWanTask(raw, native)
	if err != nil {
		return nil, nil, err
	}
	c.Header("Cache-Control", "private, no-store")
	if endpoint == OpenAIVideoEndpointCreate {
		result.ResponseID = openAIVideoTaskPrefix + uuid.NewString()
		view.ID = result.ResponseID
		// Status and content are released only after a bound lookup settles the job.
		view.Status = "queued"
		view.URL = ""
		view.BilledSeconds = 0
		body, err := json.Marshal(view)
		if err != nil {
			return nil, nil, fmt.Errorf("encode Wan task acknowledgement: %w", err)
		}
		return result, &OpenAIVideoCreation{UpstreamTaskID: view.upstreamID, ConnectionFingerprint: OpenAIVideoAccountFingerprint(account), WriteResponse: func() {
			c.Header("Content-Length", strconv.Itoa(len(body)))
			c.Data(http.StatusOK, "application/json; charset=utf-8", body)
		}}, nil
	}
	if view.upstreamID != upstreamID {
		return nil, nil, errors.New("wan returned a different task")
	}
	view.ID = taskID
	if view.Status == "completed" {
		result.VideoCount = 1
		result.VideoDurationSeconds = int(math.Ceil(view.BilledSeconds))
		if info.Resolution != "" && info.Resolution != view.Resolution {
			return nil, nil, errors.New("completed Wan resolution differs from accepted quote")
		}
		result.WanBilledSeconds = view.BilledSeconds
		result.VideoResolution = view.Resolution
	}
	if endpoint == OpenAIVideoEndpointContent {
		if view.Status != "completed" {
			c.JSON(http.StatusConflict, gin.H{"error": gin.H{"message": "Video is not ready"}})
			return result, nil, nil
		}
		c.Header("Location", view.URL)
		c.Status(http.StatusTemporaryRedirect)
	} else {
		if view.Status == "completed" {
			view.URL = grokMediaContentProxyURL(c, taskID)
		}
		c.JSON(http.StatusOK, view)
	}
	return result, nil, nil
}
