package auth

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"google.golang.org/api/idtoken"
)

type ctxKey string

const userIdentityKey ctxKey = "culturecraft_user_identity"

// UserIdentity represents the authenticated caller extracted from IAP or local dev mode.
type UserIdentity struct {
	Email   string
	Subject string
	Source  string // "iap" or "local"
}

// ContextWithIdentity attaches a UserIdentity to ctx.
func ContextWithIdentity(ctx context.Context, id UserIdentity) context.Context {
	return context.WithValue(ctx, userIdentityKey, id)
}

// IdentityFromContext extracts UserIdentity from ctx, if present.
func IdentityFromContext(ctx context.Context) (UserIdentity, bool) {
	id, ok := ctx.Value(userIdentityKey).(UserIdentity)
	return id, ok
}

// TokenValidator validates a signed IAP JWT and returns its claims.
type TokenValidator interface {
	Validate(ctx context.Context, jwtToken, audience string) (*idtoken.Payload, error)
}

type googleIDTokenValidator struct{}

func (googleIDTokenValidator) Validate(ctx context.Context, jwtToken, audience string) (*idtoken.Payload, error) {
	return idtoken.Validate(ctx, jwtToken, audience)
}

// IAPMiddleware verifies Google Cloud Identity-Aware Proxy (IAP) JWT assertions
// on incoming HTTP requests when mode == "iap", or injects a synthetic local
// user identity when mode == "local".
type IAPMiddleware struct {
	mode      string
	audience  string
	validator TokenValidator
}

// NewIAPMiddleware creates a new IAP verification middleware.
func NewIAPMiddleware(mode, audience string) *IAPMiddleware {
	return &IAPMiddleware{
		mode:      mode,
		audience:  audience,
		validator: googleIDTokenValidator{},
	}
}

// Wrap wraps an http.Handler with IAP JWT authentication.
func (m *IAPMiddleware) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.mode != "iap" {
			ctx := ContextWithIdentity(r.Context(), UserIdentity{
				Email:   "local-culture-lead@nimbustech.example",
				Subject: "local-dev-user",
				Source:  "local",
			})
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		assertion := strings.TrimSpace(r.Header.Get("X-Goog-IAP-JWT-Assertion"))
		if assertion == "" {
			http.Error(w, "unauthorized: missing IAP JWT assertion", http.StatusUnauthorized)
			return
		}

		payload, err := m.validator.Validate(r.Context(), assertion, m.audience)
		if err != nil {
			http.Error(w, fmt.Sprintf("unauthorized: invalid IAP JWT: %v", err), http.StatusUnauthorized)
			return
		}

		email, _ := payload.Claims["email"].(string)
		if email == "" {
			http.Error(w, "unauthorized: IAP token missing email claim", http.StatusUnauthorized)
			return
		}

		ctx := ContextWithIdentity(r.Context(), UserIdentity{
			Email:   email,
			Subject: payload.Subject,
			Source:  "iap",
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
