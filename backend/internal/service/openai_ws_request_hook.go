package service

func openAIWSHasRequestHook(hooks *OpenAIWSIngressHooks) bool {
	return hooks != nil && (hooks.BeforeRequestWithClientPayload != nil || hooks.BeforeRequest != nil)
}

func openAIWSBeforeRequest(hooks *OpenAIWSIngressHooks, turn int, body, clientBody []byte, model string) error {
	if hooks == nil {
		return nil
	}
	if hooks.BeforeRequestWithClientPayload != nil {
		return hooks.BeforeRequestWithClientPayload(turn, body, clientBody, model)
	}
	if hooks.BeforeRequest != nil {
		return hooks.BeforeRequest(turn, body, model)
	}
	return nil
}
