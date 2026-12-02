package admin

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type lotteryRedeemGenerateAdmin struct {
	service.AdminService
	input *service.GenerateRedeemCodesInput
}

func (s *lotteryRedeemGenerateAdmin) GenerateRedeemCodes(_ context.Context, input *service.GenerateRedeemCodesInput) ([]service.RedeemCode, error) {
	s.input = input
	return []service.RedeemCode{{Code: "CHANCES", Type: input.Type, Value: input.Value, Status: service.StatusUnused}}, nil
}

func TestLotteryRedeemAdminGenerateAcceptsChanceTypeAndValidatesCount(t *testing.T) {
	for _, value := range []float64{-1, 0, .5, 1, 10000, 10001} {
		t.Run(fmt.Sprint(value), func(t *testing.T) {
			stub := &lotteryRedeemGenerateAdmin{}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("POST", "/api/v1/admin/redeem-codes/generate", strings.NewReader(fmt.Sprintf(`{"count":2,"type":"lottery_chances","value":%v}`, value)))
			c.Request.Header.Set("Content-Type", "application/json")
			(&RedeemHandler{adminService: stub}).Generate(c)
			if value == 1 || value == 10000 {
				require.Equal(t, 200, w.Code, w.Body.String())
				require.Equal(t, 2, stub.input.Count)
				require.Equal(t, service.RedeemTypeLotteryChances, stub.input.Type)
				require.Equal(t, value, stub.input.Value)
				require.Contains(t, w.Body.String(), `"type":"lottery_chances"`)
			} else {
				require.Equal(t, 400, w.Code, w.Body.String())
				require.Nil(t, stub.input)
			}
		})
	}
}

func TestLotteryRedeemAdminFixedCodeRejectsInvalidChanceCount(t *testing.T) {
	for _, value := range []float64{-1, 0, .5, 10001} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/v1/admin/redeem-codes/create-and-redeem", strings.NewReader(fmt.Sprintf(`{"code":"CHANCES","user_id":2,"type":"lottery_chances","value":%v}`, value)))
		c.Request.Header.Set("Content-Type", "application/json")
		(&RedeemHandler{redeemService: &service.RedeemService{}}).CreateAndRedeem(c)
		require.Equal(t, 400, w.Code, w.Body.String())
	}
}
