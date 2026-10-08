//go:build unit

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestExclusivePostgresCodeFiltersApplyBeforePagination(t *testing.T) {
	f := newExclusivePG(t)
	available, used := f.code(t, 3), f.code(t, 1)
	f.exec(t, `UPDATE exclusive_code_specs SET used_activations=1 WHERE redeem_code_id=$1`, used.ID)
	_, err := f.exclusive.GenerateCodes(t.Context(), 1, service.ExclusiveGenerateInput{
		Count: 1, Platform: service.PlatformAnthropic, MaxActivations: 2, ValidityDays: 30, WithProxy: true,
	})
	require.NoError(t, err)
	for _, tc := range []struct {
		name   string
		filter service.ExclusiveCodeFilter
		total  int64
		id     int64
	}{
		{"all", service.ExclusiveCodeFilter{Page: 1, PageSize: 1}, 3, 0},
		{"platform", service.ExclusiveCodeFilter{Platform: service.PlatformOpenAI, PageSize: 1}, 2, used.ID},
		{"remaining", service.ExclusiveCodeFilter{RemainingOnly: true, PageSize: 1}, 2, 0},
		{"combined", service.ExclusiveCodeFilter{Platform: service.PlatformOpenAI, RemainingOnly: true, Status: "unused", Search: available.Code, PageSize: 1}, 1, available.ID},
		{"used", service.ExclusiveCodeFilter{Platform: service.PlatformOpenAI, Status: "used", PageSize: 1}, 1, used.ID},
		{"used_has_no_remaining", service.ExclusiveCodeFilter{Status: "used", RemainingOnly: true}, 0, 0},
		{"second_page", service.ExclusiveCodeFilter{Platform: service.PlatformOpenAI, RemainingOnly: true, Page: 2, PageSize: 1}, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page, err := f.exclusive.ListCodes(t.Context(), tc.filter)
			require.NoError(t, err)
			require.Equal(t, tc.total, page.Total)
			if tc.id > 0 {
				require.Len(t, page.Items, 1)
				require.Equal(t, tc.id, page.Items[0].ID)
			}
			if tc.total == 0 || tc.filter.Page > 1 {
				require.Empty(t, page.Items)
			}
		})
	}
}
