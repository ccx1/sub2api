package payment

import "context"

type selectionKey struct{}

type selectionOptions struct {
	pinnedID string
	preview  bool
}

// WithInstanceSelection lets checkout preview an instance or reuse its quote.
func WithInstanceSelection(ctx context.Context, pinnedID string, preview bool) context.Context {
	return context.WithValue(ctx, selectionKey{}, selectionOptions{pinnedID: pinnedID, preview: preview})
}

func instanceSelectionOptions(ctx context.Context) selectionOptions {
	opts, _ := ctx.Value(selectionKey{}).(selectionOptions)
	return opts
}
