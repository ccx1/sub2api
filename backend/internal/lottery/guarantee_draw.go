package lottery

import "context"

func (s *Service) drawPrize(ctx context.Context, cfg Config, progress *guaranteeProgress) (Prize, string, error) {
	if progress != nil && progress.Count+1 >= cfg.Guarantee.Threshold {
		prize, err := s.guaranteePrize(ctx, cfg)
		return prize, cfg.Guarantee.Mode, err
	}
	roll, err := s.random()
	if err != nil {
		return Prize{}, "", err
	}
	prize, err := selectPrize(cfg.Prizes, roll)
	if err != nil {
		return Prize{}, "", err
	}
	prize, err = s.reserve(ctx, prize)
	return prize, "", err
}
