package repository

type userGroupRateSyncTransaction interface {
	sqlExecutor
	Commit() error
	Rollback() error
}

// 借用外部事务时，同步操作仍处于该事务中，生命周期保持由外层所有。
type borrowedUserGroupRateTransaction struct{ sqlExecutor }

func (borrowedUserGroupRateTransaction) Commit() error   { return nil }
func (borrowedUserGroupRateTransaction) Rollback() error { return nil }
