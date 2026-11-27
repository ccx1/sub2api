package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAITwoFAAdmissionStreaksAndPermanentIsolation(t *testing.T) {
	p := DefaultOpenAITwoFAAdmissionConfig()
	p.Enabled, p.IsolationGroupID = true, 44
	s := OpenAITwoFAAdmissionState{Policy: p, Phase: "pending"}
	now := time.Now().UTC()
	step := func(outcome string) string {
		now = now.Add(time.Second)
		var action string
		s, action = AdvanceOpenAITwoFAAdmission(s, outcome, now, now)
		return action
	}
	for range 5 {
		require.Equal(t, "observed", step("passed"))
	}
	require.Equal(t, "pending", s.Phase)
	step("inconclusive")
	require.Zero(t, s.PassStreak)
	for range 5 {
		step("passed")
	}
	require.Equal(t, "admission_passed", step("passed"))
	require.Equal(t, "passed", s.Phase)
	require.NotNil(t, s.ApprovedAt)
	approved := *s.ApprovedAt
	// Repeated successful probes do not reapply concurrency or reset approval.
	require.Equal(t, "observed", step("passed"))
	require.Equal(t, approved, *s.ApprovedAt)
	for range 5 {
		step("answer_29")
	}
	step("passed")
	require.Zero(t, s.IsolationStreak)
	for range 5 {
		step("answer_29")
	}
	require.Equal(t, "admission_isolated", step("answer_29"))
	for range 10 {
		require.Equal(t, "observed", step("passed"))
	}
	require.Equal(t, "isolated", s.Phase)
}

func TestOpenAITwoFAAdmissionRejectsReplayAndCanIsolateBeforePassing(t *testing.T) {
	p := DefaultOpenAITwoFAAdmissionConfig()
	p.Enabled, p.IsolationGroupID = true, 44
	now := time.Now().UTC()
	s := OpenAITwoFAAdmissionState{Policy: p, Phase: "pending"}
	s, _ = AdvanceOpenAITwoFAAdmission(s, "passed", now, now)
	for range 6 {
		s, _ = AdvanceOpenAITwoFAAdmission(s, "passed", now, now)
	}
	require.Equal(t, 1, s.PassStreak)
	for range 6 {
		now = now.Add(time.Second)
		s, _ = AdvanceOpenAITwoFAAdmission(s, "answer_29", now, now)
	}
	require.Equal(t, "isolated", s.Phase)
	require.Nil(t, s.ApprovedAt)
}
