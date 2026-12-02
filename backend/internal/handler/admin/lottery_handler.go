package admin

import (
	"context"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

type lotteryAdminService interface {
	Config(context.Context) (*lottery.Config, error)
	SaveConfig(context.Context, int64, lottery.Config) (*lottery.Config, error)
	Records(context.Context, int64, lottery.ListFilter) (*lottery.Page[lottery.DrawRecord], error)
	Fulfill(context.Context, int64, int64, string) (*lottery.DrawRecord, error)
	GrantChances(context.Context, int64, string, lottery.GrantRequest) (*lottery.GrantRecord, error)
	Grants(context.Context, lottery.ListFilter) (*lottery.Page[lottery.GrantRecord], error)
	Exchanges(context.Context, int64, lottery.ListFilter) (*lottery.Page[lottery.ExchangeRecord], error)
	Purchases(context.Context, lottery.PurchaseListFilter) (*lottery.Page[lottery.PurchaseRecord], error)
}

type LotteryHandler struct{ service lotteryAdminService }

func NewLotteryHandler(s *lottery.Service) *LotteryHandler { return &LotteryHandler{service: s} }

func lotteryActor(c *gin.Context) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "需要管理员身份")
		return 0, false
	}
	return subject.UserID, true
}

func lotteryFilter(c *gin.Context) lottery.ListFilter {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	userID, _ := strconv.ParseInt(c.Query("user_id"), 10, 64)
	return lottery.ListFilter{Page: page, PageSize: size, UserID: userID, Status: c.Query("status")}
}

func (h *LotteryHandler) Config(c *gin.Context) {
	if _, ok := lotteryActor(c); !ok {
		return
	}
	result, err := h.service.Config(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) Save(c *gin.Context) {
	actor, ok := lotteryActor(c)
	if !ok {
		return
	}
	var input lottery.Config
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "抽奖配置格式无效")
		return
	}
	result, err := h.service.SaveConfig(c.Request.Context(), actor, input)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) Records(c *gin.Context) {
	if _, ok := lotteryActor(c); !ok {
		return
	}
	result, err := h.service.Records(c.Request.Context(), 0, lotteryFilter(c))
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) Fulfill(c *gin.Context) {
	actor, ok := lotteryActor(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "中奖记录编号无效")
		return
	}
	result, err := h.service.Fulfill(c.Request.Context(), actor, id, c.GetHeader("Idempotency-Key"))
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) Grant(c *gin.Context) {
	actor, ok := lotteryActor(c)
	if !ok {
		return
	}
	var input lottery.GrantRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "发放参数格式无效")
		return
	}
	result, err := h.service.GrantChances(c.Request.Context(), actor, c.GetHeader("Idempotency-Key"), input)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) Grants(c *gin.Context) {
	if _, ok := lotteryActor(c); !ok {
		return
	}
	result, err := h.service.Grants(c.Request.Context(), lotteryFilter(c))
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) Exchanges(c *gin.Context) {
	if _, ok := lotteryActor(c); !ok {
		return
	}
	result, err := h.service.Exchanges(c.Request.Context(), 0, lotteryFilter(c))
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) Purchases(c *gin.Context) {
	if _, ok := lotteryActor(c); !ok {
		return
	}
	var query struct {
		Page     int    `form:"page,default=1" binding:"min=1,max=10000000"`
		PageSize int    `form:"page_size,default=20" binding:"min=1,max=100"`
		UserID   *int64 `form:"user_id" binding:"omitempty,min=1,max=9007199254740991"`
		Search   string `form:"search" binding:"max=254"`
	}
	if err := c.ShouldBindQuery(&query); err != nil {
		response.BadRequest(c, "兑换记录筛选参数无效")
		return
	}
	filter := lottery.PurchaseListFilter{Page: query.Page, PageSize: query.PageSize, Search: query.Search}
	if query.UserID != nil {
		filter.UserID = *query.UserID
	}
	result, err := h.service.Purchases(c.Request.Context(), filter)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}
