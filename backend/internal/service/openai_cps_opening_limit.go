package service

import (
	"context"
	"errors"
	"sync"
)

var errOpenAICPSOpeningCapacity = errors.New("CPS global websocket opening capacity is exhausted")

func (r *openAICPSRuntime) acquireOpeningSlot(ctx context.Context, required bool) (func(), error) {
	if required {
		select {
		case r.openingSlots <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	} else {
		select {
		case r.openingSlots <- struct{}{}:
		default:
			return nil, errOpenAICPSOpeningCapacity
		}
	}
	var once sync.Once
	return func() { once.Do(func() { <-r.openingSlots }) }, nil
}
