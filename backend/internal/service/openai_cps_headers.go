package service

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (s *OpenAIGatewayService) buildOpenAICPSModelHeaders(ctx context.Context, account *Account, token string) (http.Header, error) {
	headers, err := s.buildOpenAIAuthenticationHeaders(ctx, account, token)
	if err != nil {
		return nil, err
	}
	if err = resolveAndSetOpenAIChatGPTAccountHeaders(ctx, s.accountRepo, headers, account); err != nil {
		return nil, err
	}
	ctx, err = s.freezeOpenAICPSProfile(ctx, account)
	if err != nil {
		return nil, err
	}
	identity := ctx.Value(openAICPSWireProfileKey{}).(OpenAICPSWireProfile)
	headers.Set("User-Agent", identity.UserAgent())
	headers.Set("originator", identity.Originator)
	headers.Set("version", identity.CodexVersion)
	return headers, nil
}

// 原版 Images 使用模型身份和 image-turn-id，不套用 Responses 的会话或透传头合同。
func (s *OpenAIGatewayService) buildOpenAICPSImageHeaders(ctx context.Context, c *gin.Context, account *Account, token string) (http.Header, error) {
	headers, err := s.buildOpenAICPSModelHeaders(ctx, account, token)
	if err != nil {
		return nil, err
	}
	if c != nil && c.Request != nil {
		if turn := c.GetHeader("x-codex-image-turn-id"); validOpenAICPSProtocolHeader(turn) {
			headers.Set("x-codex-image-turn-id", turn)
		}
	}
	headers.Set("Content-Type", "application/json")
	headers.Set("Accept", "*/*")
	return headers, nil
}
