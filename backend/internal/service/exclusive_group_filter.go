package service

import "context"

type exclusiveGroupKindKey struct{}

func WithExclusiveGroupKind(ctx context.Context, kind string) context.Context {
	return context.WithValue(ctx, exclusiveGroupKindKey{}, kind)
}

func ExclusiveGroupKind(ctx context.Context) string {
	kind, _ := ctx.Value(exclusiveGroupKindKey{}).(string)
	return kind
}
