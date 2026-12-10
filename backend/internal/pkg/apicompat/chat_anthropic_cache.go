package apicompat

import (
	"encoding/json"
	"strings"
)

func preserveAnthropicToolCacheContent(item *ResponsesInputItem, raw json.RawMessage) {
	var parts []ChatContentPart
	if json.Unmarshal(raw, &parts) != nil {
		return
	}
	hasCache := false
	for _, part := range parts {
		hasCache = hasCache || part.CacheControl != nil
	}
	if !hasCache {
		return
	}
	converted := convertChatContentPartsToResponsesWithCacheControl(parts, true)
	item.outputRaw, _ = json.Marshal(converted)
}

func responsesSystemCacheBlocks(raw json.RawMessage) []AnthropicContentBlock {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if text == "" {
			return nil
		}
		return []AnthropicContentBlock{{Type: "text", Text: text}}
	}
	var parts []ResponsesContentPart
	if json.Unmarshal(raw, &parts) != nil {
		return nil
	}
	var blocks []AnthropicContentBlock
	for _, part := range parts {
		if (part.Type == "input_text" || part.Type == "output_text" || part.Type == "text") && part.Text != "" {
			blocks = append(blocks, AnthropicContentBlock{Type: "text", Text: part.Text, CacheControl: part.CacheControl})
		}
	}
	return blocks
}

func marshalAnthropicSystemCache(parts []string, blocks []AnthropicContentBlock) json.RawMessage {
	for _, block := range blocks {
		if block.CacheControl != nil {
			raw, _ := json.Marshal(blocks)
			return raw
		}
	}
	if len(parts) == 0 {
		return nil
	}
	raw, _ := json.Marshal(strings.Join(parts, "\n\n"))
	return raw
}
