package service

import "github.com/gin-gonic/gin"

type openAIWSReadableProviderKey struct{}

const (
	SettingKeyOpenAI400OmitEncryptedHistoryEnabled = "openai_400_omit_encrypted_history_enabled"
	SettingKeyOpenAI409OmitEncryptedHistoryEnabled = "openai_409_omit_encrypted_history_enabled"
	openAI400HistoryDiagnosticKey                  = "openai_400_history_diagnostic"
)

type OpenAI400HistoryDiagnostic struct {
	Applied  bool   `json:"applied"`
	After409 bool   `json:"after_409"`
	Decision string `json:"decision"`
}

func sanitizeOpenAI400HistoryDiagnostic(d *OpenAI400HistoryDiagnostic) *OpenAI400HistoryDiagnostic {
	if d == nil {
		return nil
	}
	switch d.Decision {
	case "disabled", "retry_exhausted", "canceled_or_output_started", "unsupported_context", "delivery_unconfirmed", "history_integrity", "ownership_unavailable", "no_eligible_history", "same_account_retry_scheduled":
		copy := *d
		return &copy
	}
	return nil
}

func openAI400HistoryDiagnostic(c *gin.Context) *OpenAI400HistoryDiagnostic {
	if c == nil {
		return nil
	}
	v, _ := c.Get(openAI400HistoryDiagnosticKey)
	d, _ := v.(*OpenAI400HistoryDiagnostic)
	return sanitizeOpenAI400HistoryDiagnostic(d)
}
