package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"mime"
	"net/url"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

type wanMedia struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}
type wanCreate struct {
	Model string `json:"model"`
	Input struct {
		Prompt string     `json:"prompt"`
		Media  []wanMedia `json:"media,omitempty"`
	} `json:"input"`
	Parameters struct {
		Resolution string `json:"resolution"`
		Duration   int    `json:"duration"`
		Ratio      string `json:"ratio,omitempty"`
		Audio      *bool  `json:"audio,omitempty"`
	} `json:"parameters"`
}

// The fixed-duration supplier rejects null media and an empty aspect ratio.
func (input wanCreate) fixedDurationBody() ([]byte, error) {
	payload := map[string]any{"model": input.Model, "prompt": input.Input.Prompt, "duration": input.Parameters.Duration, "resolution": input.Parameters.Resolution}
	if len(input.Input.Media) > 0 {
		payload["media"] = input.Input.Media
	}
	if input.Parameters.Ratio != "" {
		payload["aspect_ratio"] = input.Parameters.Ratio
	}
	return json.Marshal(payload)
}

// ParseWanVideoRequest accepts the gateway video JSON contract and normalizes the
// exact prompt and reference images forwarded to the moderation service.
func ParseWanVideoRequest(contentType string, body []byte) (GrokMediaRequestInfo, error) {
	var info GrokMediaRequestInfo
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil || mt != "application/json" {
		return info, errors.New("wan video requires application/json")
	}
	_, info, err = parseWanCreate(body)
	return info, err
}
func parseWanCreate(body []byte) (wanCreate, GrokMediaRequestInfo, error) {
	var out wanCreate
	var info GrokMediaRequestInfo
	var in struct {
		Model      string      `json:"model"`
		Prompt     string      `json:"prompt"`
		Seconds    json.Number `json:"seconds"`
		Duration   json.Number `json:"duration"`
		Resolution string      `json:"resolution"`
		Size       string      `json:"size"`
		Ratio      string      `json:"aspect_ratio"`
		Audio      *bool       `json:"audio"`
		Media      []wanMedia  `json:"media"`
	}
	object := gjson.ParseBytes(body)
	if err := validateOpenAIVideoJSONFields(object, "model", "prompt", "seconds", "duration", "resolution", "size", "aspect_ratio", "audio", "media"); err != nil {
		return out, info, err
	}
	for _, ref := range object.Get("media").Array() {
		if err := validateOpenAIVideoJSONFields(ref, "type", "url"); err != nil {
			return out, info, err
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if !json.Valid(body) || decoder.Decode(&in) != nil || strings.TrimSpace(in.Model) == "" || strings.TrimSpace(in.Prompt) == "" {
		return out, info, errors.New("invalid Wan video request: supply model and prompt")
	}
	seconds := in.Seconds
	if seconds == "" {
		seconds = in.Duration
	}
	if seconds == "" {
		seconds = "5"
	}
	sec, err := seconds.Int64()
	if err != nil || sec < 2 || sec > 30 || (in.Duration != "" && in.Duration != seconds) {
		return out, info, errors.New("wan duration must be 2 to 30 seconds")
	}
	resolution := strings.ToLower(in.Resolution)
	if in.Size != "" {
		dims := strings.Split(in.Size, "x")
		if len(dims) != 2 {
			return out, info, errors.New("invalid video size")
		}
		w, e1 := strconv.Atoi(dims[0])
		h, e2 := strconv.Atoi(dims[1])
		if e1 != nil || e2 != nil || min(w, h) <= 0 {
			return out, info, errors.New("invalid video size")
		}
		tier, ok := LookupVideoBillingResolution(strconv.Itoa(min(w, h)))
		if !ok || resolution != "" && tier != resolution {
			return out, info, errors.New("size and resolution must agree")
		}
		resolution = tier
		if in.Ratio == "" {
			if w == h {
				in.Ratio = "1:1"
			} else if w > h {
				in.Ratio = "16:9"
			} else {
				in.Ratio = "9:16"
			}
		}
	}
	if resolution == "" {
		resolution = "720p"
	}
	if resolution != "480p" && resolution != "720p" && resolution != "1080p" {
		return out, info, errors.New("unsupported Wan resolution")
	}
	for _, m := range in.Media {
		parsed, err := url.Parse(m.URL)
		if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
			return out, info, errors.New("invalid Wan reference URL")
		}
		switch m.Type {
		case "first_frame", "last_frame", "reference_image":
			info.InputImageURLs = append(info.InputImageURLs, m.URL)
		case "reference_video", "reference_audio":
		default:
			return out, info, errors.New("unsupported Wan reference type")
		}
	}
	switch in.Ratio {
	case "", "adaptive", "16:9", "9:16", "4:3", "3:4", "1:1", "21:9":
	default:
		return out, info, errors.New("unsupported Wan aspect ratio")
	}
	out.Model = in.Model
	out.Input.Prompt = in.Prompt
	out.Input.Media = in.Media
	out.Parameters.Duration = int(sec)
	out.Parameters.Resolution = strings.ToUpper(resolution)
	out.Parameters.Ratio = in.Ratio
	out.Parameters.Audio = in.Audio
	info.Model, info.Prompt, info.Resolution, info.DurationSeconds, info.N = in.Model, in.Prompt, resolution, int(sec), 1
	return out, info, nil
}
