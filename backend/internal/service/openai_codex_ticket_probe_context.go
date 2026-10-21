package service

import "context"

type codexTicketProbeRequestKey struct{}

// WithCodexTicketProbeRequest marks harvest and business revalidation probes
// so route borrowing can be controlled independently from normal traffic.
func WithCodexTicketProbeRequest(ctx context.Context) context.Context {
	return context.WithValue(ctx, codexTicketProbeRequestKey{}, true)
}

func IsCodexTicketProbeRequest(ctx context.Context) bool {
	value, _ := ctx.Value(codexTicketProbeRequestKey{}).(bool)
	return value
}
