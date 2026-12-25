package api

import (
	"bytes"
	"context"
	"net/http"
	"strings"

	"keben/internal/store"
)

func (h *Handler) registerAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/schools", h.requireAuth(store.RoleAdmin)(h.listAdminSchools))
	mux.HandleFunc("POST /api/admin/schools", h.requireAuth(store.RoleAdmin)(h.createAdminSchool))
	mux.HandleFunc("PATCH /api/admin/schools/{id}", h.requireAuth(store.RoleAdmin)(h.updateAdminSchool))
	mux.HandleFunc("GET /api/admin/invites", h.requireAuth(store.RoleAdmin)(h.listAdminInvites))
	mux.HandleFunc("POST /api/admin/schools/{id}/invites", h.requireAuth(store.RoleAdmin)(h.createAdminSchoolInvite))

	mux.HandleFunc("GET /api/admin/users", h.requireAuth(store.RoleAdmin)(h.listAdminUsers))
	mux.HandleFunc("POST /api/admin/users", h.requireAuth(store.RoleAdmin)(h.createAdminUser))
	mux.HandleFunc("PATCH /api/admin/users/{id}/status", h.requireAuth(store.RoleAdmin)(h.updateAdminUserStatus))
	mux.HandleFunc("POST /api/admin/users/{id}/reset-password", h.requireAuth(store.RoleAdmin)(h.resetAdminUserPassword))
	mux.HandleFunc("PUT /api/admin/users/{id}/schools", h.requireAuth(store.RoleAdmin)(h.setAdminCounselorSchools))
}

func (h *Handler) listAdminSchools(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	key := responseCacheKey{
		route:   cachedRouteAdminSchools,
		role:    user.Role,
		scopeID: strings.TrimSpace(user.SchoolID),
	}
	preExt, preSchool, cacheable := h.store.SchoolsCacheToken()
	preVer := responseCacheVersion{v0: preExt, v1: preSchool}
	var shardIdx uint32
	var bucketIdx uint
	var keyHash uint64
	if cacheable {
		var hit bool
		shardIdx, bucketIdx, keyHash, hit = h.tryServeCachedJSONLocate(w, req, key, preVer, 0)
		if hit {
			return
		}
	}
	actor := *user
	h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
		schools, err := h.store.ListSchoolsView(ctx, actor)
		if err != nil {
			return responseCacheVersion{}, false, err
		}
		if err := marshalJSONWithNewline(buf, &schools); err != nil {
			return responseCacheVersion{}, false, err
		}
		postExt, postSchool, postOK := h.store.SchoolsCacheToken()
		return responseCacheVersion{v0: postExt, v1: postSchool}, postOK, nil
	})
}

func (h *Handler) createAdminSchool(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeAdminWriteUser, key: user.ID}, adminWriteUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in store.CreateSchoolInput
	if !decodeJSON(w, req, &in, 8192) {
		return
	}

	created, err := h.store.CreateManagedSchool(req.Context(), user, in)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, &created)
}

func (h *Handler) updateAdminSchool(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeAdminWriteUser, key: user.ID}, adminWriteUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in store.UpdateSchoolInput
	if !decodeJSON(w, req, &in, 8192) {
		return
	}

	updated, err := h.store.UpdateManagedSchool(req.Context(), user, req.PathValue("id"), in)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &updated)
}

func (h *Handler) listAdminInvites(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	schoolFilter := strings.TrimSpace(queryParam(req.URL.RawQuery, "school_id"))
	key := responseCacheKey{
		route:   cachedRouteAdminInvites,
		role:    user.Role,
		actorID: strings.TrimSpace(user.SchoolID),
		scopeID: schoolFilter,
	}
	preExt, preInvites, preSchool, cacheable := h.store.AdminInvitesCacheToken()
	preVer := responseCacheVersion{v0: preExt, v1: preInvites, v2: preSchool}
	var shardIdx uint32
	var bucketIdx uint
	var keyHash uint64
	if cacheable {
		var hit bool
		shardIdx, bucketIdx, keyHash, hit = h.tryServeCachedJSONLocate(w, req, key, preVer, 0)
		if hit {
			return
		}
	}
	actor := *user
	h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
		invites, err := h.store.ListSchoolInviteCodesView(ctx, actor, schoolFilter)
		if err != nil {
			return responseCacheVersion{}, false, err
		}
		if err := marshalJSONWithNewline(buf, &invites); err != nil {
			return responseCacheVersion{}, false, err
		}
		postExt, postInvites, postSchool, postOK := h.store.AdminInvitesCacheToken()
		return responseCacheVersion{v0: postExt, v1: postInvites, v2: postSchool}, postOK, nil
	})
}

func (h *Handler) createAdminSchoolInvite(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeAdminWriteUser, key: user.ID}, adminWriteUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in store.CreateInviteCodeInput
	if !decodeJSON(w, req, &in, 8192) {
		return
	}

	invite, err := h.store.CreateManagedInviteCode(req.Context(), user, req.PathValue("id"), in)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, &invite)
}

func (h *Handler) listAdminUsers(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var rawSchoolFilter, rawRoleFilter string
	var seenSchool, seenRole bool
	for remaining := req.URL.RawQuery; remaining != ""; {
		var seg string
		if amp := strings.IndexByte(remaining, '&'); amp >= 0 {
			seg = remaining[:amp]
			remaining = remaining[amp+1:]
		} else {
			seg = remaining
			remaining = ""
		}
		k, v, ok := parseQueryKeyVal(seg)
		if !ok {
			continue
		}
		switch k {
		case "school_id":
			if !seenSchool {
				rawSchoolFilter = v
				seenSchool = true
			}
		case "role":
			if !seenRole {
				rawRoleFilter = v
				seenRole = true
			}
		}
	}
	schoolFilter := strings.TrimSpace(rawSchoolFilter)
	roleFilter := strings.ToLower(strings.TrimSpace(rawRoleFilter))
	key := responseCacheKey{
		route:         cachedRouteAdminUsers,
		role:          user.Role,
		actorID:       strings.TrimSpace(user.SchoolID),
		scopeID:       schoolFilter,
		primaryFilter: roleFilter,
	}
	preExt, preUsers, preAssign, preSchool, cacheable := h.store.AdminUsersCacheToken()
	preVer := responseCacheVersion{v0: preExt, v1: preUsers, v2: preAssign, v3: preSchool}
	var shardIdx uint32
	var bucketIdx uint
	var keyHash uint64
	if cacheable {
		var hit bool
		shardIdx, bucketIdx, keyHash, hit = h.tryServeCachedJSONLocate(w, req, key, preVer, 0)
		if hit {
			return
		}
	}
	actor := *user
	h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, preVer, cacheable, 0, func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error) {
		users, err := h.store.ListManagedUsersFilteredView(ctx, actor, schoolFilter, roleFilter)
		if err != nil {
			return responseCacheVersion{}, false, err
		}
		if err := marshalJSONWithNewline(buf, &users); err != nil {
			return responseCacheVersion{}, false, err
		}
		postExt, postUsers, postAssign, postSchool, postOK := h.store.AdminUsersCacheToken()
		return responseCacheVersion{v0: postExt, v1: postUsers, v2: postAssign, v3: postSchool}, postOK, nil
	})
}

func (h *Handler) createAdminUser(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeAdminWriteUser, key: user.ID}, adminWriteUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in store.CreateManagedUserInput
	if !decodeJSON(w, req, &in, 8192) {
		return
	}

	created, err := h.store.CreateManagedUser(req.Context(), user, in)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, &created)
}

func (h *Handler) updateAdminUserStatus(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeAdminWriteUser, key: user.ID}, adminWriteUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in store.UpdateManagedUserStatusInput
	if !decodeJSON(w, req, &in, 4096) {
		return
	}

	updated, err := h.store.SetManagedUserStatus(req.Context(), user, req.PathValue("id"), in.Status)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	if updated.Status != store.UserStatusActive {
		h.revokeUserActiveSessions(updated.ID)
	}
	writeJSON(w, http.StatusOK, &updated)
}

func (h *Handler) resetAdminUserPassword(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeAdminWriteUser, key: user.ID}, adminWriteUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in store.ResetManagedUserPasswordInput
	if !decodeJSON(w, req, &in, 4096) {
		return
	}

	updated, err := h.store.ResetManagedUserPassword(req.Context(), user, req.PathValue("id"), in.Password)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	h.revokeUserActiveSessions(updated.ID)
	writeJSON(w, http.StatusOK, &updated)
}

func (h *Handler) setAdminCounselorSchools(w http.ResponseWriter, req *http.Request) {
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopeAdminWriteUser, key: user.ID}, adminWriteUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in store.SetCounselorSchoolsInput
	if !decodeJSON(w, req, &in, 8192) {
		return
	}

	updated, err := h.store.SetManagedCounselorSchools(req.Context(), user, req.PathValue("id"), in.SchoolIDs)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	if h.cases != nil && h.cases.hub != nil {
		h.cases.hub.DisconnectUser(updated.ID)
	}
	writeJSON(w, http.StatusOK, &updated)
}
