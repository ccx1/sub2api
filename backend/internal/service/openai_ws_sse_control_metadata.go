package service

const (
	openAIWSSSEMetadataMaxEvents = 8
	openAIWSSSEMetadataMaxBytes  = 64 << 10
)

func isOpenAIWSSSEControlMetadata(eventType string) bool {
	return eventType == "codex.rate_limits" || eventType == "codex.response.metadata"
}
