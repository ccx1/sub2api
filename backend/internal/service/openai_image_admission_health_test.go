//go:build unit

package service

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExcelBPSImageAdmissionDoesNotChangeAccountHealth(t *testing.T) {
	for _, reason := range []GatewayFailureReason{ExcelBPSImageRequestBusyReason, ExcelBPSImageBodyTooLargeReason} {
		failure := newExcelBPSImageAdmissionFailoverError(reason)
		require.True(t, ignoreOpenAIAccountHealthError(fmt.Errorf("forward: %w", failure)))
		require.False(t, failure.ShouldReportAccountScheduleFailure())
	}
	require.False(t, ignoreOpenAIAccountHealthError(&UpstreamFailoverError{StatusCode: http.StatusServiceUnavailable}))
}
