package service

import "context"

type VM2APIDirectExecutionGuard interface {
	VM2APIExecutionBlocked(context.Context, int64) (bool, error)
}

func guardLocalAccountExecution(ctx context.Context, account *Account, source any) error {
	if account.IsVM2APIExecution() {
		return ErrVM2APIDirectExecution
	}
	guard, ok := source.(VM2APIDirectExecutionGuard)
	if !ok || account == nil || account.ID <= 0 {
		return nil
	}
	blocked, err := guard.VM2APIExecutionBlocked(ctx, account.ID)
	if err != nil {
		return err
	}
	if blocked {
		return ErrVM2APIDirectExecution
	}
	return nil
}
