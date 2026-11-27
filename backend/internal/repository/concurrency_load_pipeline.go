package repository

import (
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// Redis pipeline 只返回首个错误；前面的缺省 GET 不能掩盖后续 WRONGTYPE/ACL。
func validateLoadPipeline(commands []redis.Cmder, execErr error) error {
	if execErr != nil && !errors.Is(execErr, redis.Nil) {
		return fmt.Errorf("load pipeline: %w", execErr)
	}
	for _, command := range commands {
		err := command.Err()
		if err != nil && !(command.Name() == "get" && errors.Is(err, redis.Nil)) {
			return fmt.Errorf("load pipeline %s: %w", command.Name(), err)
		}
	}
	return nil
}
