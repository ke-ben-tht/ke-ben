package api

import (
	"net/http"

	"keben/internal/store"
)

func (h *Handler) registerAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/logout", h.requireAuth()(h.logout))
	mux.HandleFunc("POST /api/auth/register-student", h.registerStudent)
	mux.HandleFunc("PATCH /api/me/preferences", h.requireAuth()(h.updatePreferences))
	mux.HandleFunc("PUT /api/me/passcode", h.requireAuth()(h.setPasscode))
	mux.HandleFunc("POST /api/me/passcode/verify", h.requireAuth()(h.verifyPasscode))
	mux.HandleFunc("POST /api/me/passkey/register/options", h.requireAuth("student")(h.passkeyOptions(true)))
	mux.HandleFunc("POST /api/me/passkey/register/verify", h.requireAuth("student")(h.passkeyVerify(true)))
	mux.HandleFunc("POST /api/me/passkey/unlock/options", h.requireAuth("student")(h.passkeyOptions(false)))
	mux.HandleFunc("POST /api/me/passkey/unlock/verify", h.requireAuth("student")(h.passkeyVerify(false)))
	mux.HandleFunc("DELETE /api/me/passkeys", h.requireAuth("student")(h.deletePasskeys))
}

func (h *Handler) logout(w http.ResponseWriter, req *http.Request) {
	rawToken := bearerToken(req)
	if err := h.store.Logout(req.Context(), rawToken); err != nil {
		h.writeStoreError(w, err)
		return
	}
	tokenDigest, tokenHash, hasToken := tokenDigestAndHashFromRequest(w, req)
	if hasToken {
		h.forgetValidTokenDigest(tokenDigest)
	}
	if h.cases != nil {
		if h.cases.hub != nil {
			h.cases.hub.DisconnectToken(tokenHash)
		}
		if h.cases.schoolHub != nil {
			h.cases.schoolHub.DisconnectToken(tokenHash)
		}
		if h.cases.studentHub != nil {
			h.cases.studentHub.DisconnectToken(tokenHash)
		}
	}
	if h.friendsHub != nil {
		h.friendsHub.DisconnectToken(tokenHash)
	}
	writeJSON(w, http.StatusOK, statusResponse{Status: "logged_out"})
}

func (h *Handler) registerStudent(w http.ResponseWriter, req *http.Request) {
	if allowed, retryAfter := h.allowPublicAttempt(rateKey{scope: rateScopeRegisterIP, key: h.rateLimitClientIP(req)}, h.effectiveRegisterIPLimit()); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in store.RegisterStudentInput
	if !decodeJSON(w, req, &in, 4096) {
		return
	}

	preExt, preAuthSeq := h.store.AuthCacheGen()
	user, token, err := h.store.RegisterStudent(req.Context(), in)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	if user.Status == store.UserStatusActive {
		h.rememberValidTokenIfFreshRaw(token, user.ID, preExt, preAuthSeq)
	}
	resp := authResponse{User: user, Token: token}
	bufPtr := borrowJSONByteSlice()
	*bufPtr = append(appendAuthResponseJSON(*bufPtr, &resp), '\n')
	writeJSONBytes(w, http.StatusCreated, *bufPtr)
	releaseJSONByteSlice(bufPtr)
}

func (h *Handler) updatePreferences(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopePreferencesUser, key: user.ID}, preferencesUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var patch store.UserPreferencesPatch
	if !decodeJSON(w, req, &patch, 4096) {
		return
	}

	updated, err := h.store.PatchPreferences(req.Context(), user.ID, patch)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &updated)
}

func (h *Handler) setPasscode(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopePasscodeUser, key: user.ID}, passcodeUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in store.SetPasscodeInput
	if !decodeJSON(w, req, &in, 1024) {
		return
	}

	updated, err := h.store.SetPasscode(req.Context(), user.ID, in)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	if h.passkeys != nil {
		h.passkeys.clearUser(user.ID)
	}
	writeJSON(w, http.StatusOK, &updated)
}

func (h *Handler) verifyPasscode(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopePasscodeUser, key: user.ID}, passcodeUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in store.VerifyPasscodeInput
	if !decodeJSON(w, req, &in, 1024) {
		return
	}

	valid, err := h.store.VerifyPasscode(req.Context(), user.ID, in.Passcode)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, passcodeValidResponse{Valid: valid})
}
