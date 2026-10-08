//go:build unit

package service

import (
	"context"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestExclusiveRejectsUnsupportedHostedPlatformsBeforePersisting(t *testing.T) {
	// 没有托管入口的平台不能发售无法激活的独享码或配置质检规则。
	svc := NewExclusiveHostingService(nil, nil, nil)
	for _, platform := range []string{PlatformGrok, "unknown"} {
		t.Run(platform, func(t *testing.T) {
			_, err := svc.Generate(context.Background(), 1, ExclusiveGenerateInput{
				Count: 1, Platform: platform, MaxActivations: 1, ValidityDays: 30,
			})
			require.Equal(t, "EXCLUSIVE_INVALID", infraerrors.Reason(err))
			err = svc.SaveSettings(context.Background(), ExclusiveHostingSettings{
				Enabled: true, QualityRuleIDs: map[string]map[string]int64{platform: {"*": 1}},
			})
			require.Equal(t, "EXCLUSIVE_INVALID", infraerrors.Reason(err))
			_, err = svc.ListCodes(context.Background(), ExclusiveCodeFilter{Platform: platform})
			require.Equal(t, "EXCLUSIVE_INVALID", infraerrors.Reason(err))
		})
	}
}
