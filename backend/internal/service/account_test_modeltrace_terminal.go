package service

import "github.com/tidwall/gjson"

func modelTraceResponseRejected(raw string) bool {
	response := gjson.Get(raw, "response")
	if status := response.Get("status").String(); status != "" && status != "completed" {
		return true
	}
	rejected := false
	response.Get("output").ForEach(func(_, item gjson.Result) bool {
		if item.Get("type").String() == "refusal" || item.Get("content.#(type==\"refusal\")").Exists() {
			rejected = true
		}
		return !rejected
	})
	return rejected
}
