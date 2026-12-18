package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"keben/internal/store"
)

const (
	passkeyLifetime             = 90 * time.Second
	passkeyAttemptsPerMinute    = 24
	maxPasskeyCeremonies        = 4096
	maxPasskeyCeremoniesPerUser = 8
)

type passkeyUser struct {
	user        store.User
	credentials webauthn.Credentials
}

func (u passkeyUser) WebAuthnID() []byte                         { return []byte(u.user.ID) }
func (u passkeyUser) WebAuthnName() string                       { return u.user.Username }
func (u passkeyUser) WebAuthnDisplayName() string                { return u.user.Username }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

type passkeyCeremony struct {
	session          webauthn.SessionData
	userID           string
	tokenHash        string
	origin           string
	registration     bool
	passcodeRevision string
}

type passkeyExpiryNode struct {
	id        string
	expires   time.Time
	heapIndex int
}

type passkeyExpiryMinHeap []*passkeyExpiryNode

func (h *passkeyExpiryMinHeap) push(item *passkeyExpiryNode) {
	item.heapIndex = len(*h)
	*h = append(*h, item)
	h.siftUp(item.heapIndex)
}

func (h *passkeyExpiryMinHeap) pop() *passkeyExpiryNode {
	return h.removeAt(0)
}

func (h *passkeyExpiryMinHeap) removeAt(idx int) *passkeyExpiryNode {
	old := *h
	last := len(old) - 1
	item := old[idx]
	if idx != last {
		old[idx] = old[last]
		old[idx].heapIndex = idx
	}
	old[last] = nil
	item.heapIndex = -1
	*h = old[:last]
	if idx < len(*h) {
		h.fix(idx)
	}
	return item
}

func (h *passkeyExpiryMinHeap) fix(idx int) {
	if !h.siftDown(idx) {
		h.siftUp(idx)
	}
}

func (h passkeyExpiryMinHeap) siftDown(startIdx int) bool {
	n := len(h)
	idx := startIdx
	root := h[idx]
	rootExp := root.expires
	for {
		left := idx*2 + 1
		if left >= n {
			break
		}
		smallest := left
		smallestNode := h[left]
		if right := left + 1; right < n {
			if rightNode := h[right]; rightNode.expires.Before(smallestNode.expires) {
				smallest = right
				smallestNode = rightNode
			}
		}
		if !smallestNode.expires.Before(rootExp) {
			break
		}
		h[idx] = smallestNode
		smallestNode.heapIndex = idx
		idx = smallest
	}
	if idx > startIdx {
		h[idx] = root
		root.heapIndex = idx
		return true
	}
	return false
}

func (h passkeyExpiryMinHeap) siftUp(startIdx int) {
	idx := startIdx
	item := h[idx]
	itemExp := item.expires
	for idx > 0 {
		parentIdx := (idx - 1) / 2
		parentNode := h[parentIdx]
		if !itemExp.Before(parentNode.expires) {
			break
		}
		h[idx] = parentNode
		parentNode.heapIndex = idx
		idx = parentIdx
	}
	if idx != startIdx {
		h[idx] = item
		item.heapIndex = idx
	}
}

type passkeyService struct {
	origins        map[string]*webauthn.WebAuthn
	mu             sync.Mutex
	pending        map[string]passkeyCeremony
	expiryNodes    map[string]*passkeyExpiryNode
	expiryHeap     passkeyExpiryMinHeap
	perUser        map[string]int
	userChallenges map[string][]string
}

func newPasskeyService(log *slog.Logger, webHost, extraOrigins string) *passkeyService {
	svc := &passkeyService{
		origins:        make(map[string]*webauthn.WebAuthn),
		pending:        make(map[string]passkeyCeremony),
		expiryNodes:    make(map[string]*passkeyExpiryNode),
		perUser:        make(map[string]int),
		userChallenges: make(map[string][]string),
	}
	var origins []string
	if strings.TrimSpace(webHost) == "" && strings.TrimSpace(extraOrigins) == "" {
		origins = []string{"http://localhost:5173", "http://localhost:4173"}
	}
	if host := strings.TrimSpace(webHost); host != "" {
		origins = append(origins, "https://"+host)
	}
	if strings.TrimSpace(extraOrigins) != "" {
		origins = append(origins, strings.Split(extraOrigins, ",")...)
	}
	for _, candidate := range origins {
		origin := strings.TrimSpace(candidate)
		if origin == "" {
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil {
			log.Warn("ignoring invalid passkey origin")
			continue
		}
		scheme := strings.ToLower(parsed.Scheme)
		host := strings.ToLower(parsed.Host)
		rpID := strings.ToLower(parsed.Hostname())
		normalizedOrigin := scheme + "://" + host
		if rpID == "" || parsed.User != nil || !strings.EqualFold(origin, normalizedOrigin) ||
			(scheme != "https" && (scheme != "http" || rpID != "localhost")) {
			log.Warn("ignoring invalid passkey origin")
			continue
		}
		timeout := webauthn.TimeoutConfig{Enforce: true, Timeout: passkeyLifetime}
		rp, err := webauthn.New(&webauthn.Config{
			RPID:          rpID,
			RPDisplayName: "Kề Bên",
			RPOrigins:     []string{normalizedOrigin},
			AuthenticatorSelection: protocol.AuthenticatorSelection{
				ResidentKey:      protocol.ResidentKeyRequirementRequired,
				UserVerification: protocol.VerificationRequired,
			},
			Timeouts: webauthn.TimeoutsConfig{Registration: timeout, Login: timeout},
		})
		if err != nil {
			log.Warn("ignoring invalid passkey relying party configuration")
			continue
		}
		svc.origins[normalizedOrigin] = rp
	}
	return svc
}

func (s *passkeyService) save(ceremony passkeyCeremony) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		s.pending = make(map[string]passkeyCeremony)
	}
	if s.expiryNodes == nil {
		s.expiryNodes = make(map[string]*passkeyExpiryNode)
	}
	if s.perUser == nil {
		s.perUser = make(map[string]int)
	}
	if s.userChallenges == nil {
		s.userChallenges = make(map[string][]string)
	}
	now := time.Now()
	for len(s.expiryHeap) > 0 && !s.expiryHeap[0].expires.After(now) {
		expired := s.expiryHeap.pop()
		delete(s.expiryNodes, expired.id)
		if cur, ok := s.pending[expired.id]; ok {
			s.drop(expired.id, cur.userID)
		}
	}
	id := ceremony.session.Challenge
	if _, exists := s.pending[id]; exists {
		return false
	}
	if len(s.pending) >= maxPasskeyCeremonies || s.perUser[ceremony.userID] >= maxPasskeyCeremoniesPerUser {
		return false
	}
	s.perUser[ceremony.userID]++
	s.pending[id] = ceremony
	node := &passkeyExpiryNode{
		id:      id,
		expires: ceremony.session.Expires,
	}
	s.expiryNodes[id] = node
	s.expiryHeap.push(node)
	s.userChallenges[ceremony.userID] = append(s.userChallenges[ceremony.userID], id)
	return true
}

func (s *passkeyService) take(id string, userID, tokenHash, origin string, registration bool) (passkeyCeremony, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ceremony, ok := s.pending[id]
	if !ok || ceremony.userID != userID || ceremony.tokenHash != tokenHash || ceremony.origin != origin || ceremony.registration != registration {
		return passkeyCeremony{}, false
	}
	s.drop(id, ceremony.userID)
	return ceremony, ceremony.session.Expires.After(time.Now())
}

func (s *passkeyService) drop(id, userID string) {
	delete(s.pending, id)
	if node, ok := s.expiryNodes[id]; ok {
		if node.heapIndex >= 0 && node.heapIndex < len(s.expiryHeap) {
			s.expiryHeap.removeAt(node.heapIndex)
		}
		delete(s.expiryNodes, id)
	}
	if ids := s.userChallenges[userID]; len(ids) > 0 {
		for i, cid := range ids {
			if cid == id {
				last := len(ids) - 1
				ids[i] = ids[last]
				ids[last] = ""
				ids = ids[:last]
				break
			}
		}
		if len(ids) == 0 {
			delete(s.userChallenges, userID)
		} else {
			s.userChallenges[userID] = ids
		}
	}
	if n := s.perUser[userID] - 1; n > 0 {
		s.perUser[userID] = n
	} else {
		delete(s.perUser, userID)
	}
}

func (s *passkeyService) clearUser(userID string) {
	if s == nil || userID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.perUser[userID] == 0 && len(s.userChallenges[userID]) == 0 {
		return
	}
	if ids := s.userChallenges[userID]; len(ids) > 0 {
		for _, id := range ids {
			delete(s.pending, id)
			if node, ok := s.expiryNodes[id]; ok {
				if node.heapIndex >= 0 && node.heapIndex < len(s.expiryHeap) {
					s.expiryHeap.removeAt(node.heapIndex)
				}
				delete(s.expiryNodes, id)
			}
		}
		delete(s.userChallenges, userID)
	} else if len(s.pending) > 0 {
		for id, ceremony := range s.pending {
			if ceremony.userID == userID {
				delete(s.pending, id)
				if node, ok := s.expiryNodes[id]; ok {
					if node.heapIndex >= 0 && node.heapIndex < len(s.expiryHeap) {
						s.expiryHeap.removeAt(node.heapIndex)
					}
					delete(s.expiryNodes, id)
				}
			}
		}
	}
	delete(s.perUser, userID)
}

func (h *Handler) passkeyRequest(w http.ResponseWriter, req *http.Request) (store.User, *webauthn.WebAuthn, string, bool) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := userFromRequest(w, req)
	if !ok {
		return user, nil, "", false
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopePasskeyUser, key: user.ID}, passkeyAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return user, nil, "", false
	}
	normalizedOrigin := strings.ToLower(strings.TrimSpace(req.Header.Get("Origin")))
	rp := h.passkeys.origins[normalizedOrigin]
	if rp == nil {
		writeError(w, http.StatusForbidden, "passkeys unavailable for this origin")
		return user, nil, "", false
	}
	return user, rp, normalizedOrigin, true
}

func (h *Handler) loadPasskeyUser(req *http.Request, user store.User, rpID string) (passkeyUser, []store.PasskeyRecord, error) {
	account := passkeyUser{user: user}
	records, err := h.store.Passkeys(req.Context(), user.ID, rpID)
	if err != nil {
		return account, nil, err
	}
	for _, record := range records {
		var credential webauthn.Credential
		if err := json.Unmarshal(record.JSON, &credential); err != nil {
			return account, nil, err
		}
		account.credentials = append(account.credentials, credential)
	}
	return account, records, nil
}

func (h *Handler) passkeyOptions(registration bool) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, rp, normalizedOrigin, ok := h.passkeyRequest(w, req)
		if !ok {
			return
		}
		ceremony := passkeyCeremony{
			userID: user.ID, tokenHash: hashBearerToken(bearerToken(req)),
			origin: normalizedOrigin, registration: registration,
		}
		if registration {
			var in store.VerifyPasscodeInput
			if !decodeJSON(w, req, &in, 1024) {
				return
			}
			if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopePasscodeUser, key: user.ID}, passcodeUserAttemptsPerMinute); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
			revision, err := h.store.PasscodeRevision(req.Context(), user.ID)
			if err != nil {
				h.writeStoreError(w, err)
				return
			}
			valid, err := h.store.VerifyPasscode(req.Context(), user.ID, in.Passcode)
			if err != nil {
				h.writeStoreError(w, err)
				return
			}
			if !valid {
				writeError(w, http.StatusUnprocessableEntity, "invalid passcode for passkey registration")
				return
			}
			ceremony.passcodeRevision = revision
		}

		account, _, err := h.loadPasskeyUser(req, user, rp.Config.RPID)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		var options any
		var session *webauthn.SessionData
		if registration {
			if len(account.credentials) >= store.MaxPasskeysPerRP {
				writeError(w, http.StatusConflict, "passkey limit reached")
				return
			}
			options, session, err = rp.BeginRegistration(account, webauthn.WithExclusions(account.credentials.CredentialDescriptors()))
		} else {
			if len(account.credentials) == 0 {
				writeError(w, http.StatusNotFound, "no registered passkey")
				return
			}
			options, session, err = rp.BeginLogin(account)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not start passkey verification")
			return
		}
		ceremony.session = *session
		if !h.passkeys.save(ceremony) {
			writeError(w, http.StatusServiceUnavailable, "passkey verification busy")
			return
		}
		writeJSON(w, http.StatusOK, struct {
			ID      string `json:"id"`
			Options any    `json:"options"`
		}{session.Challenge, options})
	}
}

func (h *Handler) passkeyVerify(registration bool) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		user, rp, normalizedOrigin, ok := h.passkeyRequest(w, req)
		if !ok {
			return
		}
		var in struct {
			ID         string          `json:"id"`
			Credential json.RawMessage `json:"credential"`
		}
		if !decodeJSON(w, req, &in, 32*1024) {
			return
		}
		ceremony, ok := h.passkeys.take(in.ID, user.ID, hashBearerToken(bearerToken(req)), normalizedOrigin, registration)
		if !ok {
			writeError(w, http.StatusConflict, "passkey challenge expired")
			return
		}

		account, records, err := h.loadPasskeyUser(req, user, rp.Config.RPID)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		var credential *webauthn.Credential
		if registration {
			var parsed *protocol.ParsedCredentialCreationData
			parsed, err = protocol.ParseCredentialCreationResponseBytes(in.Credential)
			if err == nil {
				credential, err = rp.CreateCredential(account, ceremony.session, parsed)
			}
		} else {
			var parsed *protocol.ParsedCredentialAssertionData
			parsed, err = protocol.ParseCredentialRequestResponseBytes(in.Credential)
			if err == nil {
				credential, err = rp.ValidateLogin(account, ceremony.session, parsed)
			}
		}
		if err != nil || credential == nil || credential.Authenticator.CloneWarning {
			writeError(w, http.StatusBadRequest, "invalid passkey response")
			return
		}

		encoded, err := json.Marshal(credential)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		if registration {
			err = h.store.AddPasskey(req.Context(), user.ID, rp.Config.RPID, ceremony.passcodeRevision, store.PasskeyRecord{ID: credential.ID, JSON: encoded})
		} else {
			err = store.ErrValidation
			for _, previous := range records {
				if bytes.Equal(previous.ID, credential.ID) {
					err = h.store.UpdatePasskey(req.Context(), user.ID, rp.Config.RPID, previous, encoded)
					break
				}
			}
		}
		if errors.Is(err, store.ErrValidation) {
			writeError(w, http.StatusConflict, "passkey state changed")
			return
		}
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, passcodeValidResponse{Valid: true})
	}
}

func (h *Handler) deletePasskeys(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := userFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopePasskeyUser, key: user.ID}, passkeyAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in store.VerifyPasscodeInput
	if req.Body != nil && req.ContentLength != 0 {
		if !decodeOptionalJSON(w, req, &in, 1024) {
			return
		}
	}

	_, revErr := h.store.PasscodeRevision(req.Context(), user.ID)
	if revErr == nil {
		if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopePasscodeUser, key: user.ID}, passcodeUserAttemptsPerMinute); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}
		valid, err := h.store.VerifyPasscode(req.Context(), user.ID, in.Passcode)
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		if !valid {
			writeError(w, http.StatusUnprocessableEntity, "invalid passcode for passkey revocation")
			return
		}
	} else if !errors.Is(revErr, store.ErrNotFound) {
		h.writeStoreError(w, revErr)
		return
	}

	if err := h.store.DeleteUserPasskeys(req.Context(), user.ID); err != nil {
		h.writeStoreError(w, err)
		return
	}
	if h.passkeys != nil {
		h.passkeys.clearUser(user.ID)
	}
	writeJSON(w, http.StatusOK, statusResponse{Status: "deleted"})
}
