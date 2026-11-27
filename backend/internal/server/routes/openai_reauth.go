package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/gin-gonic/gin"
)

func registerOpenAIReauthAdminRoutes(admin *gin.RouterGroup, h *handler.Handlers) {
	r := h.Admin.OpenAIOAuthReauth
	if r == nil {
		return
	}
	a := admin.Group("/accounts")
	a.GET("/:id/openai-reauth", r.GetStatus)
	a.PUT("/:id/openai-reauth/email", r.SaveConfig)
	a.POST("/:id/openai-reauth", r.CreateTask)
	a.GET("/:id/siwc", r.SIWCStatus)
	a.POST("/:id/siwc/authorize", r.BeginSIWC)
	a.POST("/:id/siwc/callback", r.CompleteSIWC)
	a.GET("/:id/totp-rotation", r.RotationStatus)
	a.POST("/:id/totp-rotation", r.RotateTOTP)
	a.POST("/:id/totp-rotation/verify", r.RetryTOTP)
	a.POST("/:id/totp-export", r.ExportTOTP)
	a.POST("/:id/export-session", h.Admin.Account.ExportOpenAISession)
	a.GET("/:id/export-session/:task_id", h.Admin.Account.GetOpenAISessionExportTask)
	a.GET("/:id/export-session/:task_id/download", h.Admin.Account.DownloadOpenAISessionExport)
	if v := h.Admin.AccountTokenGuardV2; v != nil {
		g := admin.Group("/account-ops/token-guard-v2")
		g.GET("/encryption", r.CredentialEncryption)
		g.GET("/admission", h.Admin.Setting.GetOpenAITwoFAAdmission)
		g.PUT("/admission", h.Admin.Setting.SaveOpenAITwoFAAdmission)
		g.POST("/encryption/initialize", r.InitializeCredentialEncryption)
		g.GET("/accounts", v.List)
		g.PUT("/rules", v.SaveRules)
		g.PUT("/runtime", v.SaveRuntime)
		g.PATCH("/accounts/:id/switches", v.UpdateSwitches)
		g.POST("/accounts", v.Create)
		g.PUT("/accounts/:id", v.Update)
		g.DELETE("/accounts/:id", v.Delete)
		g.POST("/accounts/:id/probe", v.Probe)
		g.POST("/accounts/:id/relogin", v.Relogin)
	}
	if g := h.Admin.AccountTokenGuard; g != nil {
		admin.POST("/account-ops/token-guard/two-fa-login", g.StartTwoFALogin)
		admin.GET("/account-ops/token-guard/two-fa-login/:id", g.TwoFALogin)
		admin.DELETE("/account-ops/token-guard/two-fa-login/:id", g.DeleteTwoFALogin)
	}
}

// Worker 各处理器独立执行常量时间 token 校验，不复用管理员认证。
func registerOpenAIOAuthReauthWorkerRoutes(v1 *gin.RouterGroup, h *handler.Handlers) {
	r := h.Admin.OpenAIOAuthReauth
	if r == nil {
		return
	}
	g := v1.Group("/internal/openai-reauth")
	g.POST("/claim", r.Claim)
	g.POST("/session-export/claim", r.ClaimSessionExport)
	g.POST("/:task_id/session-export/progress", r.SessionExportProgress)
	g.POST("/:task_id/session-export/result", r.SessionExportResult)
	g.POST("/:task_id/session-export/fail", r.SessionExportFail)
	g.POST("/totp-claim", r.ClaimTOTP)
	g.POST("/:task_id/totp-phase", r.TOTPPhase)
	g.POST("/:task_id/totp-finish", r.TOTPFinish)
	g.POST("/:task_id/totp-recover", r.TOTPRecover)
	g.POST("/runtime-settings", r.RuntimeSettings)
	g.POST("/:task_id/progress", r.Progress)
	g.POST("/:task_id/callback", r.Callback)
	g.POST("/:task_id/credentials", r.Credentials)
	g.POST("/:task_id/fail", r.Fail)
}
