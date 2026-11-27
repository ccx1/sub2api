package service

import (
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

// A fixed-duration supplier does not return unit counts. Only jobs created
// without input video can use their server-owned submission duration as the charge.
func wanFixedDurationReceipt(raw []byte, info GrokMediaRequestInfo) ([]byte, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	if gjson.GetBytes(raw, "status").String() != "completed" {
		return raw, nil
	}
	if info.DurationSeconds < 2 || info.DurationSeconds > 30 {
		return nil, errors.New("missing fixed-duration task snapshot")
	}
	if _, ok := LookupVideoBillingResolution(info.Resolution); !ok {
		return nil, errors.New("missing fixed-duration task resolution")
	}
	if _, ok := obj["billed_seconds"]; !ok {
		obj["billed_seconds"] = json.RawMessage(strconv.Itoa(info.DurationSeconds))
	}
	if _, ok := obj["resolution"]; !ok {
		b, err := json.Marshal(info.Resolution)
		if err != nil {
			return nil, err
		}
		obj["resolution"] = b
	}
	if _, ok := obj["url"]; !ok {
		for _, name := range []string{"video_url", "result_url"} {
			if v, ok := obj[name]; ok {
				obj["url"] = v
				break
			}
		}
	}
	return json.Marshal(obj)
}

type wanTask struct {
	ID            string  `json:"id"`
	Status        string  `json:"status"`
	URL           string  `json:"url,omitempty"`
	BilledSeconds float64 `json:"billed_seconds,omitempty"`
	Resolution    string  `json:"resolution,omitempty"`
	upstreamID    string
}

func parseWanTask(raw []byte, native bool) (wanTask, error) {
	var t wanTask
	if native {
		d := gjson.ParseBytes(raw)
		t.upstreamID = d.Get("output.task_id").String()
		switch d.Get("output.task_status").String() {
		case "PENDING":
			t.Status = "queued"
		case "RUNNING":
			t.Status = "in_progress"
		case "SUCCEEDED":
			t.Status = "completed"
		case "FAILED", "CANCELED", "UNKNOWN":
			t.Status = "failed"
		}
		if t.Status == "completed" {
			t.URL = d.Get("output.video_url").String()
			t.BilledSeconds = d.Get("usage.duration").Float()
			t.Resolution, _ = LookupVideoBillingResolution(d.Get("usage.SR").String())
		}
	} else {
		if err := json.Unmarshal(raw, &t); err != nil {
			return t, errors.New("invalid video relay response")
		}
		t.upstreamID = t.ID
	}
	if strings.TrimSpace(t.upstreamID) != t.upstreamID || validateUpstreamPathSegment("video task ID", t.upstreamID) != nil {
		return t, errors.New("invalid Wan task ID")
	}
	switch t.Status {
	case "queued", "in_progress", "failed":
		t.URL = ""
		t.BilledSeconds = 0
	case "completed":
		u, err := url.Parse(t.URL)
		_, ok := LookupVideoBillingResolution(t.Resolution)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || !ok || !(t.BilledSeconds > 0 && t.BilledSeconds <= 45) {
			return t, errors.New("invalid completed Wan task or missing usage")
		}
	default:
		return t, errors.New("unknown Wan task state")
	}
	return t, nil
}
