package api

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"math/bits"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

const (
	respCacheShardCount         = 16
	respCacheBucketsPerShard    = 64
	respCacheMaxTotalBytes      = 16 << 20
	respCacheMaxBytesPerShard   = respCacheMaxTotalBytes / respCacheShardCount
	respCacheMaxEntryBytes      = 256 << 10
	respCacheMaxEntriesPerShard = 1024
	respCacheEntryOverhead      = 256
	analyticsCacheTTL           = 30 * time.Second
	singleflightTimeout         = 10 * time.Second
)

type respRoute uint8

const (
	respRouteCounselorCases respRoute = iota
	respRouteCounselorSchoolCases
	respRouteCounselorCaseDetail
	respRouteStudentCases
	respRouteStudentCaseDetail
	respRouteSchoolCases
	respRouteSchoolScopedCases
	respRouteSchoolCaseDetail
	respRouteSchoolHeatmap
	respRouteSchoolMoodSummary
	respRouteFriendsList
	respRouteFriendMessages
	respRouteCounselorSchools
	respRouteAdminSchools
	respRouteAdminInvites
	respRouteAdminUsers
	respRouteUserCheckins
	respRouteUserWHO5
	respRouteMe
	respRouteCount
)

type respCacheKey struct {
	route   respRoute
	role    string
	actorID string
	scopeID string
	filter1 string
	filter2 string
	afterID string
	limit   int
	offset  int
}

type respCacheVersion struct {
	v0 uint64
	v1 uint64
	v2 uint64
	v3 uint64
}

type cachedGzipPayload struct {
	data      []byte
	lenHeader []string
}

type respCacheBucketSnap struct {
	count uint16
	head  [4]*cachedHTTPResponse
	tail  []*cachedHTTPResponse
}

type cachedHTTPResponse struct {
	keyHash       uint64
	key           respCacheKey
	version       respCacheVersion
	expiresAtNano int64
	rawJSON       []byte
	rawLenHeader  []string
	etag          string
	etagHeader    []string
	gzipMu        sync.Mutex
	gzipped       atomic.Pointer[cachedGzipPayload]
	totalBytes    int64
	accessed      atomic.Bool
	inRing        bool
	ringPrev      *cachedHTTPResponse
	ringNext      *cachedHTTPResponse
}

type respCacheShard struct {
	mu          sync.RWMutex
	entries     map[respCacheKey]*cachedHTTPResponse
	buckets     [respCacheBucketsPerShard]atomic.Pointer[respCacheBucketSnap]
	totalBytes  int64
	maxExtGen   uint64
	maxRouteGen [respRouteCount]respCacheVersion
	clockHead   *cachedHTTPResponse
	clockHand   *cachedHTTPResponse
	_           [40]byte
}

type respFlightKey struct {
	key respCacheKey
	ver respCacheVersion
}

type respFlightResult struct {
	entry   *cachedHTTPResponse
	rawBody []byte
	etag    string
	err     error
}

type respFlightCall struct {
	done   chan struct{}
	result respFlightResult
}

type respFlightShard struct {
	mu    sync.Mutex
	calls map[respFlightKey]*respFlightCall
	_     [40]byte
}

type httpResponseCache struct {
	shards  [respCacheShardCount]respCacheShard
	flights [respCacheShardCount]respFlightShard
	now     func() time.Time
}

func newHTTPResponseCache() *httpResponseCache {
	cache := &httpResponseCache{
		now: time.Now,
	}
	for i := range cache.shards {
		cache.shards[i].entries = make(map[respCacheKey]*cachedHTTPResponse, 16)
		cache.flights[i].calls = make(map[respFlightKey]*respFlightCall, 8)
	}
	return cache
}

func (c *httpResponseCache) currentTimeNano() int64 {
	if c != nil && c.now != nil {
		return c.now().UnixNano()
	}
	return time.Now().UnixNano()
}

func respCacheKeyHash(key respCacheKey) uint64 {
	var h uint64 = 14695981039346656037
	h ^= uint64(key.route)
	h *= 1099511628211
	for i := 0; i < len(key.role); i++ {
		h ^= uint64(key.role[i])
		h *= 1099511628211
	}
	h ^= 0xff
	h *= 1099511628211
	for i := 0; i < len(key.actorID); i++ {
		h ^= uint64(key.actorID[i])
		h *= 1099511628211
	}
	h ^= 0xff
	h *= 1099511628211
	for i := 0; i < len(key.scopeID); i++ {
		h ^= uint64(key.scopeID[i])
		h *= 1099511628211
	}
	h ^= 0xff
	h *= 1099511628211
	for i := 0; i < len(key.filter1); i++ {
		h ^= uint64(key.filter1[i])
		h *= 1099511628211
	}
	h ^= 0xff
	h *= 1099511628211
	for i := 0; i < len(key.filter2); i++ {
		h ^= uint64(key.filter2[i])
		h *= 1099511628211
	}
	h ^= 0xff
	h *= 1099511628211
	for i := 0; i < len(key.afterID); i++ {
		h ^= uint64(key.afterID[i])
		h *= 1099511628211
	}
	h ^= uint64(key.limit)
	h *= 1099511628211
	h ^= uint64(key.offset)
	h *= 1099511628211
	return h
}

func respCacheBucketIndex(hash uint64) uint {
	return uint((hash >> 4) & (respCacheBucketsPerShard - 1))
}

func respCacheLocate(key respCacheKey) (uint32, uint, uint64) {
	hash := respCacheKeyHash(key)
	return uint32(hash) & (respCacheShardCount - 1), respCacheBucketIndex(hash), hash
}

func respCacheShardIndex(key respCacheKey) uint32 {
	return uint32(respCacheKeyHash(key)) & (respCacheShardCount - 1)
}

const (
	respGlobalSlotV0 uint8 = 1 << iota
	respGlobalSlotV1
	respGlobalSlotV2
	respGlobalSlotV3
)

var respRouteGlobalMasks = [respRouteCount]uint8{
	respRouteCounselorCases:       respGlobalSlotV0 | respGlobalSlotV1 | respGlobalSlotV3,
	respRouteCounselorSchoolCases: respGlobalSlotV0 | respGlobalSlotV1,
	respRouteCounselorCaseDetail:  respGlobalSlotV0 | respGlobalSlotV2,
	respRouteStudentCases:         respGlobalSlotV0,
	respRouteStudentCaseDetail:    respGlobalSlotV0,
	respRouteSchoolCases:          respGlobalSlotV0 | respGlobalSlotV1,
	respRouteSchoolScopedCases:    respGlobalSlotV0,
	respRouteSchoolCaseDetail:     respGlobalSlotV0,
	respRouteSchoolHeatmap:        respGlobalSlotV0 | respGlobalSlotV2,
	respRouteSchoolMoodSummary:    respGlobalSlotV0 | respGlobalSlotV2,
	respRouteFriendsList:          respGlobalSlotV0 | respGlobalSlotV1 | respGlobalSlotV2,
	respRouteFriendMessages:       respGlobalSlotV0 | respGlobalSlotV1 | respGlobalSlotV2,
	respRouteCounselorSchools:     respGlobalSlotV0 | respGlobalSlotV1,
	respRouteAdminSchools:         respGlobalSlotV0 | respGlobalSlotV1,
	respRouteAdminInvites:         respGlobalSlotV0 | respGlobalSlotV1 | respGlobalSlotV2,
	respRouteAdminUsers:           respGlobalSlotV0 | respGlobalSlotV1 | respGlobalSlotV2 | respGlobalSlotV3,
	respRouteUserCheckins:         respGlobalSlotV0,
	respRouteUserWHO5:             respGlobalSlotV0,
	respRouteMe:                   respGlobalSlotV0 | respGlobalSlotV1,
}

func respRouteGlobalMask(route respRoute) uint8 {
	if int(route) >= len(respRouteGlobalMasks) {
		return respGlobalSlotV0
	}
	return respRouteGlobalMasks[route] | respGlobalSlotV0
}

func respVersionPrecedes(cand, prev respCacheVersion) bool {
	return cand.v0 < prev.v0 || cand.v1 < prev.v1 || cand.v2 < prev.v2 || cand.v3 < prev.v3
}

func (s *respCacheShard) recordVersionLocked(route respRoute, ver respCacheVersion) {
	if ver.v0 > s.maxExtGen {
		s.maxExtGen = ver.v0
	}
	mask := respRouteGlobalMask(route)
	cur := s.maxRouteGen[route]
	if ver.v0 > cur.v0 {
		cur.v0 = ver.v0
	}
	if mask&respGlobalSlotV1 != 0 && ver.v1 > cur.v1 {
		cur.v1 = ver.v1
	}
	if mask&respGlobalSlotV2 != 0 && ver.v2 > cur.v2 {
		cur.v2 = ver.v2
	}
	if mask&respGlobalSlotV3 != 0 && ver.v3 > cur.v3 {
		cur.v3 = ver.v3
	}
	s.maxRouteGen[route] = cur
}

func (s *respCacheShard) isStaleLocked(route respRoute, ver respCacheVersion) bool {
	if ver.v0 < s.maxExtGen {
		return true
	}
	mask := respRouteGlobalMask(route)
	cur := s.maxRouteGen[route]
	if ver.v0 < cur.v0 {
		return true
	}
	if mask&respGlobalSlotV1 != 0 && ver.v1 < cur.v1 {
		return true
	}
	if mask&respGlobalSlotV2 != 0 && ver.v2 < cur.v2 {
		return true
	}
	if mask&respGlobalSlotV3 != 0 && ver.v3 < cur.v3 {
		return true
	}
	return false
}

func (s *respCacheShard) insertClockLocked(e *cachedHTTPResponse) {
	if e == nil || e.inRing {
		return
	}
	e.inRing = true
	if s.clockHead == nil {
		e.ringPrev = e
		e.ringNext = e
		s.clockHead = e
		s.clockHand = e
		return
	}
	hand := s.clockHand
	if hand == nil {
		hand = s.clockHead
		s.clockHand = hand
	}
	tail := hand.ringPrev
	tail.ringNext = e
	e.ringPrev = tail
	e.ringNext = hand
	hand.ringPrev = e
}

func (s *respCacheShard) unlinkClockLocked(e *cachedHTTPResponse) {
	if e == nil || !e.inRing {
		return
	}
	if e.ringNext == e {
		s.clockHead = nil
		s.clockHand = nil
	} else {
		e.ringPrev.ringNext = e.ringNext
		e.ringNext.ringPrev = e.ringPrev
		if s.clockHead == e {
			s.clockHead = e.ringNext
		}
		if s.clockHand == e {
			s.clockHand = e.ringNext
		}
	}
	e.inRing = false
	e.ringPrev = nil
	e.ringNext = nil
}

func (s *respCacheShard) publishBucketsLocked(dirtyMask uint64, addedBIdx uint, addedHash uint64, addedKey respCacheKey, added *cachedHTTPResponse) {
	for dirtyMask != 0 {
		bIdx := uint(bits.TrailingZeros64(dirtyMask))
		dirtyMask &= dirtyMask - 1
		if added != nil && bIdx == addedBIdx {
			s.rebuildBucketLocked(bIdx, addedHash, addedKey, added)
		} else {
			s.rebuildBucketLocked(bIdx, 0, respCacheKey{}, nil)
		}
	}
}

func (s *respCacheShard) rebuildBucketLocked(bIdx uint, addedHash uint64, addedKey respCacheKey, added *cachedHTTPResponse) {
	oldSnap := s.buckets[bIdx].Load()
	if oldSnap == nil && added == nil {
		return
	}
	var stackItems [16]*cachedHTTPResponse
	items := stackItems[:0]
	if oldSnap != nil {
		limit := min(int(oldSnap.count), len(oldSnap.head))
		for i := 0; i < limit; i++ {
			e := oldSnap.head[i]
			if e == added || (added != nil && e.keyHash == addedHash && e.key == addedKey) {
				continue
			}
			if cur, alive := s.entries[e.key]; alive && cur == e {
				items = append(items, e)
			}
		}
		for _, e := range oldSnap.tail {
			if e == added || (added != nil && e.keyHash == addedHash && e.key == addedKey) {
				continue
			}
			if cur, alive := s.entries[e.key]; alive && cur == e {
				items = append(items, e)
			}
		}
	}
	if added != nil {
		if cur, alive := s.entries[addedKey]; alive && cur == added {
			items = append(items, added)
		}
	}
	if len(items) == 0 {
		s.buckets[bIdx].Store(nil)
		return
	}
	next := &respCacheBucketSnap{count: uint16(min(len(items), 65535))}
	headLen := min(len(items), len(next.head))
	copy(next.head[:headLen], items[:headLen])
	if len(items) > len(next.head) {
		tail := make([]*cachedHTTPResponse, len(items)-len(next.head))
		copy(tail, items[len(next.head):])
		next.tail = tail
	}
	s.buckets[bIdx].Store(next)
}

func (s *respCacheShard) evictLocked(needBytes int64, needSlot bool, hasProtect bool, protectKey respCacheKey, nowNano int64, nowFn func() time.Time) (bool, uint64) {
	evictedAny := false
	var dirtyMask uint64
	nowLoaded := nowNano != 0

	needEvict := func() bool {
		return s.totalBytes+needBytes > respCacheMaxBytesPerShard || (needSlot && len(s.entries) >= respCacheMaxEntriesPerShard)
	}
	if !needEvict() {
		return false, 0
	}

	maxSteps := len(s.entries)*2 + 4
	for steps := 0; steps < maxSteps && needEvict(); steps++ {
		cur := s.clockHand
		if cur == nil {
			break
		}
		next := cur.ringNext
		if hasProtect && cur.key == protectKey {
			if cur.ringNext == cur {
				break
			}
			s.clockHand = next
			continue
		}
		if !nowLoaded && cur.expiresAtNano != 0 {
			if nowFn != nil {
				nowNano = nowFn().UnixNano()
			} else {
				nowNano = time.Now().UnixNano()
			}
			nowLoaded = true
		}
		expired := cur.expiresAtNano != 0 && nowLoaded && nowNano >= cur.expiresAtNano
		stale := expired || s.isStaleLocked(cur.key.route, cur.version)
		if !stale && cur.accessed.Load() {
			cur.accessed.Store(false)
			s.clockHand = next
			continue
		}
		s.totalBytes -= cur.totalBytes
		dirtyMask |= uint64(1) << respCacheBucketIndex(cur.keyHash)
		s.unlinkClockLocked(cur)
		delete(s.entries, cur.key)
		evictedAny = true
	}
	for k, existing := range s.entries {
		if !needEvict() {
			break
		}
		if hasProtect && k == protectKey {
			continue
		}
		s.totalBytes -= existing.totalBytes
		dirtyMask |= uint64(1) << respCacheBucketIndex(existing.keyHash)
		s.unlinkClockLocked(existing)
		delete(s.entries, k)
		evictedAny = true
	}
	if s.totalBytes < 0 {
		s.totalBytes = 0
	}
	return evictedAny, dirtyMask
}

func (c *httpResponseCache) getWithHash(shardIdx uint32, bIdx uint, keyHash uint64, key respCacheKey, ver respCacheVersion, nowNano int64) (*cachedHTTPResponse, bool) {
	shard := &c.shards[shardIdx]
	snap := shard.buckets[bIdx].Load()
	if snap == nil {
		return nil, false
	}
	var entry *cachedHTTPResponse
	limit := min(int(snap.count), len(snap.head))
	for i := 0; i < limit; i++ {
		e := snap.head[i]
		if e.keyHash == keyHash && e.key == key {
			entry = e
			break
		}
	}
	if entry == nil {
		for _, e := range snap.tail {
			if e.keyHash == keyHash && e.key == key {
				entry = e
				break
			}
		}
	}
	if entry == nil || entry.version != ver {
		return nil, false
	}
	if entry.expiresAtNano != 0 && nowNano != 0 && nowNano >= entry.expiresAtNano {
		return nil, false
	}
	if !entry.accessed.Load() {
		entry.accessed.Store(true)
	}
	return entry, true
}

func (c *httpResponseCache) get(shardIdx uint32, key respCacheKey, ver respCacheVersion, nowNano int64) (*cachedHTTPResponse, bool) {
	keyHash := respCacheKeyHash(key)
	return c.getWithHash(shardIdx, respCacheBucketIndex(keyHash), keyHash, key, ver, nowNano)
}

func (c *httpResponseCache) put(shardIdx uint32, key respCacheKey, entry *cachedHTTPResponse) {
	c.putAt(shardIdx, key, entry, 0)
}

func (c *httpResponseCache) putAt(shardIdx uint32, key respCacheKey, entry *cachedHTTPResponse, nowNano int64) {
	if entry == nil || len(entry.rawJSON) > respCacheMaxEntryBytes {
		return
	}
	keyHash := respCacheKeyHash(key)
	c.putAtWithHash(shardIdx, respCacheBucketIndex(keyHash), keyHash, key, entry, nowNano)
}

func (c *httpResponseCache) putAtWithHash(shardIdx uint32, bIdx uint, keyHash uint64, key respCacheKey, entry *cachedHTTPResponse, nowNano int64) {
	if entry == nil || len(entry.rawJSON) > respCacheMaxEntryBytes {
		return
	}
	shard := &c.shards[shardIdx]
	shard.mu.Lock()
	if shard.entries == nil {
		shard.entries = make(map[respCacheKey]*cachedHTTPResponse, 16)
	}
	shard.recordVersionLocked(key.route, entry.version)
	if shard.isStaleLocked(key.route, entry.version) {
		shard.mu.Unlock()
		return
	}
	var dirtyMask uint64
	if prev, exists := shard.entries[key]; exists {
		if nowNano == 0 && prev.expiresAtNano != 0 {
			nowNano = c.currentTimeNano()
		}
		prevExpired := nowNano != 0 && prev.expiresAtNano != 0 && nowNano >= prev.expiresAtNano
		prevInvalid := prevExpired || shard.isStaleLocked(key.route, prev.version)
		if !prevInvalid && prev.version == entry.version && (prev.gzipped.Load() != nil || entry.gzipped.Load() == nil) {
			shard.mu.Unlock()
			return
		}
		if !prevInvalid && prev.version != entry.version && respVersionPrecedes(entry.version, prev.version) {
			shard.mu.Unlock()
			return
		}
		shard.totalBytes -= prev.totalBytes
		if shard.totalBytes < 0 {
			shard.totalBytes = 0
		}
		shard.unlinkClockLocked(prev)
		delete(shard.entries, key)
		dirtyMask |= uint64(1) << bIdx
	}
	if shard.totalBytes+entry.totalBytes > respCacheMaxBytesPerShard || len(shard.entries) >= respCacheMaxEntriesPerShard {
		_, evictedMask := shard.evictLocked(entry.totalBytes, true, false, respCacheKey{}, nowNano, c.now)
		dirtyMask |= evictedMask
	}
	var added *cachedHTTPResponse
	if shard.totalBytes+entry.totalBytes <= respCacheMaxBytesPerShard && len(shard.entries) < respCacheMaxEntriesPerShard {
		entry.keyHash = keyHash
		entry.key = key
		shard.entries[key] = entry
		shard.insertClockLocked(entry)
		shard.totalBytes += entry.totalBytes
		dirtyMask |= uint64(1) << bIdx
		added = entry
	}
	if dirtyMask != 0 {
		shard.publishBucketsLocked(dirtyMask, bIdx, keyHash, key, added)
	}
	shard.mu.Unlock()
}

func (c *httpResponseCache) ensureGzipped(shardIdx uint32, key respCacheKey, entry *cachedHTTPResponse) *cachedGzipPayload {
	if existing := entry.gzipped.Load(); existing != nil {
		return existing
	}
	entry.gzipMu.Lock()
	if existing := entry.gzipped.Load(); existing != nil {
		entry.gzipMu.Unlock()
		return existing
	}
	gzBytes, ok := compressGzipOnce(entry.rawJSON)
	if !ok {
		entry.gzipMu.Unlock()
		return nil
	}
	payload := &cachedGzipPayload{
		data:      gzBytes,
		lenHeader: contentLengthHeader(len(gzBytes)),
	}
	canStore := len(entry.rawJSON)+len(gzBytes) <= respCacheMaxEntryBytes
	if canStore {
		entry.gzipped.Store(payload)
	}
	entry.gzipMu.Unlock()

	if canStore {
		shard := &c.shards[shardIdx]
		shard.mu.Lock()
		if cur, exists := shard.entries[key]; exists && cur == entry {
			delta := int64(len(gzBytes))
			entry.totalBytes += delta
			shard.totalBytes += delta
			if shard.totalBytes > respCacheMaxBytesPerShard {
				if _, dirtyMask := shard.evictLocked(0, false, true, key, 0, c.now); dirtyMask != 0 {
					shard.publishBucketsLocked(dirtyMask, 0, 0, respCacheKey{}, nil)
				}
			}
		}
		shard.mu.Unlock()
	}
	return payload
}

func (c *httpResponseCache) totalBytes() int64 {
	if c == nil {
		return 0
	}
	var sum int64
	for i := range c.shards {
		c.shards[i].mu.RLock()
		sum += c.shards[i].totalBytes
		c.shards[i].mu.RUnlock()
	}
	return sum
}

func compressGzipOnce(raw []byte) ([]byte, bool) {
	compBuf := borrowGzipBuf()
	gz := borrowGzipWriter(compBuf)
	_, writeErr := gz.Write(raw)
	closeErr := gz.Close()
	releaseGzipWriter(gz)
	if writeErr != nil || closeErr != nil {
		releaseGzipBuf(compBuf)
		return nil, false
	}
	out := make([]byte, compBuf.Len())
	copy(out, compBuf.Bytes())
	releaseGzipBuf(compBuf)
	return out, true
}

func shouldServeGzipped(w http.ResponseWriter, req *http.Request) bool {
	if req == nil || req.Method == http.MethodHead {
		return false
	}
	if _, ok := w.(*gzipResponseWriter); ok {
		return true
	}
	if firstHeaderValue(req.Header, "Upgrade") != "" {
		return false
	}
	return acceptsGzip(req)
}

func writeUncachedJSONBytesWithETag(w http.ResponseWriter, req *http.Request, body []byte, etag string) {
	headers := w.Header()
	headers["Etag"] = []string{etag}[:1:1]
	headers["Cache-Control"] = headerValCacheControlNoStore
	headers["X-Content-Type-Options"] = headerValNoSniff
	if req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], etag) {
		addVaryAcceptEncoding(headers)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	headers["Content-Type"] = headerValContentTypeJSON
	if grw, ok := w.(*gzipResponseWriter); ok && grw.writeBufferedResponse(http.StatusOK, body) {
		return
	}
	if len(body) >= gzipMinBytes {
		addVaryAcceptEncoding(headers)
	}
	headers["Content-Length"] = contentLengthHeader(len(body))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func marshalJSONWithNewline(buf *bytes.Buffer, payload any) error {
	if appendFastPayloadJSONLine(buf, payload) {
		return nil
	}
	if err := jsonv2.MarshalWrite(buf, payload, jsonWriteOptsV1); err != nil {
		return err
	}
	return buf.WriteByte('\n')
}

func (h *Handler) tryServeCachedJSON(w http.ResponseWriter, req *http.Request, key respCacheKey, ver respCacheVersion) bool {
	if h == nil || h.respCache == nil {
		return false
	}
	shardIdx, bIdx, keyHash := respCacheLocate(key)
	var nowNano int64
	if key.route == respRouteSchoolHeatmap || key.route == respRouteSchoolMoodSummary {
		nowNano = h.currentTime().UnixNano()
	}
	entry, hit := h.respCache.getWithHash(shardIdx, bIdx, keyHash, key, ver, nowNano)
	if !hit {
		return false
	}
	notModified := req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], entry.etag)
	wantGzip := !notModified && len(entry.rawJSON) >= gzipMinBytes && shouldServeGzipped(w, req)
	h.writeCachedHTTPResponse(w, req, shardIdx, key, entry, notModified, wantGzip, nil)
	return true
}

func (h *Handler) serveCachedRoute(
	w http.ResponseWriter,
	req *http.Request,
	key respCacheKey,
	preVer respCacheVersion,
	cacheable bool,
	ttl time.Duration,
	fetch func(ctx context.Context, buf *bytes.Buffer) (respCacheVersion, bool, error),
) {
	var nowNano int64
	if ttl > 0 && h != nil {
		nowNano = h.currentTime().UnixNano()
	}
	shardIdx, bIdx, keyHash := respCacheLocate(key)
	if cacheable && h != nil && h.respCache != nil {
		if entry, hit := h.respCache.getWithHash(shardIdx, bIdx, keyHash, key, preVer, nowNano); hit {
			notModified := req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], entry.etag)
			wantGzip := !notModified && len(entry.rawJSON) >= gzipMinBytes && shouldServeGzipped(w, req)
			h.writeCachedHTTPResponse(w, req, shardIdx, key, entry, notModified, wantGzip, nil)
			return
		}
	}

	if !cacheable || h == nil || h.respCache == nil {
		buf := jsonBufferPool.Get().(*bytes.Buffer)
		buf.Reset()
		var ctx context.Context
		if req != nil {
			ctx = req.Context()
		} else {
			ctx = context.Background()
		}
		_, _, err := fetch(ctx, buf)
		if err != nil {
			if buf.Cap() <= maxPooledJSONBufCap {
				buf.Reset()
				jsonBufferPool.Put(buf)
			}
			h.writeStoreError(w, err)
			return
		}
		body := buf.Bytes()
		etag := computeWeakETag(body)
		writeUncachedJSONBytesWithETag(w, req, body, etag)
		if buf.Cap() <= maxPooledJSONBufCap {
			buf.Reset()
			jsonBufferPool.Put(buf)
		}
		return
	}

	flight := &h.respCache.flights[shardIdx]
	flightKey := respFlightKey{key: key, ver: preVer}
	flight.mu.Lock()
	if flight.calls == nil {
		flight.calls = make(map[respFlightKey]*respFlightCall, 8)
	}
	if entry, hit := h.respCache.getWithHash(shardIdx, bIdx, keyHash, key, preVer, nowNano); hit {
		flight.mu.Unlock()
		notModified := req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], entry.etag)
		wantGzip := !notModified && len(entry.rawJSON) >= gzipMinBytes && shouldServeGzipped(w, req)
		h.writeCachedHTTPResponse(w, req, shardIdx, key, entry, notModified, wantGzip, nil)
		return
	}
	if activeCall, ok := flight.calls[flightKey]; ok {
		flight.mu.Unlock()
		if req != nil {
			select {
			case <-activeCall.done:
			case <-req.Context().Done():
				return
			}
		} else {
			<-activeCall.done
		}
		if activeCall.result.err != nil {
			h.writeStoreError(w, activeCall.result.err)
			return
		}
		if activeCall.result.entry != nil {
			entry := activeCall.result.entry
			notModified := req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], entry.etag)
			wantGzip := !notModified && len(entry.rawJSON) >= gzipMinBytes && shouldServeGzipped(w, req)
			h.writeCachedHTTPResponse(w, req, shardIdx, key, entry, notModified, wantGzip, nil)
			return
		}
		if activeCall.result.rawBody != nil {
			writeUncachedJSONBytesWithETag(w, req, activeCall.result.rawBody, activeCall.result.etag)
			return
		}
		return
	}

	call := &respFlightCall{done: make(chan struct{})}
	flight.calls[flightKey] = call
	flight.mu.Unlock()

	completed := false
	flightFinished := false
	finishFlight := func() {
		if flightFinished {
			return
		}
		flightFinished = true
		flight.mu.Lock()
		if cur, ok := flight.calls[flightKey]; ok && cur == call {
			delete(flight.calls, flightKey)
		}
		flight.mu.Unlock()
		close(call.done)
	}
	defer func() {
		if !completed {
			call.result.err = errors.New("cache fill aborted")
		}
		finishFlight()
	}()

	var leaderCtx context.Context
	var cancel context.CancelFunc
	if req != nil {
		leaderCtx, cancel = context.WithTimeout(context.WithoutCancel(req.Context()), singleflightTimeout)
	} else {
		leaderCtx, cancel = context.WithTimeout(context.Background(), singleflightTimeout)
	}
	defer cancel()

	buf := jsonBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	postVer, postOK, err := fetch(leaderCtx, buf)
	if err != nil {
		call.result.err = err
		completed = true
		if buf.Cap() <= maxPooledJSONBufCap {
			buf.Reset()
			jsonBufferPool.Put(buf)
		}
		finishFlight()
		if req == nil || req.Context().Err() == nil {
			h.writeStoreError(w, err)
		}
		return
	}

	body := buf.Bytes()
	etag := computeWeakETag(body)
	if !postOK || postVer != preVer || len(body) > respCacheMaxEntryBytes {
		rawCopy := make([]byte, len(body))
		copy(rawCopy, body)
		if buf.Cap() <= maxPooledJSONBufCap {
			buf.Reset()
			jsonBufferPool.Put(buf)
		}
		call.result.rawBody = rawCopy
		call.result.etag = etag
		completed = true
		finishFlight()
		if req == nil || req.Context().Err() == nil {
			writeUncachedJSONBytesWithETag(w, req, rawCopy, etag)
		}
		return
	}

	rawCopy := make([]byte, len(body))
	copy(rawCopy, body)
	if buf.Cap() <= maxPooledJSONBufCap {
		buf.Reset()
		jsonBufferPool.Put(buf)
	}

	var expiresAtNano int64
	if ttl > 0 && h != nil {
		nowNano = h.currentTime().UnixNano()
		expiresAtNano = nowNano + int64(ttl)
	}
	entry := &cachedHTTPResponse{
		version:       preVer,
		expiresAtNano: expiresAtNano,
		rawJSON:       rawCopy,
		rawLenHeader:  contentLengthHeader(len(rawCopy)),
		etag:          etag,
		etagHeader:    []string{etag}[:1:1],
		totalBytes:    int64(respCacheEntryOverhead + len(rawCopy) + len(etag)),
	}

	notModified := req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], etag)
	wantGzip := !notModified && len(rawCopy) >= gzipMinBytes && shouldServeGzipped(w, req)
	var preGzip *cachedGzipPayload
	if wantGzip {
		if gzBytes, ok := compressGzipOnce(rawCopy); ok {
			preGzip = &cachedGzipPayload{
				data:      gzBytes,
				lenHeader: contentLengthHeader(len(gzBytes)),
			}
			if len(rawCopy)+len(gzBytes) <= respCacheMaxEntryBytes {
				entry.gzipped.Store(preGzip)
				entry.totalBytes += int64(len(gzBytes))
			}
		}
	}

	h.respCache.putAtWithHash(shardIdx, bIdx, keyHash, key, entry, nowNano)
	call.result.entry = entry
	completed = true
	finishFlight()
	if req == nil || req.Context().Err() == nil {
		h.writeCachedHTTPResponse(w, req, shardIdx, key, entry, notModified, wantGzip, preGzip)
	}
}

func (h *Handler) writeAndCacheJSON(
	w http.ResponseWriter,
	req *http.Request,
	key respCacheKey,
	preVer respCacheVersion,
	postVer respCacheVersion,
	postOK bool,
	payload any,
) {
	buf := jsonBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	if err := marshalJSONWithNewline(buf, payload); err != nil {
		if buf.Cap() <= maxPooledJSONBufCap {
			buf.Reset()
			jsonBufferPool.Put(buf)
		}
		writeInternalErrorJSON(w)
		return
	}
	body := buf.Bytes()
	etag := computeWeakETag(body)

	wantCache := h != nil && h.respCache != nil && postOK && postVer == preVer && len(body) <= respCacheMaxEntryBytes
	if !wantCache {
		writeUncachedJSONBytesWithETag(w, req, body, etag)
		if buf.Cap() <= maxPooledJSONBufCap {
			buf.Reset()
			jsonBufferPool.Put(buf)
		}
		return
	}

	rawCopy := make([]byte, len(body))
	copy(rawCopy, body)
	if buf.Cap() <= maxPooledJSONBufCap {
		buf.Reset()
		jsonBufferPool.Put(buf)
	}

	entry := &cachedHTTPResponse{
		version:      preVer,
		rawJSON:      rawCopy,
		rawLenHeader: contentLengthHeader(len(rawCopy)),
		etag:         etag,
		etagHeader:   []string{etag}[:1:1],
		totalBytes:   int64(respCacheEntryOverhead + len(rawCopy) + len(etag)),
	}

	notModified := req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], etag)
	wantGzip := !notModified && len(rawCopy) >= gzipMinBytes && shouldServeGzipped(w, req)
	var preGzip *cachedGzipPayload
	if wantGzip {
		if gzBytes, ok := compressGzipOnce(rawCopy); ok {
			preGzip = &cachedGzipPayload{
				data:      gzBytes,
				lenHeader: contentLengthHeader(len(gzBytes)),
			}
			if len(rawCopy)+len(gzBytes) <= respCacheMaxEntryBytes {
				entry.gzipped.Store(preGzip)
				entry.totalBytes += int64(len(gzBytes))
			}
		}
	}

	shardIdx, bIdx, keyHash := respCacheLocate(key)
	h.respCache.putAtWithHash(shardIdx, bIdx, keyHash, key, entry, 0)
	h.writeCachedHTTPResponse(w, req, shardIdx, key, entry, notModified, wantGzip, preGzip)
}

func (h *Handler) writeCachedHTTPResponse(
	w http.ResponseWriter,
	req *http.Request,
	shardIdx uint32,
	key respCacheKey,
	entry *cachedHTTPResponse,
	notModified bool,
	wantGzip bool,
	preGzip *cachedGzipPayload,
) {
	headers := w.Header()
	headers["Etag"] = entry.etagHeader
	headers["Cache-Control"] = headerValCacheControlNoStore
	headers["X-Content-Type-Options"] = headerValNoSniff
	if notModified {
		addVaryAcceptEncoding(headers)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	headers["Content-Type"] = headerValContentTypeJSON
	if wantGzip {
		gzPayload := preGzip
		if gzPayload == nil {
			gzPayload = entry.gzipped.Load()
		}
		if gzPayload == nil && h != nil && h.respCache != nil {
			gzPayload = h.respCache.ensureGzipped(shardIdx, key, entry)
		}
		if gzPayload != nil {
			addVaryAcceptEncoding(headers)
			headers["Content-Encoding"] = headerValContentEncodingGzip
			headers["Content-Length"] = gzPayload.lenHeader
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(gzPayload.data)
			return
		}
	}
	if len(entry.rawJSON) >= gzipMinBytes {
		addVaryAcceptEncoding(headers)
	}
	headers["Content-Length"] = entry.rawLenHeader
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(entry.rawJSON)
}
