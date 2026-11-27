package service

import (
	"context"
	"fmt"
	"strings"
)

func thresholdAccountGroup(a *Account, id int64, c AccountOpsConfig) AccountOpsGroupAssignment {
	if a != nil {
		return accountOpsGroupAssignment(a, c)
	}
	assignment := AccountOpsGroupAssignment{ID: "account:" + fmt.Sprint(id), Name: fmt.Sprint(id), DefaultName: fmt.Sprint(id), Mode: "account"}
	for _, configured := range c.Groups {
		for _, memberID := range configured.AccountIDs {
			if memberID == id {
				name := strings.TrimSpace(configured.Name)
				assignment = AccountOpsGroupAssignment{ID: configured.ID, Name: name, DefaultName: name, Provider: "manual", Mode: "manual"}
			}
		}
	}
	return assignment
}

func (s *AccountOpsService) ensureManualAccountOpsGroupsFromAccounts(ctx context.Context, accounts []Account) (AccountOpsConfig, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	c, err := s.loadConfig(ctx)
	if err != nil {
		return AccountOpsConfig{}, err
	}
	if changed, reconcileErr := s.reconcileAccountOpsGroups(ctx, &c, accounts); reconcileErr != nil {
		return AccountOpsConfig{}, reconcileErr
	} else if changed {
		c, err = s.persistReconciledAccountOpsConfig(ctx)
		if err != nil {
			return AccountOpsConfig{}, err
		}
	}
	s.config.Store(c)
	return c, nil
}
