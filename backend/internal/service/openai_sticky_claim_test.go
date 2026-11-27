package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAIStickyObservationSurvivesWaitAndDoesNotReplaceNewOwner(t *testing.T) {
	group := int64(9)
	cache := &strictSessionFixtureCache{schedulerTestGatewayCache: &schedulerTestGatewayCache{sessionBindings: map[string]int64{"openai:session": 1}}}
	svc := &OpenAIGatewayService{cache: cache}
	observed := withOpenAIStickyBindingSnapshot(context.Background(), &group, "session", 1, true)
	wait := attachSelectionProfitGate(observed, &AccountSelectionResult{WaitPlan: &AccountWaitPlan{AccountID: 2}})
	cache.sessionBindings["openai:session"] = 3
	admission := ContextWithSelectionProfitGate(context.Background(), wait)
	require.NoError(t, svc.BindStickySessionAfterProfitAdmission(admission, &group, "session", 2))
	require.Equal(t, int64(3), cache.sessionBindings["openai:session"])
	require.NoError(t, svc.deleteStickySessionAccountID(admission, &group, "session"))
	require.Equal(t, int64(3), cache.sessionBindings["openai:session"])
}

func TestOpenAIStickyObservationSkipsUnknownReadsAndKeepsLegacyCompatibility(t *testing.T) {
	group := int64(9)
	cache := &schedulerTestGatewayCache{sessionBindings: map[string]int64{"openai:session": 1}}
	svc := &OpenAIGatewayService{cache: cache}
	unknown := withOpenAIStickyBindingSnapshot(context.Background(), &group, "session", 0, false)
	require.NoError(t, svc.setStickySessionAccountID(unknown, &group, "session", 2, time.Hour))
	require.NoError(t, svc.deleteStickySessionAccountID(unknown, &group, "session"))
	require.Equal(t, int64(1), cache.sessionBindings["openai:session"])
	known := withOpenAIStickyBindingSnapshot(context.Background(), &group, "session", 1, true)
	require.NoError(t, svc.setStickySessionAccountID(known, &group, "session", 2, time.Hour))
	require.Equal(t, int64(2), cache.sessionBindings["openai:session"])
}
