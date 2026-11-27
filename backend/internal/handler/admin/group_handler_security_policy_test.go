package admin

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func securityPolicyGroupRouter(svc *stubAdminService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := NewGroupHandler(svc, nil, nil)
	r := gin.New()
	r.POST("/groups", h.Create)
	r.PUT("/groups/:id", h.Update)
	return r
}

func TestGroupHandlerCreateSecurityPolicy(t *testing.T) {
	tests := []struct {
		name    string
		fields  string
		enabled bool
		mode    string
		email   *bool
	}{
		{"enabled request blocking", `,"security_policy_enabled":true,"security_policy_mode":"block_request","security_policy_email_enabled":false`, true, service.SecurityPolicyModeBlockRequest, new(false)},
		{"enabled session blocking", `,"security_policy_enabled":true,"security_policy_mode":"block_session","security_policy_email_enabled":true`, true, service.SecurityPolicyModeBlockSession, new(true)},
		{"disabled explicitly", `,"security_policy_enabled":false,"security_policy_mode":"block_request","security_policy_email_enabled":false`, false, service.SecurityPolicyModeBlockRequest, new(false)},
		{"legacy defaults", "", false, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newStubAdminService()
			r := securityPolicyGroupRouter(svc)
			body := `{"name":"policy","platform":"openai"` + tt.fields + `}`
			res := serveGroupRequest(r, http.MethodPost, "/groups", body)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			require.Len(t, svc.createdGroups, 1)
			input := svc.createdGroups[0]
			require.Equal(t, tt.enabled, input.SecurityPolicyEnabled)
			require.Equal(t, tt.mode, input.SecurityPolicyMode)
			require.Equal(t, tt.email, input.SecurityPolicyEmailEnabled)
		})
	}
}

func TestGroupHandlerUpdateSecurityPolicy(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		enabled *bool
		mode    *string
		email   *bool
	}{
		{"enable", `{"security_policy_enabled":true,"security_policy_mode":"block_request","security_policy_email_enabled":true}`, new(true), new(service.SecurityPolicyModeBlockRequest), new(true)},
		{"disable", `{"security_policy_enabled":false,"security_policy_mode":"block_session","security_policy_email_enabled":false}`, new(false), new(service.SecurityPolicyModeBlockSession), new(false)},
		{"omitted stays unchanged", `{"name":"renamed"}`, nil, nil, nil},
		{"null stays unchanged", `{"security_policy_enabled":null,"security_policy_mode":null,"security_policy_email_enabled":null}`, nil, nil, nil},
		{"only enable", `{"security_policy_enabled":true}`, new(true), nil, nil},
		{"only mode", `{"security_policy_mode":"block_request"}`, nil, new(service.SecurityPolicyModeBlockRequest), nil},
		{"only email", `{"security_policy_email_enabled":false}`, nil, nil, new(false)},
		{"reset mode to default", `{"security_policy_mode":""}`, nil, new(""), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newStubAdminService()
			r := securityPolicyGroupRouter(svc)
			res := serveGroupRequest(r, http.MethodPut, "/groups/2", tt.body)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			require.Len(t, svc.updatedGroups, 1)
			input := svc.updatedGroups[0]
			require.Equal(t, tt.enabled, input.SecurityPolicyEnabled)
			require.Equal(t, tt.mode, input.SecurityPolicyMode)
			require.Equal(t, tt.email, input.SecurityPolicyEmailEnabled)
		})
	}
}

func TestGroupHandlerSecurityPolicyRejectsInvalidFieldTypes(t *testing.T) {
	for _, fields := range []string{
		`,"security_policy_enabled":"true"`,
		`,"security_policy_mode":false`,
		`,"security_policy_email_enabled":1`,
	} {
		t.Run(fields, func(t *testing.T) {
			svc := newStubAdminService()
			r := securityPolicyGroupRouter(svc)
			body := `{"name":"policy","platform":"openai"` + fields + `}`
			created := serveGroupRequest(r, http.MethodPost, "/groups", body)
			require.Equal(t, http.StatusBadRequest, created.Code, created.Body.String())
			updated := serveGroupRequest(r, http.MethodPut, "/groups/2", body)
			require.Equal(t, http.StatusBadRequest, updated.Code, updated.Body.String())
			require.Empty(t, svc.createdGroups)
			require.Empty(t, svc.updatedGroups)
		})
	}
}

func TestGroupHandlerSimpleModeDropsSecurityPolicy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := newStubAdminService()
	r := newSimpleModeGroupRouter(svc)
	body := `{"name":"simple","platform":"openai","security_policy_enabled":true,"security_policy_mode":"block_request","security_policy_email_enabled":false}`
	created := serveGroupRequest(r, http.MethodPost, "/groups", body)
	require.Equal(t, http.StatusOK, created.Code, created.Body.String())
	require.Len(t, svc.createdGroups, 1)
	require.False(t, svc.createdGroups[0].SecurityPolicyEnabled)
	require.Empty(t, svc.createdGroups[0].SecurityPolicyMode)
	require.Nil(t, svc.createdGroups[0].SecurityPolicyEmailEnabled)
	updated := serveGroupRequest(r, http.MethodPut, "/groups/2", body)
	require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
	require.Len(t, svc.updatedGroups, 1)
	require.Nil(t, svc.updatedGroups[0].SecurityPolicyEnabled)
	require.Nil(t, svc.updatedGroups[0].SecurityPolicyMode)
	require.Nil(t, svc.updatedGroups[0].SecurityPolicyEmailEnabled)
}
