package service

import (
	"crypto/sha256"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const openAIIngressScanKey = "openai.responses.ingress_scan"

// Only retain scalar fields. A Gin context may outlive a request body's memory lease.
type OpenAIResponsesIngressFields struct {
	Model              string
	Stream             bool
	StreamValid        bool
	PreviousResponseID string
	ServiceTierError   error
	hasLegacy          bool
}

type openAIResponsesIngressScan struct {
	fields OpenAIResponsesIngressFields
	digest [sha256.Size]byte
	length int
}

func (s *openAIResponsesIngressScan) matches(body []byte) bool {
	return s != nil && len(body) == s.length && sha256.Sum256(body) == s.digest
}

func openAIIngressScan(c *gin.Context) *openAIResponsesIngressScan {
	if c != nil {
		value, _ := c.Get(openAIIngressScanKey)
		scan, _ := value.(*openAIResponsesIngressScan)
		return scan
	}
	return nil
}

// ReadOpenAIResponsesIngress validates the supplied bytes before caching metadata.
// Digest matching also catches same-length in-place edits by request transforms.
func ReadOpenAIResponsesIngress(c *gin.Context, body []byte) (OpenAIResponsesIngressFields, bool) {
	if cached := openAIIngressScan(c); cached.matches(body) {
		return cached.fields, true
	}
	if !gjson.ValidBytes(body) {
		return OpenAIResponsesIngressFields{}, false
	}
	fields := scanOpenAIResponsesIngress(body)
	if c != nil {
		c.Set(openAIIngressScanKey, &openAIResponsesIngressScan{fields, sha256.Sum256(body), len(body)})
	}
	return fields, true
}

func scanOpenAIResponsesIngress(body []byte) OpenAIResponsesIngressFields {
	fields := OpenAIResponsesIngressFields{StreamValid: true}
	root := parseRawJSONView(body)
	if !root.IsObject() {
		return fields
	}
	var modelSeen, streamSeen, tierSeen, previousSeen bool
	root.ForEach(func(k, v gjson.Result) bool {
		switch k.Str {
		case "model":
			if !modelSeen && v.Type == gjson.String {
				fields.Model = strings.Clone(v.Str)
			}
			modelSeen = true
		case "stream":
			if !streamSeen {
				fields.StreamValid = v.Type == gjson.True || v.Type == gjson.False
				fields.Stream = v.Bool()
			}
			streamSeen = true
		case "service_tier":
			if !tierSeen {
				_, fields.ServiceTierError = validateOpenAIServiceTierResult(v)
			}
			tierSeen = true
		case "previous_response_id":
			if !previousSeen {
				fields.PreviousResponseID = strings.Clone(strings.TrimSpace(v.String()))
			}
			previousSeen = true
		case "messages", "prompt", "commands":
			fields.hasLegacy = true
		}
		return true
	})
	return fields
}
