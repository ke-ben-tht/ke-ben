package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"

	"keben/internal/store"
)

const maxBearerTokenBytes = 256

func sha256BearerToken(token string) [sha256.Size]byte {
	var stackToken [maxBearerTokenBytes]byte
	n := copy(stackToken[:], token)
	return sha256.Sum256(stackToken[:n])
}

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

func userRefFromContext(ctx context.Context) (*store.User, bool) {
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

func userRefFromRequest(w http.ResponseWriter, req *http.Request) (*store.User, bool) {
	if rw := recoveryWriterFromResponse(w); rw != nil && rw.hasAuthedUser {
		return &rw.authedUser, true
	}
	return userRefFromContext(req.Context())
}

func userFromRequest(w http.ResponseWriter, req *http.Request) (store.User, bool) {
	if rw := recoveryWriterFromResponse(w); rw != nil && rw.hasAuthedUser {
		return rw.authedUser, true
	}
	return userFromContext(req.Context())
}

func tokenDigestFromRequest(w http.ResponseWriter, req *http.Request) ([sha256.Size]byte, bool) {
	if rw := recoveryWriterFromResponse(w); rw != nil && rw.hasTokenDigest {
		return rw.tokenDigest, true
	}
	digest, _, ok := digestAndHashBearerToken(bearerToken(req))
	return digest, ok
}

func tokenDigestAndHashFromRequest(w http.ResponseWriter, req *http.Request) ([sha256.Size]byte, string, bool) {
	if rw := recoveryWriterFromResponse(w); rw != nil && rw.hasTokenDigest {
		var encoded [sha256.Size * 2]byte
		hex.Encode(encoded[:], rw.tokenDigest[:])
		return rw.tokenDigest, string(encoded[:]), true
	}
	return digestAndHashBearerToken(bearerToken(req))
}

func (h *Handler) requireAuth(allowedRoles ...string) func(http.HandlerFunc) http.HandlerFunc {
	roleCount := len(allowedRoles)
	var singleRole string
	if roleCount == 1 {
		singleRole = allowedRoles[0]
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			token := bearerToken(req)
			if token == "" {
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			if len(token) > maxBearerTokenBytes {
				if limited, retryAfter := h.checkInvalidAuthRateLimit(req); limited {
					writeRateLimited(w, retryAfter)
					return
				}
				if allowed, retryAfter := h.recordInvalidAuthAttempt(req); !allowed {
					writeRateLimited(w, retryAfter)
					return
				}
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			tokenDigest := sha256BearerToken(token)
			if cachedUser, ok := h.store.AuthenticateTokenDigestCachedOnly(tokenDigest); ok {
				if !h.isKnownValidTokenDigestAt(tokenDigest, 0) {
					preExt, preAuthSeq := h.store.AuthCacheGen()
					if rechecked, stillOK := h.store.AuthenticateTokenDigestCachedOnly(tokenDigest); stillOK && rechecked.ID == cachedUser.ID {
						h.rememberValidTokenIfFresh(tokenDigest, rechecked.ID, preExt, preAuthSeq)
					}
				}
				if roleCount == 1 {
					if cachedUser.Role != singleRole {
						writeError(w, http.StatusForbidden, "forbidden")
						return
					}
				} else if roleCount > 1 && !slices.Contains(allowedRoles, cachedUser.Role) {
					writeError(w, http.StatusForbidden, "forbidden")
					return
				}
				if rw := recoveryWriterFromResponse(w); rw != nil {
					rw.authedUser = cachedUser
					rw.hasAuthedUser = true
					rw.tokenDigest = tokenDigest
					rw.hasTokenDigest = true
					next(w, req)
					return
				}
				copiedUser := cachedUser
				ctx := context.WithValue(req.Context(), userContextKey, &copiedUser)
				next(w, req.WithContext(ctx))
				return
			}
			if limited, retryAfter, nowNano := h.checkInvalidAuthRateLimitAt(req); limited {
				if !h.isKnownValidTokenDigestAt(tokenDigest, nowNano) {
					writeRateLimited(w, retryAfter)
					return
				}
			}

			preExt, preAuthSeq := h.store.AuthCacheGen()
			user, err := h.store.AuthenticateTokenDigest(req.Context(), tokenDigest)
			if errors.Is(err, context.Canceled) {
				return
			}
			if errors.Is(err, store.ErrServerBusy) || errors.Is(err, context.DeadlineExceeded) {
				writeServiceUnavailable(w, 5, "server busy")
				return
			}
			if errors.Is(err, store.ErrAccountDisabled) {
				h.forgetValidTokenDigest(tokenDigest)
				writeError(w, http.StatusForbidden, "account disabled")
				return
			}
			if errors.Is(err, store.ErrInvalidCredentials) || errors.Is(err, store.ErrNotFound) {
				h.forgetValidTokenDigest(tokenDigest)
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
				h.forgetValidTokenDigest(tokenDigest)
				writeError(w, http.StatusForbidden, "account disabled")
				return
			}
			h.rememberValidTokenIfFresh(tokenDigest, user.ID, preExt, preAuthSeq)

			if roleCount == 1 {
				if user.Role != singleRole {
					writeError(w, http.StatusForbidden, "forbidden")
					return
				}
			} else if roleCount > 1 && !slices.Contains(allowedRoles, user.Role) {
				writeError(w, http.StatusForbidden, "forbidden")
				return
			}

			if rw := recoveryWriterFromResponse(w); rw != nil {
				rw.authedUser = user
				rw.hasAuthedUser = true
				rw.tokenDigest = tokenDigest
				rw.hasTokenDigest = true
				next(w, req)
				return
			}
			copiedUser := user
			ctx := context.WithValue(req.Context(), userContextKey, &copiedUser)
			next(w, req.WithContext(ctx))
		}
	}
}
