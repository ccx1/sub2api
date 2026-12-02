package handler

import (
	"context"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

type lotteryUserService interface {
	Current(context.Context, int64) (*lottery.UserState, error)
	Draw(context.Context, int64, string, int) (*lottery.DrawBatch, error)
	PurchaseChances(context.Context, int64, string, lottery.PurchaseRequest) (*lottery.ChancePurchase, error)
	Records(context.Context, int64, lottery.ListFilter) (*lottery.Page[lottery.DrawRecord], error)
	Winners(context.Context, int) ([]lottery.Winner, error)
	Exchange(context.Context, int64, string, int64) (*lottery.ExchangeRecord, error)
	ExchangeByRule(context.Context, int64, string, string, int64) (*lottery.ExchangeRecord, error)
	Exchanges(context.Context, int64, lottery.ListFilter) (*lottery.Page[lottery.ExchangeRecord], error)
}

type LotteryHandler struct{ service lotteryUserService }

func NewLotteryHandler(s *lottery.Service) *LotteryHandler { return &LotteryHandler{service: s} }

func lotteryUserID(c *gin.Context) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "登录后才能使用抽奖功能")
		return 0, false
	}
	return subject.UserID, true
}

func lotteryListFilter(c *gin.Context) lottery.ListFilter {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	return lottery.ListFilter{Page: page, PageSize: size, WinsOnly: c.Query("wins_only") == "true"}
}

func (h *LotteryHandler) Current(c *gin.Context) {
	id, ok := lotteryUserID(c)
	if !ok {
		return
	}
	result, err := h.service.Current(c.Request.Context(), id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) Draw(c *gin.Context) {
	id, ok := lotteryUserID(c)
	if !ok {
		return
	}
	var input struct {
		Count int `json:"count" binding:"required,oneof=1 10"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "抽奖数量仅支持 1 或 10")
		return
	}
	result, err := h.service.Draw(c.Request.Context(), id, c.GetHeader("Idempotency-Key"), input.Count)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) Records(c *gin.Context) {
	id, ok := lotteryUserID(c)
	if !ok {
		return
	}
	result, err := h.service.Records(c.Request.Context(), id, lotteryListFilter(c))
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) PurchaseChances(c *gin.Context) {
	id, ok := lotteryUserID(c)
	if !ok {
		return
	}
	var input lottery.PurchaseRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "兑换档位无效，请刷新并确认当前配置")
		return
	}
	result, err := h.service.PurchaseChances(c.Request.Context(), id, c.GetHeader("Idempotency-Key"), input)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) Winners(c *gin.Context) {
	if _, ok := lotteryUserID(c); !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))
	result, err := h.service.Winners(c.Request.Context(), limit)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"items": result})
	}
}

func (h *LotteryHandler) Exchange(c *gin.Context) {
	id, ok := lotteryUserID(c)
	if !ok {
		return
	}
	var input struct {
		Version int64  `json:"rule_version" binding:"required,min=1"`
		RuleID  string `json:"rule_id"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "请确认有效的碎片兑换规则")
		return
	}
	var result *lottery.ExchangeRecord
	var err error
	if input.RuleID != "" {
		result, err = h.service.ExchangeByRule(c.Request.Context(), id, c.GetHeader("Idempotency-Key"), input.RuleID, input.Version)
	} else {
		result, err = h.service.Exchange(c.Request.Context(), id, c.GetHeader("Idempotency-Key"), input.Version)
	}
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *LotteryHandler) Exchanges(c *gin.Context) {
	id, ok := lotteryUserID(c)
	if !ok {
		return
	}
	result, err := h.service.Exchanges(c.Request.Context(), id, lotteryListFilter(c))
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}
