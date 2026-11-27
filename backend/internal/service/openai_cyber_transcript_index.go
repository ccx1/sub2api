package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

// CyberSessionTranscriptBlock is a cumulative history-prefix key together with
// the number of history items it covers. Recording the length lets lookups
// recompute exactly that prefix, so long or padded continuations stay exact.
type CyberSessionTranscriptBlock struct {
	Key    string
	Length int
}

// CyberSessionTranscriptBlocks returns the exact full-history block followed
// by an optional rewrite-tolerant block ending before the latest user turn.
// The latter requires model-generated history so shared first-turn templates
// cannot block unrelated conversations.
func CyberSessionTranscriptBlocks(apiKeyID int64, body []byte) []CyberSessionTranscriptBlock {
	var full, preLatestUser CyberSessionTranscriptBlock
	// This is an entropy heuristic, not provenance proof: authenticated
	// server-side history would be required to distinguish fixed few-shot
	// assistant items perfectly.
	hasModelGeneratedItem := false
	walkOpenAICyberTranscript(apiKeyID, body, func(item gjson.Result, length int, prefixKey func() string) bool {
		if openAICyberTranscriptItemStartsUserTurn(item) && hasModelGeneratedItem && full.Length > 0 {
			preLatestUser = full
		}
		full = CyberSessionTranscriptBlock{Key: prefixKey(), Length: length}
		if openAICyberTranscriptItemIsModelGenerated(item) {
			hasModelGeneratedItem = true
		}
		return true
	})
	if full.Length == 0 {
		return nil
	}
	blocks := []CyberSessionTranscriptBlock{full}
	if preLatestUser.Length > 0 {
		blocks = append(blocks, preLatestUser)
	}
	return blocks
}

// cyberSessionTranscriptKeysAt recomputes the transcript prefix keys at the
// recorded block lengths, in ascending length order. Lengths beyond the
// request history cannot match and are skipped.
func cyberSessionTranscriptKeysAt(apiKeyID int64, body []byte, lengths []int) []string {
	wanted := make(map[int]struct{}, len(lengths))
	maxLength := 0
	for _, length := range lengths {
		if length > 0 {
			wanted[length] = struct{}{}
			maxLength = max(maxLength, length)
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	keys := make([]string, 0, len(wanted))
	walkOpenAICyberTranscript(apiKeyID, body, func(_ gjson.Result, length int, prefixKey func() string) bool {
		if _, ok := wanted[length]; ok {
			keys = append(keys, prefixKey())
		}
		return length < maxLength
	})
	return keys
}

// walkOpenAICyberTranscript hashes model-visible history cumulatively and calls
// visit after each item with the 1-based prefix length. prefixKey returns the
// key of the prefix ending at that item and is only valid during the call.
// Returning false from visit stops the walk.
func walkOpenAICyberTranscript(apiKeyID int64, body []byte, visit func(item gjson.Result, length int, prefixKey func() string) bool) {
	if len(body) == 0 {
		return
	}
	root := openAIRequestPayloadView(body)
	if !root.Exists() || !root.IsObject() {
		return
	}

	h := sha256.New()
	_, _ = h.Write([]byte("cyber-transcript:v3|api_key="))
	_, _ = h.Write([]byte(strconv.FormatInt(apiKeyID, 10)))
	// Model and tool definitions are request configuration rather than history.
	// Root instructions remain model-visible context and participate in identity.
	for _, field := range []string{"instructions"} {
		v := root.Get(field)
		if !v.Exists() || (v.Type == gjson.String && strings.TrimSpace(v.String()) == "") {
			continue
		}
		canonical := normalizeCompatSeedJSON(json.RawMessage(v.Raw))
		if v.Type == gjson.String {
			canonical = v.String()
		}
		_, _ = h.Write([]byte("|"))
		_, _ = h.Write([]byte(field))
		_, _ = h.Write([]byte("="))
		_, _ = h.Write([]byte(canonical))
	}

	prefixKey := func() string { return hex.EncodeToString(h.Sum(nil)) }
	length := 0
	feed := func(_, item gjson.Result) bool {
		canonical := item.Raw
		switch item.Type {
		case gjson.String:
			encoded, _ := json.Marshal(item.String())
			canonical = string(encoded)
		case gjson.JSON:
			canonical = normalizeCompatSeedJSON(json.RawMessage(item.Raw))
		}
		if strings.TrimSpace(canonical) == "" {
			return true
		}
		_, _ = h.Write([]byte("|item="))
		_, _ = h.Write([]byte(canonical))
		length++
		return visit(item, length, prefixKey)
	}

	if messages := root.Get("messages"); messages.Exists() {
		if messages.IsArray() {
			messages.ForEach(feed)
		}
		return
	}
	input := root.Get("input")
	if input.IsArray() {
		input.ForEach(feed)
		return
	}
	if input.Type == gjson.String && strings.TrimSpace(input.String()) != "" {
		feed(gjson.Result{}, input)
	}
}
