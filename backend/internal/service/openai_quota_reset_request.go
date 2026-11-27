package service

import (
	"context"
	"fmt"
	"net/http"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

type openAIQuotaResetKey struct{}

var ErrOpenAIQuotaResetUnconfirmed = infraerrors.New(http.StatusBadGateway, "OPENAI_QUOTA_RESET_UNCONFIRMED", "重置结果待确认，请先查询额度；重试必须使用同一次操作标识，勿重复用卡")

// 消费请求不随浏览器断开取消；同一次确认的重试始终使用相同兑换 ID。
func OpenAIQuotaResetRequestContext(ctx context.Context, key string) (context.Context, context.CancelFunc, error) {
	key, err := NormalizeIdempotencyKey(key)
	if err != nil {
		return nil, nil, err
	}
	base := context.WithValue(context.WithoutCancel(ctx), openAIQuotaResetKey{}, key)
	callCtx, cancel := context.WithTimeout(base, 75*time.Second)
	return callCtx, cancel, nil
}

func openAIQuotaResetRequestID(ctx context.Context, accountID int64) (string, error) {
	key, _ := ctx.Value(openAIQuotaResetKey{}).(string)
	if key == "" {
		return generateRedeemRequestID()
	}
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(fmt.Sprintf("openai-quota-reset:%d:%s", accountID, key))).String(), nil
}
