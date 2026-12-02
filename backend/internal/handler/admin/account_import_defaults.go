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

// 普通 API Key 创建按表单配置，只有显式选择时才继承导入默认。
func skipSingleAccountImportDefaults(accountType string, useDefaults *bool) bool {
	if useDefaults == nil && accountType == service.AccountTypeAPIKey {
		return true
	}
	return skipAccountImportDefaults(useDefaults)
}
