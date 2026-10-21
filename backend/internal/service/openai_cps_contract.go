package service

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// 只适配原版 CPS 已确认的 Codex 合同，不递归清洗工具 schema 或未知字段。
func normalizeOpenAICPSBody(body []byte) ([]byte, error) {
	if !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return nil, fmt.Errorf("CPS request body must be a JSON object")
	}
	var err error
	if !gjson.GetBytes(body, "store").Exists() {
		body, err = sjson.SetBytes(body, "store", false)
		if err != nil {
			return nil, err
		}
	}
	input := gjson.GetBytes(body, "input")
	if input.Type == gjson.String {
		message := []map[string]any{{"type": "message", "role": "user", "content": []map[string]any{{"type": "input_text", "text": input.String()}}}}
		encoded, _ := json.Marshal(message)
		body, err = sjson.SetRawBytes(body, "input", encoded)
		if err != nil {
			return nil, err
		}
	}
	var items []gjson.Result
	if input = gjson.GetBytes(body, "input"); input.IsArray() {
		items = input.Array()
	}
	for index, item := range items {
		prefix := "input." + strconv.Itoa(index) + "."
		if item.Get("type").String() == "message" && item.Get("role").String() == "system" {
			body, err = sjson.SetBytes(body, prefix+"role", "developer")
		} else if item.Get("type").String() == "reasoning" {
			body, err = sjson.DeleteBytes(body, prefix+"status")
			encrypted := item.Get("encrypted_content")
			if err == nil && encrypted.Type == gjson.String && strings.TrimSpace(encrypted.String()) != "" && item.Get("content").IsArray() && len(item.Get("content").Array()) > 0 {
				body, err = sjson.DeleteBytes(body, prefix+"content")
			}
		}
		if err != nil {
			return nil, err
		}
	}
	for _, field := range []string{"max_output_tokens", "temperature", "prompt_cache_retention"} {
		body, err = sjson.DeleteBytes(body, field)
		if err != nil {
			return nil, err
		}
	}
	return body, nil
}
