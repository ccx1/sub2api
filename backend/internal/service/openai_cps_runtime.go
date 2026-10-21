package service

import (
	"context"
	"sync"
	"time"
)

type openAICPSRuntime struct {
	profiles        *OpenAICPSProfileResolver
	mu              sync.Mutex
	continuations   map[string]openAICPSContinuation
	sessions        map[string]time.Time
	breakers        map[string]*openAICPSOriginBreaker
	sessionFailures map[string]openAICPSSessionFailures
	openingSlots    chan struct{}
}

func (s *OpenAIGatewayService) cpsRuntime() *openAICPSRuntime {
	s.openaiCPSRuntimeOnce.Do(func() {
		s.openaiCPSRuntime = &openAICPSRuntime{profiles: NewOpenAICPSProfileResolverWithCache(nil, s.cache),
			continuations: make(map[string]openAICPSContinuation), sessions: make(map[string]time.Time),
			breakers: make(map[string]*openAICPSOriginBreaker), sessionFailures: make(map[string]openAICPSSessionFailures), openingSlots: make(chan struct{}, 16)}
	})
	return s.openaiCPSRuntime
}

type openAICPSWireProfileKey struct{}

func (s *OpenAIGatewayService) freezeOpenAICPSProfile(ctx context.Context, account *Account) (context.Context, error) {
	if _, ok := ctx.Value(openAICPSWireProfileKey{}).(OpenAICPSWireProfile); ok {
		return ctx, nil
	}
	profile, err := s.cpsRuntime().profiles.Resolve(ctx, account)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, openAICPSWireProfileKey{}, profile), nil
}
