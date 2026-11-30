package routing

import "context"

type storeContextKey struct{}
type sessionContextKey struct{}
type baseUserContextKey struct{}

// WithStore shares named-session bindings across outbound/config reloads.
func WithStore(ctx context.Context, store *Store) context.Context {
	return context.WithValue(ctx, storeContextKey{}, store)
}

func StoreFromContext(ctx context.Context) *Store {
	store, _ := ctx.Value(storeContextKey{}).(*Store)
	return store
}

// WithSession associates an opaque session identifier with a proxy request.
// Authentication is handled independently by the inbound that sets this value.
func WithSession(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, sessionContextKey{}, key)
}

func SessionFromContext(ctx context.Context) string {
	key, _ := ctx.Value(sessionContextKey{}).(string)
	return key
}

// WithBaseUser records the account name a proxy username belongs to. Session
// requests authenticate as "account.session", so pool lookup must use the
// account name rather than the session-qualified username.
func WithBaseUser(ctx context.Context, base string) context.Context {
	if base == "" {
		return ctx
	}
	return context.WithValue(ctx, baseUserContextKey{}, base)
}

// BaseUserFromContext returns the account name behind the proxy username, or
// "" when the inbound did not record one.
func BaseUserFromContext(ctx context.Context) string {
	base, _ := ctx.Value(baseUserContextKey{}).(string)
	return base
}
