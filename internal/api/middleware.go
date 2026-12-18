package api

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"keben/internal/store"
)

const maxBearerTokenBytes = 256

type contextKey struct{}

var userContextKey = contextKey{}

func recoveryWriterFromResponse(w http.ResponseWriter) *recoveryResponseWriter {
	for w != nil {
		switch typed := w.(type) {
		case *recoveryResponseWriter:
			return typed
		case *gzipResponseWriter:
			w = typed.w
		default:
			unwrapper, ok := w.(interface{ Unwrap() http.ResponseWriter })
			if !ok {
				return nil
			}
			w = unwrapper.Unwrap()
		}
	}
	return nil
}

func userPtrFromContext(ctx context.Context) (*store.User, bool) {
	switch u := ctx.Value(userContextKey).(type) {
	case *store.User:
		if u == nil {
			return nil, false
		}
		return u, true
	case store.User:
		copied := u
		return &copied, true
	default:
		return nil, false
	}
}

func userFromContext(ctx context.Context) (store.User, bool) {
	switch u := ctx.Value(userContextKey).(type) {
	case *store.User:
		if u == nil {
			return store.User{}, false
		}
		return *u, true
	case store.User:
		return u, true
	default:
		return store.User{}, false
	}
}

func userPtrFromRequest(w http.ResponseWriter, req *http.Request) (*store.User, bool) {
	if rw := recoveryWriterFromResponse(w); rw != nil && rw.hasAuthedUser {
		return &rw.authedUser, true
	}
	return userPtrFromContext(req.Context())
}

func userFromRequest(w http.ResponseWriter, req *http.Request) (store.User, bool) {
	if rw := recoveryWriterFromResponse(w); rw != nil && rw.hasAuthedUser {
		return rw.authedUser, true
	}
	return userFromContext(req.Context())
}

func (h *Handler) requireAuth(allowedRoles ...string) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			token := bearerToken(req)
			if token == "" {
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			if len(token) <= maxBearerTokenBytes {
				if cachedUser, ok := h.store.AuthenticateTokenCachedOnly(token); ok {
					if len(allowedRoles) > 0 && !slices.Contains(allowedRoles, cachedUser.Role) {
						writeError(w, http.StatusForbidden, "forbidden")
						return
					}
					if rw := recoveryWriterFromResponse(w); rw != nil {
						rw.authedUser = cachedUser
						rw.hasAuthedUser = true
						next(w, req)
						return
					}
					ctx := context.WithValue(req.Context(), userContextKey, &cachedUser)
					next(w, req.WithContext(ctx))
					return
				}
			}
			if limited, retryAfter := h.checkInvalidAuthRateLimit(req); limited {
				writeRateLimited(w, retryAfter)
				return
			}
			if len(token) > maxBearerTokenBytes {
				if allowed, retryAfter := h.recordInvalidAuthAttempt(req); !allowed {
					writeRateLimited(w, retryAfter)
					return
				}
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			user, err := h.store.AuthenticateToken(req.Context(), token)
			if errors.Is(err, context.Canceled) {
				return
			}
			if errors.Is(err, store.ErrServerBusy) || errors.Is(err, context.DeadlineExceeded) {
				writeServiceUnavailable(w, 5, "server busy")
				return
			}
			if errors.Is(err, store.ErrAccountDisabled) {
				writeError(w, http.StatusForbidden, "account disabled")
				return
			}
			if errors.Is(err, store.ErrInvalidCredentials) || errors.Is(err, store.ErrNotFound) {
				if allowed, retryAfter := h.recordInvalidAuthAttempt(req); !allowed {
					writeRateLimited(w, retryAfter)
					return
				}
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			if err != nil {
				if h.log != nil {
					h.log.Error("authenticate token failed", "err", err)
				}
				writeError(w, http.StatusInternalServerError, "internal error")
				return
			}

			if user.Status != store.UserStatusActive {
				writeError(w, http.StatusForbidden, "account disabled")
				return
			}

			if len(allowedRoles) > 0 && !slices.Contains(allowedRoles, user.Role) {
				writeError(w, http.StatusForbidden, "forbidden")
				return
			}

			if rw := recoveryWriterFromResponse(w); rw != nil {
				rw.authedUser = user
				rw.hasAuthedUser = true
				next(w, req)
				return
			}
			ctx := context.WithValue(req.Context(), userContextKey, &user)
			next(w, req.WithContext(ctx))
		}
	}
}
