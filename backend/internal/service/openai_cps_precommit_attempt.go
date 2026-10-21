package service

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type openAICPSAttemptInput struct {
	c       *gin.Context
	account *Account
	body    []byte
	token   string
	binding openAICPSContinuation
	start   time.Time
}

func (s *OpenAIGatewayService) sendOpenAICPSAttempt(ctx context.Context, in openAICPSAttemptInput) (*http.Response, string, error) {
	var response *http.Response
	var connection string
	var used bool
	var err error
	if openAICPSOriginalRequestPathSuffix(in.c) == "" {
		response, connection, used, err = s.prepareOpenAICPSHTTPWS(ctx, in.c, in.account, in.body, in.token, in.binding)
	}
	if err != nil || used {
		return response, connection, err
	}
	if _, err = s.admitOpenAITurn(ctx, in.c, in.account, gjson.GetBytes(in.body, "model").String()); err != nil {
		return nil, "", err
	}
	request, err := s.buildOpenAICPSRequest(ctx, in.c, in.account, in.body, in.token)
	if err == nil && in.account.IsOpenAICPSCodexTicketEnabled() {
		err = s.applyOpenAICodexTicketRequest(in.account, gjson.GetBytes(in.body, "model").String(), request)
	}
	if err == nil {
		response, err = s.sendOpenAICPS(request, in.account)
	}
	return response, "", err
}

func (s *OpenAIGatewayService) executeOpenAICPSWithPrecommit(ctx context.Context, in openAICPSAttemptInput) (*http.Response, string, error) {
	for attempt := 0; ; attempt++ {
		response, connection, err := s.sendOpenAICPSAttempt(ctx, in)
		if err != nil || response == nil || response.Body == nil {
			return response, connection, err
		}
		var proof *openAICPSReplayProof
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			proof = prefetchOpenAICPSHTTPRejection(response)
		} else {
			proof, err = s.prefetchOpenAICPS(ctx, response, in.body, in.start)
		}
		if err != nil {
			response.Body.Close()
			return nil, "", err
		}
		if proof == nil {
			return response, connection, nil
		}
		if in.c.Request.Context().Err() != nil || openAICPSCreateDependsOnServerState(in.body) {
			return response, connection, nil
		}
		if proof.Kind == "account" {
			if getAPIKeyFromContext(in.c) == nil {
				return response, connection, nil
			}
			response.Body.Close()
			if connection != "" {
				s.expireOpenAICPSConnection(connection)
			}
			if response.StatusCode >= 400 {
				s.handleOpenAIAccountUpstreamError(in.c.Request.Context(), in.account, proof.Status, proof.Headers, proof.Payload, gjson.GetBytes(in.body, "model").String())
			} else {
				s.handleOpenAICPSFailureAccountSideEffects(in.c.Request.Context(), in.account, gjson.GetBytes(in.body, "model").String(), proof.Headers, proof.Payload)
			}
			return nil, "", s.newOpenAIAccountFailoverError(in.account, proof.Status, proof.Headers, proof.Payload, proof.Message, true, false)
		}
		limit := 3
		if proof.Kind == "connection" {
			limit = 1
		}
		if attempt >= limit {
			return response, connection, nil
		}
		// 只接受上游闭集内明确拒绝、无语义输出且未提交的证明，同一账号恢复。
		response.Body.Close()
		if connection != "" {
			s.expireOpenAICPSConnection(connection)
		}
		if err = s.waitOpenAICPSWSRetry(in.c.Request.Context(), attempt, in.start, &openAIWSDialError{ResponseHeaders: proof.Headers}); err != nil {
			return nil, "", err
		}
	}
}
