package ledger

import "context"

type panelSessionCtxKey struct{}
type bearerTokenCtxKey struct{}

// WithPanelSession attaches the caller's platform session cookie value to the request context
// for server-side ClearLedger runtime proxy forwarding. Never log or expose this value.
func WithPanelSession(ctx context.Context, sessionCookie string) context.Context {
	if sessionCookie == "" {
		return ctx
	}
	return context.WithValue(ctx, panelSessionCtxKey{}, sessionCookie)
}

// PanelSessionFromContext extracts the platform session cookie value from context.
func PanelSessionFromContext(ctx context.Context) string {
	v, _ := ctx.Value(panelSessionCtxKey{}).(string)
	return v
}

// WithBearerToken attaches the caller's verified OAuth2 access token to the context.
func WithBearerToken(ctx context.Context, token string) context.Context {
	if token == "" {
		return ctx
	}
	return context.WithValue(ctx, bearerTokenCtxKey{}, token)
}

// BearerTokenFromContext extracts the caller's OAuth2 access token from context.
func BearerTokenFromContext(ctx context.Context) string {
	v, _ := ctx.Value(bearerTokenCtxKey{}).(string)
	return v
}
