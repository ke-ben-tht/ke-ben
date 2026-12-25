package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"keben/internal/store"
)

func TestProfileAvatarUpdatesOnlyAcceptPresets(t *testing.T) {
	t.Parallel()

	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedRouteSchool(t, st, "sch_avatar")
	seedRouteUserWithToken(t, st, "stu_avatar", "stu_avatar", store.RoleStudent, "sch_avatar", "", "tok_avatar")
	h := New(st, nil)
	t.Cleanup(h.Close)
	routes := h.Routes()

	const preferencesPath = "/api/me/preferences"
	const token = "tok_avatar"
	assertProfile := func(body []byte, avatar string, silent bool) {
		t.Helper()
		var user store.User
		if err := json.Unmarshal(body, &user); err != nil {
			t.Fatal(err)
		}
		if user.ID != "stu_avatar" || user.Prefs.AvatarID != avatar || user.Prefs.SilentVibrate != silent {
			t.Fatalf("unexpected profile: %+v", user)
		}
	}

	assertProfile(doCaseJSONRequest(t, routes, http.MethodGet, "/api/me", token, "", http.StatusOK).Body.Bytes(), "", false)
	assertProfile(doCaseJSONRequest(t, routes, http.MethodPatch, preferencesPath, token, `{"avatar_id":"fox"}`, http.StatusOK).Body.Bytes(), "fox", false)
	doCaseJSONRequest(t, routes, http.MethodPatch, preferencesPath, token, `{"avatar_id":"https://example.com/profile.png"}`, http.StatusBadRequest)
	doCaseJSONRequest(t, routes, http.MethodPatch, preferencesPath, token, `{"avatar_url":"https://example.com/profile.png"}`, http.StatusBadRequest)
	assertProfile(doCaseJSONRequest(t, routes, http.MethodPatch, preferencesPath, token, `{"silent_vibrate":true}`, http.StatusOK).Body.Bytes(), "fox", true)
	assertProfile(doCaseJSONRequest(t, routes, http.MethodGet, "/api/me", token, "", http.StatusOK).Body.Bytes(), "fox", true)
	assertProfile(doCaseJSONRequest(t, routes, http.MethodPatch, preferencesPath, token, `{"avatar_id":""}`, http.StatusOK).Body.Bytes(), "", true)
}
