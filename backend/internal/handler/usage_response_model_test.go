package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type responseModelChannels struct {
	service.ChannelRepository
	err error
}

func (r responseModelChannels) ListAll(context.Context) ([]service.Channel, error) {
	return []service.Channel{
		{ID: 1, Status: service.StatusActive, FeaturesConfig: map[string]any{"expose_response_model": true}},
		{ID: 2, Status: service.StatusActive},
	}, r.err
}

func TestUserUsageResponseModelHonorsChannelPrivacyAndOwnership(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, scenario := range []string{"enabled", "disabled", "missing-channel", "cache-failure", "other-user"} {
		t.Run(scenario, func(t *testing.T) {
			channel, upstream, final := int64(1), "intermediate-model", "final-model"
			record := service.UsageLog{ID: 7, UserID: 42, Model: "asked-model", ChannelID: &channel, UpstreamModel: &upstream, UpstreamResponseModel: &final}
			if scenario == "disabled" {
				channel = 2
			}
			if scenario == "missing-channel" {
				record.ChannelID = nil
			}
			if scenario == "other-user" {
				record.UserID = 99
			}
			channels := responseModelChannels{}
			if scenario == "cache-failure" {
				channels.err = errors.New("fixture unavailable")
			}
			repo := &observerUsageRepo{record: &record, userUsageRepoCapture: userUsageRepoCapture{listRows: []service.UsageLog{record}}}
			h := NewUsageHandler(service.NewUsageService(repo, nil, nil, nil), nil, nil, nil, service.NewChannelService(channels, nil, nil, nil, nil))
			router := gin.New()
			router.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42}) })
			router.GET("/usage", h.List)
			router.GET("/usage/:id", h.GetByID)
			paths := []string{"/usage/7"}
			if scenario != "other-user" {
				paths = append(paths, "/usage")
			}
			for _, path := range paths {
				w := httptest.NewRecorder()
				router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
				if scenario == "other-user" {
					require.Equal(t, http.StatusForbidden, w.Code)
					continue
				}
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				if scenario == "enabled" {
					require.Contains(t, w.Body.String(), `"response_model":"final-model"`)
				} else {
					require.NotContains(t, w.Body.String(), `"response_model"`)
				}
				require.NotContains(t, w.Body.String(), "intermediate-model")
				require.NotContains(t, w.Body.String(), "upstream_model")
			}
		})
	}
}
