package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func emptyImageUsageFixture() service.UsageLog {
	endpoint := "/v1/images/generations"
	return service.UsageLog{ID: 1, UserID: 2, APIKeyID: 3, AccountID: 4,
		RequestID: "client:fixture", CreatedAt: time.Now(), InboundEndpoint: &endpoint}
}

func TestIsEmptyImageUsageRequiresEmptyImageEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*service.UsageLog)
	}{
		{"completed_free_image", func(l *service.UsageLog) { l.ImageCount = 1 }},
		{"actual_cost", func(l *service.UsageLog) { l.ActualCost = .01 }},
		{"standard_cost", func(l *service.UsageLog) { l.TotalCost = .01 }},
		{"input_tokens", func(l *service.UsageLog) { l.InputTokens = 1 }},
		{"output_tokens", func(l *service.UsageLog) { l.OutputTokens = 1 }},
		{"image_tokens", func(l *service.UsageLog) { l.ImageOutputTokens = 1 }},
		{"cache_tokens", func(l *service.UsageLog) { l.CacheReadTokens = 1 }},
		{"cache_window_tokens", func(l *service.UsageLog) { l.CacheCreation30mTokens = 1 }},
		{"video_output", func(l *service.UsageLog) { l.VideoCount = 1 }},
		{"unknown_user", func(l *service.UsageLog) { l.UserID = 0 }},
		{"unknown_key", func(l *service.UsageLog) { l.APIKeyID = 0 }},
		{"unknown_account", func(l *service.UsageLog) { l.AccountID = 0 }},
		{"unknown_request", func(l *service.UsageLog) { l.RequestID = "" }},
		{"unknown_time", func(l *service.UsageLog) { l.CreatedAt = time.Time{} }},
		{"token_request", func(l *service.UsageLog) { l.InboundEndpoint = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := emptyImageUsageFixture()
			require.True(t, isEmptyImageUsage(&log))
			tc.mutate(&log)
			require.False(t, isEmptyImageUsage(&log))
		})
	}
	require.False(t, isEmptyImageUsage(nil))
	log := emptyImageUsageFixture()
	log.InboundEndpoint = nil
	mode := string(service.BillingModeImage)
	log.BillingMode = &mode
	require.True(t, isEmptyImageUsage(&log))
}

func TestImageFailureEvidenceUnavailableLeavesUnknown(t *testing.T) {
	db, mock := newSQLMock(t)
	logs := []service.UsageLog{emptyImageUsageFixture()}
	want := errors.New("error retention unavailable")
	mock.ExpectQuery("WITH targets").WillReturnError(want)
	err := (&usageLogRepository{sql: db}).hydrateImageFailureReasons(context.Background(), logs)
	require.ErrorIs(t, err, want)
	require.Empty(t, logs[0].ImageFailureReason)
	require.Zero(t, logs[0].ActualCost)
	require.NoError(t, mock.ExpectationsWereMet())
}
