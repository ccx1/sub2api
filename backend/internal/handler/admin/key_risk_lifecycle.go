package admin

func (h *SettingHandler) StopKeyRisk() {
	if h != nil && h.keyRisk != nil {
		h.keyRisk.Stop()
	}
}
