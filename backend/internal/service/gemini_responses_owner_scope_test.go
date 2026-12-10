//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGeminiResponsesStateScopesUserKeyAndGroup(t *testing.T) {
	svc := &GeminiMessagesCompatService{}
	state, err := json.Marshal(geminiResponsesStoredState{
		UserID: 10, APIKeyID: 100, GroupID: 20, Items: []json.RawMessage{json.RawMessage(`{"type":"message"}`)},
	})
	require.NoError(t, err)
	svc.localResponsesState.Set("resp_scope", state, time.Minute)
	for _, tc := range []struct {
		name             string
		user, key, group int64
		allowed          bool
	}{
		{"owner", 10, 100, 20, true},
		{"other_user", 11, 100, 20, false},
		{"other_key", 10, 101, 20, false},
		{"other_group", 10, 100, 21, false},
		{"anonymous", 0, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("api_key", &APIKey{ID: tc.key, UserID: tc.user, GroupID: &tc.group})
			_, err := svc.loadGeminiResponsesState(context.Background(), c, "resp_scope")
			if tc.allowed {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrGeminiResponsesStateNotFound)
			}
		})
	}
}
