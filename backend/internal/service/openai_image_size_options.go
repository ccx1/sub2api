package service

import (
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func ValidateOpenAIImageSizeTiersExtra(extra map[string]any) error {
	raw, exists := extra[AccountExtraOpenAIImageSizeTiers]
	if !exists {
		return nil
	}
	var values []string
	switch list := raw.(type) {
	case []string:
		values = list
	case []any:
		for _, value := range list {
			text, ok := value.(string)
			if !ok {
				return infraerrors.BadRequest("INVALID_IMAGE_SIZE_TIERS", "生图尺寸档位无效")
			}
			values = append(values, text)
		}
	default:
		return infraerrors.BadRequest("INVALID_IMAGE_SIZE_TIERS", "生图尺寸档位须为数组")
	}
	for _, value := range values {
		switch strings.ToUpper(strings.TrimSpace(value)) {
		case "1K", "2K", "4K":
		default:
			return infraerrors.BadRequest("INVALID_IMAGE_SIZE_TIERS", "生图尺寸档位无效")
		}
	}
	return nil
}
