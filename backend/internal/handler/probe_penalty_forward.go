package handler

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *GatewayHandler) beginProbePenaltyForward(c *gin.Context, account *service.Account, stream bool) (*probePenaltyResponse, error) {
	if account.ProbePenaltyMinimum() <= 0 {
		return nil, nil
	}
	if !h.gatewayService.ProbePenaltySettlementEnabled() {
		return nil, fmt.Errorf("minimum charge requires atomic settlement")
	}
	response, err := newProbePenaltyResponse(c.Writer, stream)
	if err != nil {
		return nil, err
	}
	c.Writer = response
	return response, nil
}

func finishProbePenaltyForward(c *gin.Context, response *probePenaltyResponse, result *service.ForwardResult, forwardErr error) error {
	if response == nil {
		return forwardErr
	}
	c.Writer = response.ResponseWriter
	if forwardErr == nil {
		validationErr := response.validate()
		if errors.Is(validationErr, errProbePenaltyNonSuccess) && result != nil {
			result.ProbePenaltyEligible = false
			return response.finish(nil)
		}
		forwardErr = validationErr
	}
	if result != nil {
		result.ProbePenaltyEligible = forwardErr == nil
	}
	if forwardErr != nil && response.size >= 0 {
		if response.status >= 400 {
			_ = response.finish(nil)
		} else {
			response.settlementError()
		}
	}
	return forwardErr
}

func settleProbePenaltyResponse(parent context.Context, response *probePenaltyResponse, result *service.ForwardResult, record func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 60*time.Second)
	defer cancel()
	if err := record(service.WithProbePenaltyResult(ctx, result)); err != nil {
		response.settlementError()
		return err
	}
	return response.finish(result)
}
