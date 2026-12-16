package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

var ErrPelicanBankConflict = infraerrors.Conflict("PELICAN_BANK_CONFLICT", "The question bank has changed. Reload it before saving.")

type PelicanQuestionEntry struct {
	ID       string   `json:"id"`
	Prompt   string   `json:"prompt"`
	Criteria []string `json:"criteria"`
}

type PelicanQuestionBank struct {
	Revision  int64                  `json:"revision"`
	Questions []PelicanQuestionEntry `json:"questions"`
}

type PelicanQuestionBankRepository interface {
	// 零时间读取最新修订；原定执行时间固定一个已提交修订，nil 表示内置题库。
	BankAt(context.Context, time.Time) (*PelicanQuestionBank, error)
	Publish(context.Context, *PelicanQuestionBank) error
}

func (s *AccountTestService) SetPelicanQuestionBankRepository(repo PelicanQuestionBankRepository) {
	if s != nil {
		s.pelicanBank = repo
	}
}

func (s *AccountTestService) PelicanQuestionBank(ctx context.Context, due time.Time) (*PelicanQuestionBank, error) {
	if s == nil || s.pelicanBank == nil {
		return nil, infraerrors.ServiceUnavailable("PELICAN_BANK_UNAVAILABLE", "pelican question bank storage unavailable")
	}
	bank, err := s.pelicanBank.BankAt(ctx, due)
	if err != nil {
		return nil, err
	}
	if bank == nil {
		return builtinPelicanQuestionBank(), nil
	}
	if bank.Revision <= 0 || len(bank.Questions) == 0 {
		return nil, fmt.Errorf("invalid stored pelican question bank")
	}
	return clonePelicanQuestionBank(bank), nil
}

func clonePelicanQuestionBank(bank *PelicanQuestionBank) *PelicanQuestionBank {
	copyBank := &PelicanQuestionBank{Revision: bank.Revision, Questions: slices.Clone(bank.Questions)}
	for i := range copyBank.Questions {
		copyBank.Questions[i].Criteria = slices.Clone(copyBank.Questions[i].Criteria)
	}
	return copyBank
}

func (s *AccountTestService) UpdatePelicanQuestionBank(ctx context.Context, input PelicanQuestionBank) (*PelicanQuestionBank, error) {
	if len(input.Questions) < 1 || len(input.Questions) > 100 {
		return nil, infraerrors.BadRequest("INVALID_PELICAN_BANK", "Expected 1–100 questions")
	}
	current, err := s.PelicanQuestionBank(ctx, time.Time{})
	if err != nil {
		return nil, err
	}
	if input.Revision != current.Revision {
		return nil, ErrPelicanBankConflict
	}
	next := clonePelicanQuestionBank(&input)
	if err := normalizePelicanQuestionEntries(current, next); err != nil {
		return nil, err
	}
	if slices.EqualFunc(current.Questions, next.Questions, equalPelicanQuestionEntry) {
		return current, nil
	}
	next.Revision++
	if err := s.pelicanBank.Publish(ctx, next); err != nil {
		return nil, err
	}
	return clonePelicanQuestionBank(next), nil
}

func normalizePelicanQuestionEntries(current, next *PelicanQuestionBank) error {
	ids := make(map[string]bool, len(current.Questions))
	for _, entry := range current.Questions {
		ids[entry.ID] = true
	}
	prompts := make(map[string]bool, len(next.Questions))
	for i := range next.Questions {
		entry := &next.Questions[i]
		if entry.ID == "" {
			entry.ID = uuid.NewString()
		} else if !ids[entry.ID] {
			return infraerrors.BadRequest("INVALID_PELICAN_BANK", "Unknown or duplicate question ID")
		}
		delete(ids, entry.ID)
		entry.Prompt = strings.TrimSpace(entry.Prompt)
		if entry.Prompt == "" || len(entry.Prompt) > 32000 || strings.ContainsRune(entry.Prompt, 0) || entry.Prompt == CandyPrompt {
			return infraerrors.BadRequest("INVALID_PELICAN_PROMPT", "Enter an SVG prompt of up to 32000 bytes")
		}
		if prompts[entry.Prompt] {
			return infraerrors.BadRequest("DUPLICATE_PELICAN_PROMPT", "Each question must have a different prompt")
		}
		prompts[entry.Prompt] = true
		criteria, err := normalizePelicanCriteria(entry.Criteria)
		if err != nil {
			return err
		}
		entry.Criteria = criteria
	}
	return nil
}

func normalizePelicanCriteria(input []string) ([]string, error) {
	criteria := make([]string, 0, len(input))
	for _, line := range input {
		line = strings.TrimSpace(line)
		if line == "" || slices.Contains(criteria, line) {
			continue
		}
		if len(criteria) == 16 || len(line) > 512 || strings.ContainsAny(line, "\x00\r\n") {
			return nil, infraerrors.BadRequest("INVALID_PELICAN_CRITERIA", "Use at most 16 criteria of up to 512 bytes each")
		}
		criteria = append(criteria, line)
	}
	return criteria, nil
}

func equalPelicanQuestionEntry(a, b PelicanQuestionEntry) bool {
	return a.ID == b.ID && a.Prompt == b.Prompt && slices.Equal(a.Criteria, b.Criteria)
}
