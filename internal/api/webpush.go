package api

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"keben/internal/store"
)

const (
	maxWebPushQueueSize           = 256
	maxWebPushPriorityQueueSize   = 256
	webPushWorkerCount            = 4
	webPushPriorityWorkerCount    = 4
	maxWebPushJobConcurrency      = 8
	maxWebPushPriorityConcurrency = 8
	webPushRequestTimeout         = 8 * time.Second
	webPushDeleteEndpointTimeout  = 2 * time.Second
	webPushShutdownTimeout        = 3 * time.Second
	webPushShutdownHardTimeout    = 2 * time.Second
	webPushBackoffBase            = 5 * time.Second
	webPushBackoffMax             = 15 * time.Minute
	maxWebPushBackoffEntries      = 2048
	maxWebPushEndpointLen         = 2048
	maxWebPushPlaintextBytes      = 3072
	webPushRecordSize             = 4096
	defaultVAPIDSubject           = "mailto:noreply@keben.app"
	maxFriendPushPreviewRunes     = 140
	vapidTokenCacheTTL            = 6 * time.Hour
	maxVAPIDTokenCacheEntries     = 128
)

const (
	webPushCEKInfoStr   = "Content-Encoding: aes128gcm\x00"
	webPushNonceInfoStr = "Content-Encoding: nonce\x00"
)

var (
	webPushAuthInfoPrefix     = []byte("WebPush: info\x00")
	webPushCEKInfo            = []byte(webPushCEKInfoStr)
	webPushNonceInfo          = []byte(webPushNonceInfoStr)
	jwtHeaderES256B64         = base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	headerPushContentEncoding = []string{"aes128gcm"}[:1:1]
	headerPushContentType     = []string{"application/octet-stream"}[:1:1]
	headerPushUrgencyNormal   = []string{"normal"}[:1:1]
	headerPushUrgencyHigh     = []string{"high"}[:1:1]
	headerPushTTLDefault      = []string{"86400"}[:1:1]
	defaultExactWebPushHosts  = map[string]struct{}{
		"fcm.googleapis.com":                {},
		"android.googleapis.com":            {},
		"updates.push.services.mozilla.com": {},
		"web.push.apple.com":                {},
	}
	defaultSuffixWebPushHosts = []string{
		".push.apple.com",
		".notify.windows.com",
		".push.services.mozilla.com",
		".push.opera.com",
		".push.samsungosp.com",
	}
)

type WebPushPayload struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Tag       string `json:"tag,omitempty"`
	URL       string `json:"url,omitempty"`
	ThreadID  string `json:"thread_id,omitempty"`
	CaseID    string `json:"case_id,omitempty"`
	Urgent    bool   `json:"urgent,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
}

type webPushStaffLookup struct {
	schoolID          string
	assignedTo        string
	escalatedToSchool bool
}

type webPushJob struct {
	userIDs              []string
	staffLookup          *webPushStaffLookup
	friendDiscreetUserID string
	friendFallbackTitle  string
	friendFallbackBody   string
	payload              WebPushPayload
	highPriority         bool
	priorityLane         bool
	ttlSeconds           int
}

type endpointBackoffState struct {
	endpoint  string
	failures  int
	nextTryAt time.Time
	heapIndex int
}

func (s *endpointBackoffState) heapBefore(other *endpointBackoffState) bool {
	return s.nextTryAt.Before(other.nextTryAt)
}

func (s *endpointBackoffState) setHeapIndex(idx int) {
	s.heapIndex = idx
}

type loadedVAPIDKeys struct {
	publicKeyB64  string
	publicKeyJSON []byte
	publicRaw     []byte
	privateKey    *ecdsa.PrivateKey
	subject       string
}

type vapidTokenCacheKey struct {
	origin       string
	publicKeyB64 string
	subject      string
}

type cachedVAPIDToken struct {
	header      string
	headerSlice []string
	validUntil  time.Time
}

type webPushDeliveryTask struct {
	ctx           context.Context
	client        *http.Client
	allowLoopback bool
	keys          *loadedVAPIDKeys
	payloadBytes  []byte
	ttlHeader     []string
	urgency       []string
	topic         string
	subscription  store.WebPushSubscription
}

type WebPushDispatcher struct {
	store             *store.Store
	log               *slog.Logger
	allowLoopbackTest bool
	backoffBase       time.Duration

	keyMu      sync.Mutex
	cachedKeys atomic.Pointer[loadedVAPIDKeys]

	vapidMu    sync.RWMutex
	vapidCache map[vapidTokenCacheKey]cachedVAPIDToken

	backoffMu           sync.Mutex
	endpointBackoff     map[string]*endpointBackoffState
	endpointBackoffHeap indexedMinHeap[*endpointBackoffState]

	clientMu sync.RWMutex
	client   *http.Client

	queueMu                sync.Mutex
	normalWorkersStarted   bool
	priorityWorkersStarted bool
	closed                 bool
	queue                  chan webPushJob
	deliverQueue           chan webPushDeliveryTask
	priorityQueue          chan webPushJob
	priorityDeliverQueue   chan webPushDeliveryTask
	ctx                    context.Context
	cancel                 context.CancelFunc
	jobWG                  sync.WaitGroup
	workerWG               sync.WaitGroup
	inFlightDeliverWG      sync.WaitGroup
	deliverWG              sync.WaitGroup
}

func newWebPushDispatcher(st *store.Store, log *slog.Logger) *WebPushDispatcher {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &WebPushDispatcher{
		store:           st,
		log:             log,
		backoffBase:     webPushBackoffBase,
		vapidCache:      make(map[vapidTokenCacheKey]cachedVAPIDToken),
		endpointBackoff: make(map[string]*endpointBackoffState),
		client:          newSSRFSafePushClient(false),
		ctx:             ctx,
		cancel:          cancel,
	}
}

func newSSRFSafePushClient(allowLoopback bool) *http.Client {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return errors.New("invalid push endpoint host")
			}
			ip, parseErr := netip.ParseAddr(host)
			if parseErr != nil {
				return errors.New("invalid push endpoint address")
			}
			if isBlockedPushAddr(ip, allowLoopback) {
				return errors.New("push endpoint targets blocked network address")
			}
			return nil
		},
	}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 6 * time.Second,
		ExpectContinueTimeout: time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			ClientSessionCache: tls.NewLRUClientSessionCache(64),
		},
	}
	return &http.Client{
		Timeout:   webPushRequestTimeout,
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (d *WebPushDispatcher) setHTTPClientForTest(client *http.Client, allowLoopback bool) {
	if d == nil {
		return
	}
	d.clientMu.Lock()
	d.client = client
	d.allowLoopbackTest = allowLoopback
	d.clientMu.Unlock()
}

func (d *WebPushDispatcher) Close() {
	if d == nil {
		return
	}
	d.queueMu.Lock()
	alreadyClosed := d.closed
	d.closed = true
	var normalDeliverQueue chan webPushDeliveryTask
	var priorityDeliverQueue chan webPushDeliveryTask
	if !alreadyClosed {
		if d.normalWorkersStarted {
			if d.queue != nil {
				close(d.queue)
			}
			normalDeliverQueue = d.deliverQueue
		}
		if d.priorityWorkersStarted {
			if d.priorityQueue != nil {
				close(d.priorityQueue)
			}
			priorityDeliverQueue = d.priorityDeliverQueue
		}
	}
	d.queueMu.Unlock()

	done := make(chan struct{})
	go func() {
		d.jobWG.Wait()
		d.workerWG.Wait()
		if normalDeliverQueue != nil {
			close(normalDeliverQueue)
		}
		if priorityDeliverQueue != nil {
			close(priorityDeliverQueue)
		}
		d.inFlightDeliverWG.Wait()
		d.deliverWG.Wait()
		close(done)
	}()

	timer := time.NewTimer(webPushShutdownTimeout)
	defer timer.Stop()
	select {
	case <-done:
		if d.cancel != nil {
			d.cancel()
		}
	case <-timer.C:
		if d.cancel != nil {
			d.cancel()
		}
		hardTimer := time.NewTimer(webPushShutdownHardTimeout)
		defer hardTimer.Stop()
		select {
		case <-done:
		case <-hardTimer.C:
			if d.log != nil {
				d.log.Warn("web push workers did not exit before shutdown deadline")
			}
		}
	}

	d.clientMu.RLock()
	client := d.client
	d.clientMu.RUnlock()
	if client != nil {
		client.CloseIdleConnections()
	}
}

func decodeBase64Flexible(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("empty encoded value")
	}
	for _, enc := range []*base64.Encoding{
		base64.RawURLEncoding,
		base64.URLEncoding,
		base64.RawStdEncoding,
		base64.StdEncoding,
	} {
		if b, err := enc.DecodeString(trimmed); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("invalid base64 encoding")
}

func parseVAPIDKeyPair(publicKeyB64, privateKeyB64, subject string) (*loadedVAPIDKeys, error) {
	pubRaw, err := decodeBase64Flexible(publicKeyB64)
	if err != nil {
		return nil, fmt.Errorf("invalid VAPID public key: %w", err)
	}
	if len(pubRaw) != 65 || pubRaw[0] != 0x04 {
		return nil, errors.New("invalid VAPID uncompressed P-256 public key")
	}
	if _, err := ecdh.P256().NewPublicKey(pubRaw); err != nil {
		return nil, fmt.Errorf("invalid VAPID P-256 point: %w", err)
	}

	privRaw, err := decodeBase64Flexible(privateKeyB64)
	if err != nil {
		return nil, fmt.Errorf("invalid VAPID private key: %w", err)
	}
	if len(privRaw) != 32 {
		return nil, errors.New("invalid VAPID P-256 private scalar length")
	}
	curve := elliptic.P256()
	dVal := new(big.Int).SetBytes(privRaw)
	if dVal.Sign() <= 0 || dVal.Cmp(curve.Params().N) >= 0 {
		return nil, errors.New("invalid VAPID P-256 scalar range")
	}
	xVal, yVal := curve.ScalarBaseMult(privRaw)
	derivedPub := make([]byte, 65)
	derivedPub[0] = 0x04
	xVal.FillBytes(derivedPub[1:33])
	yVal.FillBytes(derivedPub[33:65])
	if !bytes.Equal(derivedPub, pubRaw) {
		return nil, errors.New("VAPID public and private key mismatch")
	}

	cleanSub := strings.TrimSpace(subject)
	if cleanSub == "" {
		cleanSub = defaultVAPIDSubject
	}
	priv := &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{
			Curve: curve,
			X:     xVal,
			Y:     yVal,
		},
		D: dVal,
	}
	pubB64 := base64.RawURLEncoding.EncodeToString(pubRaw)
	pubJSON := make([]byte, 0, len(`{"public_key":""}`)+len(pubB64)+1)
	pubJSON = append(pubJSON, `{"public_key":"`...)
	pubJSON = append(pubJSON, pubB64...)
	pubJSON = append(pubJSON, "\"}\n"...)
	return &loadedVAPIDKeys{
		publicKeyB64:  pubB64,
		publicKeyJSON: pubJSON,
		publicRaw:     pubRaw,
		privateKey:    priv,
		subject:       cleanSub,
	}, nil
}

func (d *WebPushDispatcher) loadKeys(ctx context.Context) (*loadedVAPIDKeys, error) {
	if d == nil {
		return nil, errors.New("web push unavailable")
	}
	if cached := d.cachedKeys.Load(); cached != nil {
		return cached, nil
	}
	d.keyMu.Lock()
	defer d.keyMu.Unlock()
	if cached := d.cachedKeys.Load(); cached != nil {
		return cached, nil
	}

	subject := strings.TrimSpace(os.Getenv("VAPID_SUBJECT"))
	envPub := strings.TrimSpace(os.Getenv("VAPID_PUBLIC_KEY"))
	envPriv := strings.TrimSpace(os.Getenv("VAPID_PRIVATE_KEY"))
	if (envPub != "") != (envPriv != "") {
		if d.log != nil {
			d.log.Warn("incomplete VAPID environment configuration: both VAPID_PUBLIC_KEY and VAPID_PRIVATE_KEY must be set")
		}
		return nil, errors.New("both VAPID_PUBLIC_KEY and VAPID_PRIVATE_KEY must be set")
	}
	if envPub != "" && envPriv != "" {
		parsed, err := parseVAPIDKeyPair(envPub, envPriv, subject)
		if err != nil {
			return nil, err
		}
		d.cachedKeys.Store(parsed)
		return parsed, nil
	}
	if d.store == nil {
		return nil, errors.New("push store unavailable")
	}
	pair, err := d.store.GetOrCreateVAPIDKeys(ctx)
	if err != nil {
		return nil, err
	}
	parsed, err := parseVAPIDKeyPair(pair.PublicKey, pair.PrivateKey, subject)
	if err != nil {
		return nil, err
	}
	d.cachedKeys.Store(parsed)
	return parsed, nil
}

func isBlockedPushAddr(addr netip.Addr, allowLoopback bool) bool {
	unmapped := addr.Unmap().WithZone("")
	if !unmapped.IsValid() {
		return true
	}
	if allowLoopback && unmapped.IsLoopback() {
		return false
	}
	return !unmapped.IsGlobalUnicast() || unmapped.IsPrivate() || isBlockedWebhookAddr(unmapped)
}

func isValidWebPushDNSHost(lowerHost string) bool {
	if lowerHost == "" || len(lowerHost) > 253 || strings.HasPrefix(lowerHost, ".") || strings.HasSuffix(lowerHost, ".") || strings.Contains(lowerHost, "..") {
		return false
	}
	for i := 0; i < len(lowerHost); i++ {
		ch := lowerHost[i]
		isLetter := ch >= 'a' && ch <= 'z'
		isDigit := ch >= '0' && ch <= '9'
		if !isLetter && !isDigit && ch != '-' && ch != '.' {
			return false
		}
	}
	return true
}

func isAllowedWebPushHost(lowerHost string) bool {
	if !isValidWebPushDNSHost(lowerHost) {
		return false
	}
	if _, ok := defaultExactWebPushHosts[lowerHost]; ok {
		return true
	}
	for _, suffix := range defaultSuffixWebPushHosts {
		if len(lowerHost) > len(suffix) && strings.HasSuffix(lowerHost, suffix) {
			return true
		}
	}
	extraRaw := strings.TrimSpace(os.Getenv("WEBPUSH_ALLOWED_HOSTS"))
	if extraRaw == "" {
		return false
	}
	for _, entry := range strings.Split(extraRaw, ",") {
		candidate := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(entry)), ".")
		if candidate == "" {
			continue
		}
		if strings.HasPrefix(candidate, "*.") {
			base := candidate[2:]
			if !strings.Contains(base, ".") || !isValidWebPushDNSHost(base) {
				continue
			}
			suffix := "." + base
			if len(lowerHost) > len(suffix) && strings.HasSuffix(lowerHost, suffix) {
				return true
			}
			continue
		}
		if !isValidWebPushDNSHost(candidate) {
			continue
		}
		if lowerHost == candidate {
			return true
		}
	}
	return false
}

func canonicalPushHost(scheme string, parsed *url.URL) string {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(parsed.Hostname())), ".")
	if host == "" {
		return ""
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		host = addr.Unmap().WithZone("").String()
	}
	port := parsed.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		return net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

func validateAndParsePushEndpoint(raw string, allowLoopback bool) (*url.URL, string, error) {
	parsed, normalized, _, err := validateAndParsePushEndpointWithOrigin(raw, allowLoopback)
	return parsed, normalized, err
}

func validateAndParsePushEndpointWithOrigin(raw string, allowLoopback bool) (*url.URL, string, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > maxWebPushEndpointLen {
		return nil, "", "", errors.New("invalid push endpoint")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || !parsed.IsAbs() {
		return nil, "", "", errors.New("invalid push endpoint URL")
	}
	if parsed.User != nil || parsed.Fragment != "" {
		return nil, "", "", errors.New("invalid push endpoint credentials or fragment")
	}
	host := strings.TrimSpace(parsed.Hostname())
	if host == "" {
		return nil, "", "", errors.New("missing push endpoint host")
	}
	scheme := strings.ToLower(parsed.Scheme)
	ip, parseErr := netip.ParseAddr(host)
	isLoopbackIP := parseErr == nil && ip.Unmap().WithZone("").IsLoopback()
	lowerHost := strings.TrimSuffix(strings.ToLower(host), ".")
	isLoopbackName := lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".localhost")
	if allowLoopback && (isLoopbackIP || isLoopbackName) {
		if scheme != "http" && scheme != "https" {
			return nil, "", "", errors.New("unsupported push endpoint scheme")
		}
		parsed.Scheme = scheme
		parsed.Host = canonicalPushHost(scheme, parsed)
		return parsed, parsed.String(), scheme + "://" + parsed.Host, nil
	}
	if scheme != "https" {
		return nil, "", "", errors.New("push endpoint must use https")
	}
	port := parsed.Port()
	if port != "" && port != "443" {
		return nil, "", "", errors.New("push endpoint must use default https port")
	}
	if isLoopbackName || isBlockedWebhookHost(host) {
		return nil, "", "", errors.New("push endpoint host is not allowed")
	}
	if parseErr == nil {
		return nil, "", "", errors.New("push endpoint ip is not allowed")
	}
	if !isAllowedWebPushHost(lowerHost) {
		return nil, "", "", errors.New("push endpoint host is not allowed")
	}
	parsed.Scheme = scheme
	parsed.Host = lowerHost
	return parsed, parsed.String(), scheme + "://" + lowerHost, nil
}

func validatePushEndpoint(raw string, allowLoopback bool) (string, error) {
	_, normalized, err := validateAndParsePushEndpoint(raw, allowLoopback)
	return normalized, err
}

func pushEndpointOrigin(parsed *url.URL) (string, error) {
	if parsed == nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("invalid push endpoint")
	}
	scheme := strings.ToLower(parsed.Scheme)
	canonicalHost := canonicalPushHost(scheme, parsed)
	if canonicalHost == "" {
		return "", errors.New("invalid push endpoint")
	}
	return scheme + "://" + canonicalHost, nil
}

func signVAPIDAuthHeaderForOrigin(origin string, keys *loadedVAPIDKeys, now time.Time) (string, error) {
	if keys == nil || keys.privateKey == nil || origin == "" {
		return "", errors.New("invalid vapid signing inputs")
	}
	claims := struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}{
		Aud: origin,
		Exp: now.Add(12 * time.Hour).Unix(),
		Sub: keys.subject,
	}
	claimsBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := jwtHeaderES256B64 + "." + base64.RawURLEncoding.EncodeToString(claimsBytes)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, keys.privateKey, digest[:])
	if err != nil {
		return "", err
	}
	var sig [64]byte
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	jwt := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig[:])
	return "vapid t=" + jwt + ", k=" + keys.publicKeyB64, nil
}

func signVAPIDAuthHeader(endpoint string, keys *loadedVAPIDKeys, now time.Time) (string, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return "", errors.New("invalid push endpoint")
	}
	origin, err := pushEndpointOrigin(parsed)
	if err != nil {
		return "", err
	}
	return signVAPIDAuthHeaderForOrigin(origin, keys, now)
}

func (d *WebPushDispatcher) getVAPIDAuthHeader(origin string, keys *loadedVAPIDKeys, now time.Time) (string, error) {
	slice, err := d.getVAPIDAuthHeaderSlice(origin, keys, now)
	if err != nil || len(slice) == 0 {
		return "", err
	}
	return slice[0], nil
}

func (d *WebPushDispatcher) getVAPIDAuthHeaderSlice(origin string, keys *loadedVAPIDKeys, now time.Time) ([]string, error) {
	if d == nil || keys == nil {
		return nil, errors.New("vapid keys unavailable")
	}
	key := vapidTokenCacheKey{
		origin:       origin,
		publicKeyB64: keys.publicKeyB64,
		subject:      keys.subject,
	}
	d.vapidMu.RLock()
	if entry, ok := d.vapidCache[key]; ok && now.Before(entry.validUntil) {
		d.vapidMu.RUnlock()
		return entry.headerSlice, nil
	}
	d.vapidMu.RUnlock()

	header, err := signVAPIDAuthHeaderForOrigin(origin, keys, now)
	if err != nil {
		return nil, err
	}
	headerSlice := []string{header}[:1:1]

	d.vapidMu.Lock()
	if d.vapidCache == nil {
		d.vapidCache = make(map[vapidTokenCacheKey]cachedVAPIDToken)
	} else if entry, ok := d.vapidCache[key]; ok && now.Before(entry.validUntil) {
		d.vapidMu.Unlock()
		return entry.headerSlice, nil
	}
	if len(d.vapidCache) >= maxVAPIDTokenCacheEntries {
		for k, v := range d.vapidCache {
			if !now.Before(v.validUntil) {
				delete(d.vapidCache, k)
			}
		}
		if len(d.vapidCache) >= maxVAPIDTokenCacheEntries {
			clear(d.vapidCache)
		}
	}
	d.vapidCache[key] = cachedVAPIDToken{
		header:      header,
		headerSlice: headerSlice,
		validUntil:  now.Add(vapidTokenCacheTTL),
	}
	d.vapidMu.Unlock()
	return headerSlice, nil
}

func decodeBase64Stack(dst []byte, raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("empty encoded value")
	}
	var srcBuf [128]byte
	if len(trimmed) <= len(srcBuf) && base64.RawURLEncoding.DecodedLen(len(trimmed)) <= len(dst) {
		nSrc := copy(srcBuf[:], trimmed)
		if n, err := base64.RawURLEncoding.Decode(dst, srcBuf[:nSrc]); err == nil {
			return dst[:n], nil
		}
	}
	return decodeBase64Flexible(trimmed)
}

func encryptWebPushPayload(p256dhB64, authB64 string, plaintext []byte) ([]byte, error) {
	if len(plaintext) > maxWebPushPlaintextBytes {
		return nil, errors.New("push payload exceeds size limit")
	}
	var uaPubStack [65]byte
	uaPubRaw, err := decodeBase64Stack(uaPubStack[:], p256dhB64)
	if err != nil || len(uaPubRaw) != 65 || uaPubRaw[0] != 0x04 {
		return nil, errors.New("invalid subscription p256dh key")
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaPubRaw)
	if err != nil {
		return nil, errors.New("invalid subscription public key")
	}
	var authStack [64]byte
	authSecret, err := decodeBase64Stack(authStack[:], authB64)
	if err != nil || len(authSecret) < 16 || len(authSecret) > 64 {
		return nil, errors.New("invalid subscription auth secret")
	}

	asPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	asPubRaw := asPriv.PublicKey().Bytes()
	sharedSecret, err := asPriv.ECDH(uaPub)
	if err != nil {
		return nil, err
	}

	var keyInfoBuf [146]byte
	keyInfo := keyInfoBuf[:0]
	keyInfo = append(keyInfo, webPushAuthInfoPrefix...)
	keyInfo = append(keyInfo, uaPubRaw...)
	keyInfo = append(keyInfo, asPubRaw...)

	ikm, err := hkdf.Key(sha256.New, sharedSecret, authSecret, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}

	var salt [16]byte
	if _, err := io.ReadFull(rand.Reader, salt[:]); err != nil {
		return nil, err
	}

	prk, err := hkdf.Extract(sha256.New, ikm, salt[:])
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, webPushCEKInfoStr, 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, webPushNonceInfoStr, 12)
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	headerLen := 16 + 4 + 1 + len(asPubRaw)
	plainLen := len(plaintext) + 1
	out := make([]byte, headerLen+plainLen, headerLen+plainLen+gcm.Overhead())
	copy(out[:16], salt[:])
	binary.BigEndian.PutUint32(out[16:20], webPushRecordSize)
	out[20] = byte(len(asPubRaw))
	copy(out[21:headerLen], asPubRaw)
	copy(out[headerLen:headerLen+len(plaintext)], plaintext)
	out[headerLen+len(plaintext)] = 0x02
	sealed := gcm.Seal(out[headerLen:headerLen], nonce, out[headerLen:headerLen+plainLen], nil)
	return out[:headerLen+len(sealed)], nil
}

func (d *WebPushDispatcher) enqueue(job webPushJob) {
	if d == nil || (len(job.userIDs) == 0 && job.staffLookup == nil) {
		return
	}
	d.queueMu.Lock()
	if d.closed {
		d.queueMu.Unlock()
		return
	}
	var targetQueue chan webPushJob
	if job.priorityLane {
		if !d.priorityWorkersStarted {
			d.priorityWorkersStarted = true
			if d.priorityQueue == nil {
				d.priorityQueue = make(chan webPushJob, maxWebPushPriorityQueueSize)
			}
			if d.priorityDeliverQueue == nil {
				d.priorityDeliverQueue = make(chan webPushDeliveryTask, maxWebPushPriorityConcurrency*4)
			}
			for range maxWebPushPriorityConcurrency {
				d.deliverWG.Add(1)
				go d.runDeliverWorker(d.priorityDeliverQueue)
			}
			for range webPushPriorityWorkerCount {
				d.workerWG.Add(1)
				go d.runWorker(d.priorityQueue)
			}
		}
		targetQueue = d.priorityQueue
	} else {
		if !d.normalWorkersStarted {
			d.normalWorkersStarted = true
			if d.queue == nil {
				d.queue = make(chan webPushJob, maxWebPushQueueSize)
			}
			if d.deliverQueue == nil {
				d.deliverQueue = make(chan webPushDeliveryTask, maxWebPushJobConcurrency*4)
			}
			for range maxWebPushJobConcurrency {
				d.deliverWG.Add(1)
				go d.runDeliverWorker(d.deliverQueue)
			}
			for range webPushWorkerCount {
				d.workerWG.Add(1)
				go d.runWorker(d.queue)
			}
		}
		targetQueue = d.queue
	}
	d.jobWG.Add(1)
	select {
	case targetQueue <- job:
	default:
		d.jobWG.Done()
		if d.log != nil {
			d.log.Warn("web push queue full, dropping notification", "type", job.payload.Type, "priority", job.priorityLane)
		}
	}
	d.queueMu.Unlock()
}

func (d *WebPushDispatcher) runWorker(jobQueue <-chan webPushJob) {
	defer d.workerWG.Done()
	ctx := d.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	for job := range jobQueue {
		func() {
			defer d.jobWG.Done()
			defer func() {
				if rec := recover(); rec != nil && d.log != nil {
					d.log.Error(
						"web push worker panic recovered",
						"type", job.payload.Type,
						"panic", rec,
						"stack", string(debug.Stack()),
					)
				}
			}()
			if ctx.Err() != nil {
				return
			}
			d.processJob(ctx, job)
		}()
	}
}

func (d *WebPushDispatcher) runDeliverWorker(deliverQueue <-chan webPushDeliveryTask) {
	defer d.deliverWG.Done()
	for task := range deliverQueue {
		func() {
			defer d.inFlightDeliverWG.Done()
			defer func() {
				if rec := recover(); rec != nil && d.log != nil {
					d.log.Error(
						"web push delivery worker panic recovered",
						"panic", rec,
						"stack", string(debug.Stack()),
					)
				}
			}()
			if task.ctx.Err() != nil {
				return
			}
			d.deliverToSubscriptionPrepared(
				task.ctx,
				task.client,
				task.allowLoopback,
				task.keys,
				task.payloadBytes,
				task.ttlHeader,
				task.urgency,
				task.topic,
				task.subscription,
			)
		}()
	}
}

func parseWebPushRetryAfter(raw string, maxDelay time.Duration) time.Duration {
	return parseWebPushRetryAfterAt(raw, time.Now().UTC(), maxDelay)
}

func parseWebPushRetryAfterAt(raw string, now time.Time, maxDelay time.Duration) time.Duration {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(trimmed); err == nil {
		if seconds <= 0 {
			return 0
		}
		delay := time.Duration(seconds) * time.Second
		if delay > maxDelay {
			return maxDelay
		}
		return delay
	}
	if retryAt, err := http.ParseTime(trimmed); err == nil {
		delay := retryAt.Sub(now)
		if delay <= 0 {
			return 0
		}
		if delay > maxDelay {
			return maxDelay
		}
		return delay
	}
	return 0
}

func (d *WebPushDispatcher) effectiveBackoffBase() time.Duration {
	if d != nil && d.backoffBase > 0 {
		return d.backoffBase
	}
	return webPushBackoffBase
}

func (d *WebPushDispatcher) isEndpointBackedOff(endpoint string, now time.Time) bool {
	if d == nil || endpoint == "" {
		return false
	}
	d.backoffMu.Lock()
	state, ok := d.endpointBackoff[endpoint]
	if ok && !now.Before(state.nextTryAt) {
		ok = false
	}
	d.backoffMu.Unlock()
	return ok
}

func nextWebPushBackoffDelay(base time.Duration, failures int, retryAfter time.Duration) time.Duration {
	shift := min(failures-1, 8)
	delay := base << shift
	if delay > webPushBackoffMax || delay <= 0 {
		delay = webPushBackoffMax
	}
	if retryAfter > delay {
		delay = min(retryAfter, webPushBackoffMax)
	}
	return delay
}

func (d *WebPushDispatcher) recordEndpointFailure(endpoint string, now time.Time, retryAfter time.Duration) {
	if d == nil || endpoint == "" {
		return
	}
	base := d.effectiveBackoffBase()
	d.backoffMu.Lock()
	if d.endpointBackoff == nil {
		d.endpointBackoff = make(map[string]*endpointBackoffState)
	}
	if state, exists := d.endpointBackoff[endpoint]; exists {
		if now.Sub(state.nextTryAt) >= webPushBackoffMax {
			state.failures = 0
		}
		state.failures++
		delay := nextWebPushBackoffDelay(base, state.failures, retryAfter)
		state.nextTryAt = now.Add(delay)
		d.endpointBackoffHeap.fix(state.heapIndex)
		d.backoffMu.Unlock()
		return
	}
	for len(d.endpointBackoffHeap) > 0 && now.Sub(d.endpointBackoffHeap[0].nextTryAt) >= webPushBackoffMax {
		stale := d.endpointBackoffHeap.pop()
		delete(d.endpointBackoff, stale.endpoint)
	}
	if len(d.endpointBackoff) >= maxWebPushBackoffEntries {
		for len(d.endpointBackoffHeap) > 0 && !now.Before(d.endpointBackoffHeap[0].nextTryAt) {
			expired := d.endpointBackoffHeap.pop()
			delete(d.endpointBackoff, expired.endpoint)
		}
	}
	delay := nextWebPushBackoffDelay(base, 1, retryAfter)
	nextTryAt := now.Add(delay)
	if len(d.endpointBackoff) >= maxWebPushBackoffEntries && len(d.endpointBackoffHeap) > 0 {
		victim := d.endpointBackoffHeap[0]
		delete(d.endpointBackoff, victim.endpoint)
		victim.endpoint = endpoint
		victim.failures = 1
		victim.nextTryAt = nextTryAt
		d.endpointBackoff[endpoint] = victim
		d.endpointBackoffHeap.fix(0)
		d.backoffMu.Unlock()
		return
	}
	state := &endpointBackoffState{
		endpoint:  endpoint,
		failures:  1,
		nextTryAt: nextTryAt,
	}
	d.endpointBackoff[endpoint] = state
	d.endpointBackoffHeap.push(state)
	d.backoffMu.Unlock()
}

func (d *WebPushDispatcher) clearEndpointBackoff(endpoint string) {
	if d == nil || endpoint == "" {
		return
	}
	d.backoffMu.Lock()
	if state, ok := d.endpointBackoff[endpoint]; ok {
		delete(d.endpointBackoff, endpoint)
		if state.heapIndex >= 0 && state.heapIndex < len(d.endpointBackoffHeap) {
			d.endpointBackoffHeap.removeAt(state.heapIndex)
		}
	}
	d.backoffMu.Unlock()
}

func (d *WebPushDispatcher) deleteExpiredEndpoint(ctx context.Context, endpoint string) {
	if d == nil || d.store == nil || strings.TrimSpace(endpoint) == "" {
		return
	}
	if ctx == nil {
		ctx = d.ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	deleteCtx, cancel := context.WithTimeout(ctx, webPushDeleteEndpointTimeout)
	defer cancel()
	_ = d.store.DeleteWebPushEndpoint(deleteCtx, endpoint)
}

func (d *WebPushDispatcher) deliverToSubscription(
	ctx context.Context,
	client *http.Client,
	allowLoopback bool,
	keys *loadedVAPIDKeys,
	payloadBytes []byte,
	ttlHeader, urgency, topic string,
	subscription store.WebPushSubscription,
) {
	ttlSlice := headerPushTTLDefault
	if ttlHeader != "86400" {
		ttlSlice = []string{ttlHeader}[:1:1]
	}
	urgencySlice := headerPushUrgencyNormal
	if urgency == "high" {
		urgencySlice = headerPushUrgencyHigh
	} else if urgency != "normal" {
		urgencySlice = []string{urgency}[:1:1]
	}
	d.deliverToSubscriptionPrepared(ctx, client, allowLoopback, keys, payloadBytes, ttlSlice, urgencySlice, topic, subscription)
}

func (d *WebPushDispatcher) deliverToSubscriptionPrepared(
	ctx context.Context,
	client *http.Client,
	allowLoopback bool,
	keys *loadedVAPIDKeys,
	payloadBytes []byte,
	ttlHeaderSlice, urgencyHeaderSlice []string,
	topic string,
	subscription store.WebPushSubscription,
) {
	if ctx != nil && ctx.Err() != nil {
		return
	}
	parsedEndpoint, cleanEndpoint, origin, endpointErr := validateAndParsePushEndpointWithOrigin(subscription.Endpoint, allowLoopback)
	if endpointErr != nil {
		d.clearEndpointBackoff(subscription.Endpoint)
		d.deleteExpiredEndpoint(ctx, subscription.Endpoint)
		return
	}
	now := time.Now().UTC()
	if d.isEndpointBackedOff(cleanEndpoint, now) {
		return
	}
	body, encErr := encryptWebPushPayload(subscription.P256DH, subscription.Auth, payloadBytes)
	if encErr != nil {
		d.clearEndpointBackoff(cleanEndpoint)
		d.deleteExpiredEndpoint(ctx, subscription.Endpoint)
		return
	}
	authHeaderSlice, signErr := d.getVAPIDAuthHeaderSlice(origin, keys, now)
	if signErr != nil {
		return
	}

	reqCtx, cancel := context.WithTimeout(ctx, webPushRequestTimeout)
	defer cancel()
	headers := make(http.Header, 6)
	headers["Authorization"] = authHeaderSlice
	headers["Content-Encoding"] = headerPushContentEncoding
	headers["Content-Type"] = headerPushContentType
	headers["Ttl"] = ttlHeaderSlice
	headers["Urgency"] = urgencyHeaderSlice
	if topic != "" {
		headers["Topic"] = []string{topic}[:1:1]
	}
	httpReq := (&http.Request{
		Method:        http.MethodPost,
		URL:           parsedEndpoint,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        headers,
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Host:          parsedEndpoint.Host,
		GetBody: func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(body)), nil
		},
	}).WithContext(reqCtx)

	resp, doErr := client.Do(httpReq)
	if doErr != nil {
		if ctx.Err() == nil {
			d.recordEndpointFailure(cleanEndpoint, time.Now().UTC(), 0)
		}
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		d.clearEndpointBackoff(cleanEndpoint)
		d.deleteExpiredEndpoint(ctx, subscription.Endpoint)
		return
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		d.clearEndpointBackoff(cleanEndpoint)
		return
	}
	finishedAt := time.Now().UTC()
	retryAfter := parseWebPushRetryAfterAt(firstHeaderValue(resp.Header, "Retry-After"), finishedAt, webPushBackoffMax)
	d.recordEndpointFailure(cleanEndpoint, finishedAt, retryAfter)
	if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < http.StatusInternalServerError && d.log != nil {
		d.log.Warn("web push endpoint rejected delivery", "host", parsedEndpoint.Host, "status", resp.StatusCode)
	}
}

func (d *WebPushDispatcher) processJob(ctx context.Context, job webPushJob) {
	if d == nil || d.store == nil || (ctx != nil && ctx.Err() != nil) {
		return
	}
	var subs []store.WebPushSubscription
	var err error
	if len(job.userIDs) == 0 && job.staffLookup != nil {
		subs, err = d.store.ListCaseStaffWebPushSubscriptions(
			ctx,
			job.staffLookup.schoolID,
			job.staffLookup.assignedTo,
			job.staffLookup.escalatedToSchool,
		)
	} else {
		subs, err = d.store.ListWebPushSubscriptionsForUserIDs(ctx, job.userIDs)
	}
	if err != nil || len(subs) == 0 {
		return
	}
	payload := job.payload
	if job.friendDiscreetUserID != "" && subs[0].Prefs.DiscreetNotifications {
		payload.Title = job.friendFallbackTitle
		payload.Body = job.friendFallbackBody
	}
	keys, err := d.loadKeys(ctx)
	if err != nil {
		return
	}
	bp := borrowJSONByteSlice()
	*bp = appendWebPushPayloadJSON(*bp, &payload)
	if len(*bp) > maxWebPushPlaintextBytes {
		releaseJSONByteSlice(bp)
		return
	}
	payloadBytes := make([]byte, len(*bp))
	copy(payloadBytes, *bp)
	releaseJSONByteSlice(bp)

	d.clientMu.RLock()
	client := d.client
	allowLoopback := d.allowLoopbackTest
	d.clientMu.RUnlock()
	if client == nil {
		return
	}

	ttl := job.ttlSeconds
	if ttl <= 0 {
		ttl = 86400
	}
	ttlHeaderSlice := headerPushTTLDefault
	if ttl != 86400 {
		ttlHeaderSlice = contentLengthHeader(ttl)
	}
	urgencyHeaderSlice := headerPushUrgencyNormal
	if job.highPriority {
		urgencyHeaderSlice = headerPushUrgencyHigh
	}
	topic := ""
	if payload.Tag != "" {
		topic = sanitizePushTopic(payload.Tag)
	}

	deliverQueue := d.deliverQueue
	if job.priorityLane {
		deliverQueue = d.priorityDeliverQueue
	}
	if deliverQueue == nil {
		for i := range subs {
			if ctx.Err() != nil {
				break
			}
			d.deliverToSubscriptionPrepared(ctx, client, allowLoopback, keys, payloadBytes, ttlHeaderSlice, urgencyHeaderSlice, topic, subs[i])
		}
		return
	}
	for i := range subs {
		if ctx.Err() != nil {
			break
		}
		d.inFlightDeliverWG.Add(1)
		task := webPushDeliveryTask{
			ctx:           ctx,
			client:        client,
			allowLoopback: allowLoopback,
			keys:          keys,
			payloadBytes:  payloadBytes,
			ttlHeader:     ttlHeaderSlice,
			urgency:       urgencyHeaderSlice,
			topic:         topic,
			subscription:  subs[i],
		}
		select {
		case deliverQueue <- task:
		case <-ctx.Done():
			d.inFlightDeliverWG.Done()
			return
		}
	}
}

func sanitizePushTopic(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw) && b.Len() < 32; i++ {
		ch := raw[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' {
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func truncatePushPreview(raw string, maxRunes int) string {
	trimmed := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "\r", " "), "\n", " "))
	if trimmed == "" {
		return "Đã gửi một tin nhắn mới."
	}
	if utf8.RuneCountInString(trimmed) <= maxRunes {
		return trimmed
	}
	runes := []rune(trimmed)
	return string(runes[:maxRunes]) + "..."
}

func (h *Handler) registerPushRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/push/vapid-public-key", h.requireAuth()(h.getVAPIDPublicKey))
	mux.HandleFunc("POST /api/push/subscriptions", h.requireAuth()(h.upsertPushSubscription))
	mux.HandleFunc("DELETE /api/push/subscriptions", h.requireAuth()(h.deletePushSubscription))
}

func (h *Handler) getVAPIDPublicKey(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopePushUser, key: user.ID}, pushUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}
	if h.webPush == nil {
		writeError(w, http.StatusServiceUnavailable, "push unavailable")
		return
	}
	keys, err := h.webPush.loadKeys(req.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "push key unavailable")
		return
	}
	writeJSONBytes(w, http.StatusOK, keys.publicKeyJSON)
}

func (h *Handler) upsertPushSubscription(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopePushUser, key: user.ID}, pushUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}
	if h.webPush == nil {
		writeError(w, http.StatusServiceUnavailable, "push unavailable")
		return
	}

	var in struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256DH string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if !decodeJSON(w, req, &in, 8192) {
		return
	}

	h.webPush.clientMu.RLock()
	allowLoopback := h.webPush.allowLoopbackTest
	h.webPush.clientMu.RUnlock()

	cleanEndpoint, err := validatePushEndpoint(in.Endpoint, allowLoopback)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	p256Raw, err := decodeBase64Flexible(in.Keys.P256DH)
	if err != nil || len(p256Raw) != 65 || p256Raw[0] != 0x04 {
		writeError(w, http.StatusBadRequest, "invalid subscription p256dh key")
		return
	}
	if _, err := ecdh.P256().NewPublicKey(p256Raw); err != nil {
		writeError(w, http.StatusBadRequest, "invalid subscription p256dh point")
		return
	}
	authRaw, err := decodeBase64Flexible(in.Keys.Auth)
	if err != nil || len(authRaw) < 16 || len(authRaw) > 64 {
		writeError(w, http.StatusBadRequest, "invalid subscription auth secret")
		return
	}

	normalizedP256 := base64.RawURLEncoding.EncodeToString(p256Raw)
	normalizedAuth := base64.RawURLEncoding.EncodeToString(authRaw)
	_, tokenHash, _ := tokenDigestAndHashFromRequest(w, req)
	saved, saveErr := h.store.UpsertWebPushSubscriptionWithSession(
		req.Context(),
		user.ID,
		cleanEndpoint,
		normalizedP256,
		normalizedAuth,
		req.UserAgent(),
		tokenHash,
	)
	if saveErr != nil {
		h.writeStoreError(w, saveErr)
		return
	}
	writeJSON(w, http.StatusOK, &pushSubscriptionResponse{
		Status:   "subscribed",
		ID:       saved.ID,
		Endpoint: saved.Endpoint,
	})
}

func (h *Handler) deletePushSubscription(w http.ResponseWriter, req *http.Request) {
	user, ok := userRefFromRequest(w, req)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if allowed, retryAfter := h.allowAttempt(rateKey{scope: rateScopePushUser, key: user.ID}, pushUserAttemptsPerMinute); !allowed {
		writeRateLimited(w, retryAfter)
		return
	}

	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if req.Body != nil && req.ContentLength != 0 {
		if !decodeOptionalJSON(w, req, &in, 8192) {
			return
		}
	}
	endpoint := strings.TrimSpace(in.Endpoint)
	if endpoint == "" {
		endpoint = strings.TrimSpace(queryParam(req.URL.RawQuery, "endpoint"))
	}
	if endpoint == "" || len(endpoint) > maxWebPushEndpointLen {
		writeError(w, http.StatusBadRequest, "endpoint is required")
		return
	}
	if err := h.store.DeleteWebPushSubscription(req.Context(), user.ID, endpoint); err != nil {
		h.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, statusResponse{Status: "deleted"})
}

func (h *Handler) dispatchFriendMessagePush(ctx context.Context, mutation store.FriendMessageMutation) {
	if h == nil || h.webPush == nil || h.store == nil || mutation.PeerUserID == "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !h.store.HasWebPushSubscriptionForUser(ctx, mutation.PeerUserID) {
		return
	}

	title := strings.TrimSpace(mutation.PeerMessage.SenderName)
	if title == "" {
		title = "Bạn bè"
	}
	body := truncatePushPreview(mutation.PeerMessage.Body, maxFriendPushPreviewRunes)

	h.webPush.enqueue(webPushJob{
		userIDs:              []string{mutation.PeerUserID},
		friendDiscreetUserID: mutation.PeerUserID,
		friendFallbackTitle:  "Kề Bên",
		friendFallbackBody:   "Bạn có tin nhắn mới.",
		ttlSeconds:           86400,
		payload: WebPushPayload{
			Type:      "friend_message",
			Title:     title,
			Body:      body,
			Tag:       "keben-friend-" + mutation.Message.FriendshipID,
			URL:       "/?tab=friends&thread=" + url.QueryEscape(mutation.Message.FriendshipID),
			ThreadID:  mutation.Message.FriendshipID,
			CreatedAt: mutation.Message.CreatedAt,
		},
	})
}

func (ch *CaseHandler) dispatchCaseMessagePush(ctx context.Context, h *Handler, c store.Case, msg store.CaseMessage) {
	if ch == nil || h == nil || h.webPush == nil || ch.store == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if msg.SenderRole == store.RoleCounselor || msg.SenderRole == store.RoleSchoolStaff {
		if c.ReporterID == "" {
			return
		}
		if !ch.store.HasWebPushSubscriptionForUser(ctx, c.ReporterID) {
			return
		}
		h.webPush.enqueue(webPushJob{
			userIDs:      []string{c.ReporterID},
			priorityLane: true,
			ttlSeconds:   86400,
			payload: WebPushPayload{
				Type:      "case_message",
				Title:     "Kề Bên",
				Body:      "Bạn có phản hồi mới.",
				Tag:       "keben-case-" + c.ID,
				URL:       "/?case=" + url.QueryEscape(c.ID),
				CaseID:    c.ID,
				CreatedAt: msg.CreatedAt,
			},
		})
		return
	}

	if strings.TrimSpace(c.SchoolID) == "" {
		return
	}
	if !ch.store.HasAnyWebPushSubscriptions(ctx) {
		return
	}
	h.webPush.enqueue(webPushJob{
		staffLookup: &webPushStaffLookup{
			schoolID:          c.SchoolID,
			assignedTo:        c.AssignedTo,
			escalatedToSchool: c.EscalatedToSchool,
		},
		highPriority: c.Lane == store.LaneRed,
		priorityLane: true,
		ttlSeconds:   86400,
		payload: WebPushPayload{
			Type:      "case_message",
			Title:     "Hồ sơ " + c.CaseCode,
			Body:      "Học sinh vừa gửi tin nhắn mới.",
			Tag:       "keben-case-" + c.ID,
			URL:       "/?case=" + url.QueryEscape(c.ID),
			CaseID:    c.ID,
			Urgent:    c.Lane == store.LaneRed,
			CreatedAt: msg.CreatedAt,
		},
	})
}

func (ch *CaseHandler) dispatchRedCasePush(ctx context.Context, h *Handler, c store.Case, escalated bool) {
	if ch == nil || h == nil || h.webPush == nil || ch.store == nil || strings.TrimSpace(c.SchoolID) == "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !ch.store.HasAnyWebPushSubscriptions(ctx) {
		return
	}
	evType := "red_case_created"
	if escalated {
		evType = "red_case_escalated"
	}
	h.webPush.enqueue(webPushJob{
		staffLookup: &webPushStaffLookup{
			schoolID:          c.SchoolID,
			assignedTo:        c.AssignedTo,
			escalatedToSchool: c.EscalatedToSchool,
		},
		highPriority: true,
		priorityLane: true,
		ttlSeconds:   86400,
		payload: WebPushPayload{
			Type:      evType,
			Title:     "Vụ việc khẩn " + c.CaseCode,
			Body:      "Cần tiếp nhận và xử lý ngay.",
			Tag:       "keben-red-" + c.ID,
			URL:       "/?case=" + url.QueryEscape(c.ID),
			CaseID:    c.ID,
			Urgent:    true,
			CreatedAt: c.UpdatedAt,
		},
	})
}
