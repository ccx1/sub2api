package admin

import "github.com/Wei-Shaw/sub2api/internal/service"

func codexImportSource(twoFA bool) string {
	if twoFA {
		return service.AccountImportSourceTwoFA
	}
	return service.AccountImportSourceJSON
}

func firstAccountImportOption(item, batch *bool) *bool {
	if item != nil {
		return item
	}
	return batch
}

func skipAccountImportDefaults(useDefaults *bool) bool {
	return useDefaults != nil && !*useDefaults
}
