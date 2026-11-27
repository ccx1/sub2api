package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

// 复用现有管理员身份和账号读取边界；不提供任何调度状态写入入口。
func (h *AccountHandler) RuntimeObservations(c *gin.Context) {
	if _, ok := accountTrafficActorID(c); !ok {
		return
	}
	var input struct {
		AccountIDs []int64 `json:"account_ids"`
	}
	if c.ShouldBindJSON(&input) != nil || len(input.AccountIDs) == 0 || len(input.AccountIDs) > 100 {
		response.BadRequest(c, "Expected 1 to 100 account IDs")
		return
	}
	seen := make(map[int64]bool, len(input.AccountIDs))
	ids := make([]int64, 0, len(input.AccountIDs))
	for _, id := range input.AccountIDs {
		if id <= 0 {
			response.BadRequest(c, "Invalid account ID")
			return
		}
		if !seen[id] {
			if _, err := h.adminService.GetAccount(c.Request.Context(), id); response.ErrorFrom(c, err) {
				return
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, h.codexTicketRetry.SnapshotOpenAIAccountRuntimeObservations(c.Request.Context(), ids))
}
