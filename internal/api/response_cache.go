package api

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"hash/maphash"
	"math/bits"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const (
	responseCacheShardCount         = 16
	responseCacheBucketsPerShard    = 64
	responseCacheMaxTotalBytes      = 16 << 20
	responseCacheMaxBytesPerShard   = responseCacheMaxTotalBytes / responseCacheShardCount
	responseCacheMaxEntryBytes      = 256 << 10
	responseCacheMaxEntriesPerShard = 1024
	responseCacheEntryOverhead      = 256
	analyticsCacheTTL               = 30 * time.Second
	singleflightTimeout             = 10 * time.Second
)

type cachedRoute uint8

const (
	cachedRouteCounselorCases cachedRoute = iota
	cachedRouteCounselorSchoolCases
	cachedRouteCounselorCaseDetail
	cachedRouteStudentCases
	cachedRouteStudentCaseDetail
	cachedRouteSchoolCases
	cachedRouteSchoolScopedCases
	cachedRouteSchoolCaseDetail
	cachedRouteSchoolHeatmap
	cachedRouteSchoolMoodSummary
	cachedRouteFriendsList
	cachedRouteFriendMessages
	cachedRouteCounselorSchools
	cachedRouteAdminSchools
	cachedRouteAdminInvites
	cachedRouteAdminUsers
	cachedRouteUserCheckins
	cachedRouteUserWHO5
	cachedRouteCount
)

var responseCacheHashSeed = maphash.MakeSeed()

type responseCacheKey struct {
	route           cachedRoute
	role            string
	actorID         string
	scopeID         string
	primaryFilter   string
	secondaryFilter string
	afterID         string
	limit           int
	offset          int
}

type responseCacheVersion struct {
	v0 uint64
	v1 uint64
	v2 uint64
	v3 uint64
}

type cachedGzipPayload struct {
	data      []byte
	lenHeader []string
}

type responseCacheBucketSnapshot struct {
	count uint16
	head  [4]*cachedHTTPResponse
	tail  []*cachedHTTPResponse
}

type cachedHTTPResponse struct {
	keyHash         uint64
	key             responseCacheKey
	version         responseCacheVersion
	expiresAtNano   int64
	rawJSON         []byte
	rawLenHeader    []string
	etag            string
	etagHeader      []string
	gzipMu          sync.Mutex
	gzipped         atomic.Pointer[cachedGzipPayload]
	gzipUncacheable atomic.Bool
	totalBytes      int64
	accessed        atomic.Bool
	inRing          bool
	ringPrev        *cachedHTTPResponse
	ringNext        *cachedHTTPResponse
}

type responseCacheShardData struct {
	mu          sync.Mutex
	entries     map[responseCacheKey]*cachedHTTPResponse
	buckets     [responseCacheBucketsPerShard]atomic.Pointer[responseCacheBucketSnapshot]
	totalBytes  int64
	maxExtGen   uint64
	maxRouteGen [cachedRouteCount]responseCacheVersion
	clockHead   *cachedHTTPResponse
	clockHand   *cachedHTTPResponse
}

type responseCacheShard struct {
	responseCacheShardData
	_ [(64 - unsafe.Sizeof(responseCacheShardData{})%64) % 64]byte
}

type responseFlightKey struct {
	key responseCacheKey
	ver responseCacheVersion
}

type responseFlightResult struct {
	entry   *cachedHTTPResponse
	rawBody []byte
	etag    string
	err     error
}

type responseFlightCall struct {
	done   chan struct{}
	result responseFlightResult
}

type responseFlightShardData struct {
	mu    sync.Mutex
	calls map[responseFlightKey]*responseFlightCall
}

type responseFlightShard struct {
	responseFlightShardData
	_ [(64 - unsafe.Sizeof(responseFlightShardData{})%64) % 64]byte
}

var (
	_ [0]byte = [unsafe.Sizeof(responseCacheShard{}) % 64]byte{}
	_ [0]byte = [unsafe.Sizeof(responseFlightShard{}) % 64]byte{}
)

type httpResponseCache struct {
	shards  [responseCacheShardCount]responseCacheShard
	flights [responseCacheShardCount]responseFlightShard
	now     func() time.Time
}

func newHTTPResponseCache() *httpResponseCache {
	cache := &httpResponseCache{
		now: time.Now,
	}
	for i := range cache.shards {
		cache.shards[i].entries = make(map[responseCacheKey]*cachedHTTPResponse, 16)
		cache.flights[i].calls = make(map[responseFlightKey]*responseFlightCall, 8)
	}
	return cache
}

func (c *httpResponseCache) currentTimeNano() int64 {
	if c != nil && c.now != nil {
		return c.now().UnixNano()
	}
	return time.Now().UnixNano()
}

func responseCacheKeyHash(key responseCacheKey) uint64 {
	h := uint64(key.route)*0x9e3779b97f4a7c15 ^
		uint64(key.limit)*0xbf58476d1ce4e5b9 ^
		uint64(key.offset)*0x94d049bb133111eb
	if key.role != "" {
		h ^= maphash.String(responseCacheHashSeed, key.role) * 0x9e3779b97f4a7c15
	}
	if key.actorID != "" {
		h ^= maphash.String(responseCacheHashSeed, key.actorID) * 0xbf58476d1ce4e5b9
	}
	if key.scopeID != "" {
		h ^= maphash.String(responseCacheHashSeed, key.scopeID) * 0x94d049bb133111eb
	}
	if key.primaryFilter != "" {
		h ^= maphash.String(responseCacheHashSeed, key.primaryFilter) * 0xd6e8feb86659fd93
	}
	if key.secondaryFilter != "" {
		h ^= maphash.String(responseCacheHashSeed, key.secondaryFilter) * 0xa5a3564e27f8862d
	}
	if key.afterID != "" {
		h ^= maphash.String(responseCacheHashSeed, key.afterID) * 0x517cc1b727220a95
	}
	h ^= h >> 30
	h *= 0xbf58476d1ce4e5b9
	h ^= h >> 27
	h *= 0x94d049bb133111eb
	return h ^ (h >> 31)
}

func responseCacheBucketIndex(hash uint64) uint {
	return uint((hash >> 4) & (responseCacheBucketsPerShard - 1))
}

func responseCacheLocate(key responseCacheKey) (uint32, uint, uint64) {
	hash := responseCacheKeyHash(key)
	return uint32(hash) & (responseCacheShardCount - 1), responseCacheBucketIndex(hash), hash
}

func responseCacheShardIndex(key responseCacheKey) uint32 {
	return uint32(responseCacheKeyHash(key)) & (responseCacheShardCount - 1)
}

const (
	responseCacheGlobalSlotV0 uint8 = 1 << iota
	responseCacheGlobalSlotV1
	responseCacheGlobalSlotV2
	responseCacheGlobalSlotV3
)

var cachedRouteGlobalMasks = [cachedRouteCount]uint8{
	cachedRouteCounselorCases:       responseCacheGlobalSlotV0 | responseCacheGlobalSlotV1 | responseCacheGlobalSlotV3,
	cachedRouteCounselorSchoolCases: responseCacheGlobalSlotV0 | responseCacheGlobalSlotV1,
	cachedRouteCounselorCaseDetail:  responseCacheGlobalSlotV0 | responseCacheGlobalSlotV2,
	cachedRouteStudentCases:         responseCacheGlobalSlotV0,
	cachedRouteStudentCaseDetail:    responseCacheGlobalSlotV0,
	cachedRouteSchoolCases:          responseCacheGlobalSlotV0 | responseCacheGlobalSlotV1,
	cachedRouteSchoolScopedCases:    responseCacheGlobalSlotV0,
	cachedRouteSchoolCaseDetail:     responseCacheGlobalSlotV0,
	cachedRouteSchoolHeatmap:        responseCacheGlobalSlotV0 | responseCacheGlobalSlotV2,
	cachedRouteSchoolMoodSummary:    responseCacheGlobalSlotV0 | responseCacheGlobalSlotV2,
	cachedRouteFriendsList:          responseCacheGlobalSlotV0 | responseCacheGlobalSlotV1 | responseCacheGlobalSlotV2,
	cachedRouteFriendMessages:       responseCacheGlobalSlotV0 | responseCacheGlobalSlotV1 | responseCacheGlobalSlotV2,
	cachedRouteCounselorSchools:     responseCacheGlobalSlotV0 | responseCacheGlobalSlotV1,
	cachedRouteAdminSchools:         responseCacheGlobalSlotV0 | responseCacheGlobalSlotV1,
	cachedRouteAdminInvites:         responseCacheGlobalSlotV0 | responseCacheGlobalSlotV1 | responseCacheGlobalSlotV2,
	cachedRouteAdminUsers:           responseCacheGlobalSlotV0 | responseCacheGlobalSlotV1 | responseCacheGlobalSlotV2 | responseCacheGlobalSlotV3,
	cachedRouteUserCheckins:         responseCacheGlobalSlotV0,
	cachedRouteUserWHO5:             responseCacheGlobalSlotV0,
}

func cachedRouteGlobalMask(route cachedRoute) uint8 {
	if int(route) >= len(cachedRouteGlobalMasks) {
		return responseCacheGlobalSlotV0
	}
	return cachedRouteGlobalMasks[route] | responseCacheGlobalSlotV0
}

func responseCacheVersionPrecedes(candidate, prev responseCacheVersion) bool {
	return candidate.v0 < prev.v0 || candidate.v1 < prev.v1 || candidate.v2 < prev.v2 || candidate.v3 < prev.v3
}

func (s *responseCacheShard) recordVersionLocked(route cachedRoute, ver responseCacheVersion) {
	if ver.v0 > s.maxExtGen {
		s.maxExtGen = ver.v0
	}
	mask := cachedRouteGlobalMask(route)
	cur := s.maxRouteGen[route]
	if ver.v0 > cur.v0 {
		cur.v0 = ver.v0
	}
	if mask&responseCacheGlobalSlotV1 != 0 && ver.v1 > cur.v1 {
		cur.v1 = ver.v1
	}
	if mask&responseCacheGlobalSlotV2 != 0 && ver.v2 > cur.v2 {
		cur.v2 = ver.v2
	}
	if mask&responseCacheGlobalSlotV3 != 0 && ver.v3 > cur.v3 {
		cur.v3 = ver.v3
	}
	s.maxRouteGen[route] = cur
}

func (s *responseCacheShard) isStaleLocked(route cachedRoute, ver responseCacheVersion) bool {
	if ver.v0 < s.maxExtGen {
		return true
	}
	mask := cachedRouteGlobalMask(route)
	cur := s.maxRouteGen[route]
	if ver.v0 < cur.v0 {
		return true
	}
	if mask&responseCacheGlobalSlotV1 != 0 && ver.v1 < cur.v1 {
		return true
	}
	if mask&responseCacheGlobalSlotV2 != 0 && ver.v2 < cur.v2 {
		return true
	}
	if mask&responseCacheGlobalSlotV3 != 0 && ver.v3 < cur.v3 {
		return true
	}
	return false
}

func (s *responseCacheShard) insertClockLocked(entry *cachedHTTPResponse) {
	if entry == nil || entry.inRing {
		return
	}
	entry.inRing = true
	if s.clockHead == nil {
		entry.ringPrev = entry
		entry.ringNext = entry
		s.clockHead = entry
		s.clockHand = entry
		return
	}
	hand := s.clockHand
	if hand == nil {
		hand = s.clockHead
		s.clockHand = hand
	}
	tail := hand.ringPrev
	tail.ringNext = entry
	entry.ringPrev = tail
	entry.ringNext = hand
	hand.ringPrev = entry
}

func (s *responseCacheShard) unlinkClockLocked(entry *cachedHTTPResponse) {
	if entry == nil || !entry.inRing {
		return
	}
	if entry.ringNext == entry {
		s.clockHead = nil
		s.clockHand = nil
	} else {
		entry.ringPrev.ringNext = entry.ringNext
		entry.ringNext.ringPrev = entry.ringPrev
		if s.clockHead == entry {
			s.clockHead = entry.ringNext
		}
		if s.clockHand == entry {
			s.clockHand = entry.ringNext
		}
	}
	entry.inRing = false
	entry.ringPrev = nil
	entry.ringNext = nil
}

func (s *responseCacheShard) publishBucketsLocked(dirtyMask uint64, addedBucketIdx uint, addedHash uint64, addedKey responseCacheKey, added *cachedHTTPResponse, nowNano *int64, nowFn func() time.Time) {
	for dirtyMask != 0 {
		bucketIdx := uint(bits.TrailingZeros64(dirtyMask))
		dirtyMask &= dirtyMask - 1
		if added != nil && bucketIdx == addedBucketIdx {
			s.rebuildBucketLocked(bucketIdx, addedHash, addedKey, added, nowNano, nowFn)
		} else {
			s.rebuildBucketLocked(bucketIdx, 0, responseCacheKey{}, nil, nowNano, nowFn)
		}
	}
}

func (s *responseCacheShard) isEntryExpiredOrStaleLocked(entry *cachedHTTPResponse, nowNano *int64, nowFn func() time.Time) bool {
	if s.isStaleLocked(entry.key.route, entry.version) {
		return true
	}
	if entry.expiresAtNano != 0 {
		if *nowNano == 0 {
			if nowFn != nil {
				*nowNano = nowFn().UnixNano()
			} else {
				*nowNano = time.Now().UnixNano()
			}
		}
		if *nowNano >= entry.expiresAtNano {
			return true
		}
	}
	return false
}

func (s *responseCacheShard) rebuildBucketLocked(bucketIdx uint, addedHash uint64, addedKey responseCacheKey, added *cachedHTTPResponse, nowNano *int64, nowFn func() time.Time) {
	oldSnap := s.buckets[bucketIdx].Load()
	if oldSnap == nil && added == nil {
		return
	}
	var stackItems [16]*cachedHTTPResponse
	items := stackItems[:0]
	if oldSnap != nil {
		limit := min(int(oldSnap.count), len(oldSnap.head))
		for i := 0; i < limit; i++ {
			entry := oldSnap.head[i]
			if entry == added || (added != nil && entry.keyHash == addedHash && entry.key == addedKey) {
				continue
			}
			if cur, alive := s.entries[entry.key]; alive && cur == entry {
				if s.isEntryExpiredOrStaleLocked(entry, nowNano, nowFn) {
					s.totalBytes -= entry.totalBytes
					if s.totalBytes < 0 {
						s.totalBytes = 0
					}
					s.unlinkClockLocked(entry)
					delete(s.entries, entry.key)
					continue
				}
				items = append(items, entry)
			}
		}
		for _, entry := range oldSnap.tail {
			if entry == added || (added != nil && entry.keyHash == addedHash && entry.key == addedKey) {
				continue
			}
			if cur, alive := s.entries[entry.key]; alive && cur == entry {
				if s.isEntryExpiredOrStaleLocked(entry, nowNano, nowFn) {
					s.totalBytes -= entry.totalBytes
					if s.totalBytes < 0 {
						s.totalBytes = 0
					}
					s.unlinkClockLocked(entry)
					delete(s.entries, entry.key)
					continue
				}
				items = append(items, entry)
			}
		}
	}
	if added != nil {
		if cur, alive := s.entries[addedKey]; alive && cur == added {
			items = append(items, added)
		}
	}
	if len(items) == 0 {
		s.buckets[bucketIdx].Store(nil)
		return
	}
	next := &responseCacheBucketSnapshot{count: uint16(min(len(items), 65535))}
	headLen := min(len(items), len(next.head))
	copy(next.head[:headLen], items[:headLen])
	if len(items) > len(next.head) {
		tail := make([]*cachedHTTPResponse, len(items)-len(next.head))
		copy(tail, items[len(next.head):])
		next.tail = tail
	}
	s.buckets[bucketIdx].Store(next)
}

func (s *responseCacheShard) evictLocked(needBytes int64, needSlot bool, hasProtect bool, protectKey responseCacheKey, nowNano *int64, nowFn func() time.Time) (bool, uint64) {
	evictedAny := false
	var dirtyMask uint64

	needEvict := func() bool {
		return s.totalBytes+needBytes > responseCacheMaxBytesPerShard || (needSlot && len(s.entries) >= responseCacheMaxEntriesPerShard)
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
		if *nowNano == 0 && cur.expiresAtNano != 0 {
			if nowFn != nil {
				*nowNano = nowFn().UnixNano()
			} else {
				*nowNano = time.Now().UnixNano()
			}
		}
		expired := cur.expiresAtNano != 0 && *nowNano != 0 && *nowNano >= cur.expiresAtNano
		stale := expired || s.isStaleLocked(cur.key.route, cur.version)
		if !stale && cur.accessed.Load() {
			cur.accessed.Store(false)
			s.clockHand = next
			continue
		}
		s.totalBytes -= cur.totalBytes
		dirtyMask |= uint64(1) << responseCacheBucketIndex(cur.keyHash)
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
		dirtyMask |= uint64(1) << responseCacheBucketIndex(existing.keyHash)
		s.unlinkClockLocked(existing)
		delete(s.entries, k)
		evictedAny = true
	}
	if s.totalBytes < 0 {
		s.totalBytes = 0
	}
	return evictedAny, dirtyMask
}

func (c *httpResponseCache) getWithHash(shardIdx uint32, bucketIdx uint, keyHash uint64, key responseCacheKey, ver responseCacheVersion, nowNano int64) (*cachedHTTPResponse, bool) {
	shard := &c.shards[shardIdx]
	snap := shard.buckets[bucketIdx].Load()
	if snap == nil {
		return nil, false
	}
	var entry *cachedHTTPResponse
	limit := min(int(snap.count), len(snap.head))
	for i := 0; i < limit; i++ {
		candidate := snap.head[i]
		if candidate.keyHash == keyHash && candidate.key == key {
			entry = candidate
			break
		}
	}
	if entry == nil {
		for _, candidate := range snap.tail {
			if candidate.keyHash == keyHash && candidate.key == key {
				entry = candidate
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

func (c *httpResponseCache) get(shardIdx uint32, key responseCacheKey, ver responseCacheVersion, nowNano int64) (*cachedHTTPResponse, bool) {
	keyHash := responseCacheKeyHash(key)
	return c.getWithHash(shardIdx, responseCacheBucketIndex(keyHash), keyHash, key, ver, nowNano)
}

func (c *httpResponseCache) put(shardIdx uint32, key responseCacheKey, entry *cachedHTTPResponse) {
	c.putAt(shardIdx, key, entry, 0)
}

func (c *httpResponseCache) putAt(shardIdx uint32, key responseCacheKey, entry *cachedHTTPResponse, nowNano int64) {
	if entry == nil || len(entry.rawJSON) > responseCacheMaxEntryBytes {
		return
	}
	keyHash := responseCacheKeyHash(key)
	c.putAtWithHash(shardIdx, responseCacheBucketIndex(keyHash), keyHash, key, entry, nowNano)
}

func (c *httpResponseCache) putAtWithHash(shardIdx uint32, bucketIdx uint, keyHash uint64, key responseCacheKey, entry *cachedHTTPResponse, nowNano int64) {
	if entry == nil || len(entry.rawJSON) > responseCacheMaxEntryBytes {
		return
	}
	shard := &c.shards[shardIdx]
	shard.mu.Lock()
	if shard.entries == nil {
		shard.entries = make(map[responseCacheKey]*cachedHTTPResponse, 16)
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
		if !prevInvalid && prev.version != entry.version && responseCacheVersionPrecedes(entry.version, prev.version) {
			shard.mu.Unlock()
			return
		}
		shard.totalBytes -= prev.totalBytes
		if shard.totalBytes < 0 {
			shard.totalBytes = 0
		}
		shard.unlinkClockLocked(prev)
		delete(shard.entries, key)
		dirtyMask |= uint64(1) << bucketIdx
	}
	if shard.totalBytes+entry.totalBytes > responseCacheMaxBytesPerShard || len(shard.entries) >= responseCacheMaxEntriesPerShard {
		_, evictedMask := shard.evictLocked(entry.totalBytes, true, false, responseCacheKey{}, &nowNano, c.now)
		dirtyMask |= evictedMask
	}
	var added *cachedHTTPResponse
	if shard.totalBytes+entry.totalBytes <= responseCacheMaxBytesPerShard && len(shard.entries) < responseCacheMaxEntriesPerShard {
		entry.keyHash = keyHash
		entry.key = key
		shard.entries[key] = entry
		shard.insertClockLocked(entry)
		shard.totalBytes += entry.totalBytes
		dirtyMask |= uint64(1) << bucketIdx
		added = entry
	}
	if dirtyMask != 0 {
		shard.publishBucketsLocked(dirtyMask, bucketIdx, keyHash, key, added, &nowNano, c.now)
	}
	shard.mu.Unlock()
}

func (c *httpResponseCache) ensureGzipped(shardIdx uint32, key responseCacheKey, entry *cachedHTTPResponse) *cachedGzipPayload {
	if existing := entry.gzipped.Load(); existing != nil {
		return existing
	}
	if entry.gzipUncacheable.Load() {
		return nil
	}
	entry.gzipMu.Lock()
	if existing := entry.gzipped.Load(); existing != nil {
		entry.gzipMu.Unlock()
		return existing
	}
	if entry.gzipUncacheable.Load() {
		entry.gzipMu.Unlock()
		return nil
	}
	gzBytes, ok := compressGzipOnce(entry.rawJSON)
	if !ok {
		entry.gzipUncacheable.Store(true)
		entry.gzipMu.Unlock()
		return nil
	}
	payload := &cachedGzipPayload{
		data:      gzBytes,
		lenHeader: contentLengthHeader(len(gzBytes)),
	}
	canStore := len(gzBytes) <= responseCacheMaxEntryBytes
	if canStore {
		entry.gzipped.Store(payload)
	} else {
		entry.gzipUncacheable.Store(true)
	}
	entry.gzipMu.Unlock()

	if canStore {
		shard := &c.shards[shardIdx]
		shard.mu.Lock()
		if cur, exists := shard.entries[key]; exists && cur == entry {
			delta := int64(len(gzBytes))
			entry.totalBytes += delta
			shard.totalBytes += delta
			if shard.totalBytes > responseCacheMaxBytesPerShard {
				var nowNano int64
				if _, dirtyMask := shard.evictLocked(0, false, true, key, &nowNano, c.now); dirtyMask != 0 {
					shard.publishBucketsLocked(dirtyMask, 0, 0, responseCacheKey{}, nil, &nowNano, c.now)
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
		c.shards[i].mu.Lock()
		sum += c.shards[i].totalBytes
		c.shards[i].mu.Unlock()
	}
	return sum
}

func compressGzipOnce(raw []byte) ([]byte, bool) {
	compBuf := borrowGzipBufFor(len(raw))
	gz := borrowCachedGzipWriter(compBuf)
	_, writeErr := gz.Write(raw)
	closeErr := gz.Close()
	releaseCachedGzipWriter(gz)
	if writeErr != nil || closeErr != nil || compBuf.Len() >= len(raw) {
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
	if req.URL != nil && isCompressionForbiddenPath(req.URL.Path) {
		return false
	}
	if _, ok := w.(*gzipResponseWriter); ok {
		return true
	}
	if len(req.Header["Accept-Encoding"]) == 0 {
		return false
	}
	if firstHeaderValue(req.Header, "Upgrade") != "" {
		return false
	}
	return acceptsGzip(req)
}

func writeUncachedJSONBytesWithETag(w http.ResponseWriter, req *http.Request, body []byte, etag string) {
	headers := w.Header()
	headers["Etag"] = []string{etag}[:1:1]
	headers["Cache-Control"] = headerCacheControlNoStore
	if !hasSecurityHeadersSet(w) {
		headers["X-Content-Type-Options"] = headerNoSniff
	}
	if req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], etag) {
		if len(body) >= gzipMinBytes {
			addVaryAcceptEncoding(headers)
		}
		w.WriteHeader(http.StatusNotModified)
		return
	}
	headers["Content-Type"] = headerContentTypeJSON
	if gzipWriter, ok := w.(*gzipResponseWriter); ok && gzipWriter.writeBufferedResponse(http.StatusOK, body) {
		return
	}
	if len(body) >= gzipMinBytes && shouldServeGzipped(w, req) && writeDirectGzipResponse(w, http.StatusOK, body) {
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
	if appendPayloadJSONLine(buf, payload) {
		return nil
	}
	if err := jsonv2.MarshalWrite(buf, payload, jsonWriteOptsV1); err != nil {
		return err
	}
	return buf.WriteByte('\n')
}

func (h *Handler) tryServeCachedJSONLocate(
	w http.ResponseWriter,
	req *http.Request,
	key responseCacheKey,
	ver responseCacheVersion,
	ttl time.Duration,
) (uint32, uint, uint64, bool) {
	shardIdx, bucketIdx, keyHash := responseCacheLocate(key)
	if h == nil || h.responseCache == nil {
		return shardIdx, bucketIdx, keyHash, false
	}
	var nowNano int64
	if ttl > 0 {
		nowNano = h.currentTime().UnixNano()
	}
	entry, hit := h.responseCache.getWithHash(shardIdx, bucketIdx, keyHash, key, ver, nowNano)
	if !hit {
		return shardIdx, bucketIdx, keyHash, false
	}
	notModified := req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], entry.etag)
	wantGzip := !notModified && len(entry.rawJSON) >= gzipMinBytes && shouldServeGzipped(w, req)
	h.writeCachedHTTPResponse(w, req, shardIdx, key, entry, notModified, wantGzip, nil)
	return shardIdx, bucketIdx, keyHash, true
}

func (h *Handler) tryServeCachedJSON(w http.ResponseWriter, req *http.Request, key responseCacheKey, ver responseCacheVersion) bool {
	var ttl time.Duration
	if key.route == cachedRouteSchoolHeatmap || key.route == cachedRouteSchoolMoodSummary {
		ttl = analyticsCacheTTL
	}
	_, _, _, hit := h.tryServeCachedJSONLocate(w, req, key, ver, ttl)
	return hit
}

func (h *Handler) serveCachedRoute(
	w http.ResponseWriter,
	req *http.Request,
	key responseCacheKey,
	initialVersion responseCacheVersion,
	cacheable bool,
	ttl time.Duration,
	fetch func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error),
) {
	var shardIdx uint32
	var bucketIdx uint
	var keyHash uint64
	if cacheable {
		var hit bool
		shardIdx, bucketIdx, keyHash, hit = h.tryServeCachedJSONLocate(w, req, key, initialVersion, ttl)
		if hit {
			return
		}
	}
	h.serveCachedRouteLocated(w, req, shardIdx, bucketIdx, keyHash, key, initialVersion, cacheable, ttl, fetch)
}

func (h *Handler) serveCachedRouteLocated(
	w http.ResponseWriter,
	req *http.Request,
	shardIdx uint32,
	bucketIdx uint,
	keyHash uint64,
	key responseCacheKey,
	initialVersion responseCacheVersion,
	cacheable bool,
	ttl time.Duration,
	fetch func(ctx context.Context, buf *bytes.Buffer) (responseCacheVersion, bool, error),
) {
	if !cacheable || h == nil || h.responseCache == nil {
		buf := borrowJSONBuffer()
		var ctx context.Context
		if req != nil {
			ctx = req.Context()
		} else {
			ctx = context.Background()
		}
		_, _, err := fetch(ctx, buf)
		if err != nil {
			releaseJSONBuffer(buf)
			h.writeStoreError(w, err)
			return
		}
		body := buf.Bytes()
		etag := computeWeakETag(body)
		writeUncachedJSONBytesWithETag(w, req, body, etag)
		releaseJSONBuffer(buf)
		return
	}

	var nowNano int64
	if ttl > 0 {
		nowNano = h.currentTime().UnixNano()
	}

	flight := &h.responseCache.flights[shardIdx]
	flightKey := responseFlightKey{key: key, ver: initialVersion}
	flight.mu.Lock()
	if flight.calls == nil {
		flight.calls = make(map[responseFlightKey]*responseFlightCall, 8)
	}
	if entry, hit := h.responseCache.getWithHash(shardIdx, bucketIdx, keyHash, key, initialVersion, nowNano); hit {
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

	call := &responseFlightCall{done: make(chan struct{})}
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

	buf := borrowJSONBuffer()
	postVer, postOK, err := fetch(leaderCtx, buf)
	if err != nil {
		call.result.err = err
		completed = true
		releaseJSONBuffer(buf)
		finishFlight()
		if req == nil || req.Context().Err() == nil {
			h.writeStoreError(w, err)
		}
		return
	}

	body := buf.Bytes()
	etag := computeWeakETag(body)
	if !postOK || postVer != initialVersion || len(body) > responseCacheMaxEntryBytes {
		var rawBody []byte
		if buf.Cap() > maxPooledJSONBufCap {
			rawBody = body
		} else {
			rawBody = make([]byte, len(body))
			copy(rawBody, body)
			releaseJSONBuffer(buf)
		}
		call.result.rawBody = rawBody
		call.result.etag = etag
		completed = true
		finishFlight()
		if req == nil || req.Context().Err() == nil {
			writeUncachedJSONBytesWithETag(w, req, rawBody, etag)
		}
		return
	}

	rawCopy := make([]byte, len(body))
	copy(rawCopy, body)
	releaseJSONBuffer(buf)

	var expiresAtNano int64
	if ttl > 0 && h != nil {
		nowNano = h.currentTime().UnixNano()
		expiresAtNano = nowNano + int64(ttl)
	}
	entry := &cachedHTTPResponse{
		version:       initialVersion,
		expiresAtNano: expiresAtNano,
		rawJSON:       rawCopy,
		rawLenHeader:  contentLengthHeader(len(rawCopy)),
		etag:          etag,
		etagHeader:    []string{etag}[:1:1],
		totalBytes:    int64(responseCacheEntryOverhead + len(rawCopy) + len(etag)),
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
			if len(gzBytes) <= responseCacheMaxEntryBytes {
				entry.gzipped.Store(preGzip)
				entry.totalBytes += int64(len(gzBytes))
			} else {
				entry.gzipUncacheable.Store(true)
			}
		} else {
			entry.gzipUncacheable.Store(true)
		}
	}

	h.responseCache.putAtWithHash(shardIdx, bucketIdx, keyHash, key, entry, nowNano)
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
	key responseCacheKey,
	initialVersion responseCacheVersion,
	postVer responseCacheVersion,
	postOK bool,
	payload any,
) {
	shardIdx, bucketIdx, keyHash := responseCacheLocate(key)
	h.writeAndCacheJSONLocated(w, req, shardIdx, bucketIdx, keyHash, key, initialVersion, postVer, postOK, payload)
}

func (h *Handler) writeAndCacheJSONLocated(
	w http.ResponseWriter,
	req *http.Request,
	shardIdx uint32,
	bucketIdx uint,
	keyHash uint64,
	key responseCacheKey,
	initialVersion responseCacheVersion,
	postVer responseCacheVersion,
	postOK bool,
	payload any,
) {
	if h != nil && h.responseCache != nil && postOK && postVer == initialVersion {
		if existing, hit := h.responseCache.getWithHash(shardIdx, bucketIdx, keyHash, key, initialVersion, 0); hit {
			notModified := req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], existing.etag)
			wantGzip := !notModified && len(existing.rawJSON) >= gzipMinBytes && shouldServeGzipped(w, req)
			h.writeCachedHTTPResponse(w, req, shardIdx, key, existing, notModified, wantGzip, nil)
			return
		}
	}

	buf := borrowJSONBuffer()
	if err := marshalJSONWithNewline(buf, payload); err != nil {
		releaseJSONBuffer(buf)
		writeInternalErrorJSON(w)
		return
	}
	body := buf.Bytes()
	etag := computeWeakETag(body)

	wantCache := h != nil && h.responseCache != nil && postOK && postVer == initialVersion && len(body) <= responseCacheMaxEntryBytes
	if !wantCache {
		writeUncachedJSONBytesWithETag(w, req, body, etag)
		releaseJSONBuffer(buf)
		return
	}

	if existing, hit := h.responseCache.getWithHash(shardIdx, bucketIdx, keyHash, key, initialVersion, 0); hit {
		releaseJSONBuffer(buf)
		notModified := req != nil && ifNoneMatchMatches(req.Header["If-None-Match"], existing.etag)
		wantGzip := !notModified && len(existing.rawJSON) >= gzipMinBytes && shouldServeGzipped(w, req)
		h.writeCachedHTTPResponse(w, req, shardIdx, key, existing, notModified, wantGzip, nil)
		return
	}

	rawCopy := make([]byte, len(body))
	copy(rawCopy, body)
	releaseJSONBuffer(buf)

	entry := &cachedHTTPResponse{
		version:      initialVersion,
		rawJSON:      rawCopy,
		rawLenHeader: contentLengthHeader(len(rawCopy)),
		etag:         etag,
		etagHeader:   []string{etag}[:1:1],
		totalBytes:   int64(responseCacheEntryOverhead + len(rawCopy) + len(etag)),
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
			if len(gzBytes) <= responseCacheMaxEntryBytes {
				entry.gzipped.Store(preGzip)
				entry.totalBytes += int64(len(gzBytes))
			} else {
				entry.gzipUncacheable.Store(true)
			}
		} else {
			entry.gzipUncacheable.Store(true)
		}
	}

	h.responseCache.putAtWithHash(shardIdx, bucketIdx, keyHash, key, entry, 0)
	h.writeCachedHTTPResponse(w, req, shardIdx, key, entry, notModified, wantGzip, preGzip)
}

func (h *Handler) writeCachedHTTPResponse(
	w http.ResponseWriter,
	req *http.Request,
	shardIdx uint32,
	key responseCacheKey,
	entry *cachedHTTPResponse,
	notModified bool,
	wantGzip bool,
	preGzip *cachedGzipPayload,
) {
	headers := w.Header()
	headers["Etag"] = entry.etagHeader
	headers["Cache-Control"] = headerCacheControlNoStore
	if !hasSecurityHeadersSet(w) {
		headers["X-Content-Type-Options"] = headerNoSniff
	}
	if notModified {
		if len(entry.rawJSON) >= gzipMinBytes {
			addVaryAcceptEncoding(headers)
		}
		w.WriteHeader(http.StatusNotModified)
		return
	}
	headers["Content-Type"] = headerContentTypeJSON
	if wantGzip {
		gzPayload := preGzip
		if gzPayload == nil {
			gzPayload = entry.gzipped.Load()
		}
		if gzPayload == nil && h != nil && h.responseCache != nil {
			gzPayload = h.responseCache.ensureGzipped(shardIdx, key, entry)
		}
		if gzPayload != nil {
			addVaryAcceptEncoding(headers)
			headers["Content-Encoding"] = headerContentEncodingGzip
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
