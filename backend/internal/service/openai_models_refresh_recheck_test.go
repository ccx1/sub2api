package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAIModelsRefreshRechecksFreshCache(t *testing.T) {
	svc := &OpenAIGatewayService{}
	const key = "fixture-cache-key"
	_, state := svc.openAIModelsCache.get(key, time.Now())
	require.Equal(t, openAIModelsCacheMiss, state)
	manifest := &OpenAIModelsResponse{Body: []byte(`{"data":[]}`)}
	svc.openAIModelsCache.set(key, manifest, time.Now())
	calls := 0
	result := <-svc.refreshCachedOpenAIModels(key, openAIModelsRequest{}, func(context.Context, string) (*OpenAIModelsResponse, error) {
		calls++
		return &OpenAIModelsResponse{Body: []byte(`{"unexpected":true}`)}, nil
	})
	require.NoError(t, result.Err)
	require.Same(t, manifest, result.Val)
	require.Zero(t, calls)
}
