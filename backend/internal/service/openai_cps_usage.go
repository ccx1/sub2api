package service

// CPS 只改变传输方式，用量字段兼容和计费口径与普通 OpenAI 请求一致。
func extractOpenAICPSUsageFromJSONBytes(body []byte) (OpenAIUsage, bool) {
	return extractOpenAIUsageFromJSONBytes(body)
}
