package safety

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

const (
	minOOVFilterWords        = 32
	maxOOVFilterWords        = 512
	fnvOffset32       uint32 = 2166136261
	fnvPrime32        uint32 = 16777619
)

type MatchPayload struct {
	Kind    uint8
	Subkind uint8
	Weight  uint8
	Length  uint8
}

type vocabSlot struct {
	key64    uint64
	hashLen  uint32
	tokenID  uint16
	rootNext uint16
}

type compactEdge struct {
	tokenID uint16
	next    uint16
}

type acState struct {
	fail       uint16
	dictLink   uint16
	edgeOff    uint16
	inlineNext uint16
	outOff     uint16
	edgeCount  uint16
	outCount   uint16
	edgeHint   uint16
}

type TokenAutomaton struct {
	rootOOVFilter []uint64
	oovFilter     []uint64
	oovMask       uint32
	vocabMask     uint32
	maxPatLen     int
	vocabArena    string
	vocabTable    []vocabSlot
	states        []acState
	edges         []compactEdge
	outputs       []MatchPayload
}

func finalizeAutomatonHash(hash uint32) uint32 {
	hash ^= hash >> 16
	hash *= 0x85ebca6b
	hash ^= hash >> 13
	if hash == 0 {
		return 1
	}
	return hash
}

func packTokenKey64(token string) uint64 {
	switch len(token) {
	case 1:
		return uint64(token[0])
	case 2:
		return uint64(token[0]) | uint64(token[1])<<8
	case 3:
		return uint64(token[0]) | uint64(token[1])<<8 | uint64(token[2])<<16
	case 4:
		return uint64(token[0]) | uint64(token[1])<<8 | uint64(token[2])<<16 | uint64(token[3])<<24
	case 5:
		return uint64(token[0]) | uint64(token[1])<<8 | uint64(token[2])<<16 | uint64(token[3])<<24 | uint64(token[4])<<32
	case 6:
		return uint64(token[0]) | uint64(token[1])<<8 | uint64(token[2])<<16 | uint64(token[3])<<24 | uint64(token[4])<<32 | uint64(token[5])<<40
	case 7:
		return uint64(token[0]) | uint64(token[1])<<8 | uint64(token[2])<<16 | uint64(token[3])<<24 | uint64(token[4])<<32 | uint64(token[5])<<40 | uint64(token[6])<<48
	case 8:
		return uint64(token[0]) | uint64(token[1])<<8 | uint64(token[2])<<16 | uint64(token[3])<<24 | uint64(token[4])<<32 | uint64(token[5])<<40 | uint64(token[6])<<48 | uint64(token[7])<<56
	default:
		return 0
	}
}

func hashWord64(key64 uint64, tokenLen int) uint32 {
	mixed := key64 ^ (uint64(tokenLen) * 0x9e3779b97f4a7c15)
	mixed ^= mixed >> 30
	mixed *= 0xbf58476d1ce4e5b9
	mixed ^= mixed >> 27
	hash32 := uint32(mixed ^ (mixed >> 32))
	if hash32 == 0 {
		return 1
	}
	return hash32
}

func hashAndKeyToken(token string) (uint32, uint64) {
	tokenLen := len(token)
	if tokenLen <= 8 {
		key64 := packTokenKey64(token)
		return hashWord64(key64, tokenLen), key64
	}
	hash := fnvOffset32
	for idx := 0; idx < tokenLen; idx++ {
		hash ^= uint32(token[idx])
		hash *= fnvPrime32
	}
	return finalizeAutomatonHash(hash), 0
}

func hashAutomatonToken(token string) uint32 {
	tokenLen := len(token)
	if tokenLen <= 8 {
		return hashWord64(packTokenKey64(token), tokenLen)
	}
	hash := fnvOffset32
	for idx := 0; idx < tokenLen; idx++ {
		hash ^= uint32(token[idx])
		hash *= fnvPrime32
	}
	return finalizeAutomatonHash(hash)
}

func oovFilterWordAndMask(hash, oovMask uint32) (uint32, uint64) {
	wordIdx := (hash >> 18) & oovMask
	mask := (uint64(1) << (hash & 63)) | (uint64(1) << ((hash >> 6) & 63)) | (uint64(1) << ((hash >> 12) & 63))
	return wordIdx, mask
}

func (automaton *TokenAutomaton) lookupVocabSlotKey64(hash uint32, key64 uint64) (uint16, uint16) {
	vocabMask := automaton.vocabMask
	vocabTable := automaton.vocabTable
	_ = vocabTable[vocabMask]
	for idx := hash & vocabMask; ; idx = (idx + 1) & vocabMask {
		slot := vocabTable[idx]
		if slot.tokenID == 0 {
			return 0, 0
		}
		if slot.key64 == key64 && uint8(slot.hashLen) <= 8 {
			return slot.tokenID, slot.rootNext
		}
	}
}

func (automaton *TokenAutomaton) lookupVocabSlot(token string, hash uint32, key64 uint64) (uint16, uint16) {
	tokenLen := len(token)
	if tokenLen == 0 || tokenLen > math.MaxUint8 {
		return 0, 0
	}
	vocabMask := automaton.vocabMask
	vocabTable := automaton.vocabTable
	_ = vocabTable[vocabMask]
	if tokenLen <= 8 {
		wantLen := uint8(tokenLen)
		for idx := hash & vocabMask; ; idx = (idx + 1) & vocabMask {
			slot := vocabTable[idx]
			if slot.tokenID == 0 {
				return 0, 0
			}
			if uint8(slot.hashLen) == wantLen && slot.key64 == key64 {
				return slot.tokenID, slot.rootNext
			}
		}
	}
	wantHashLen := (hash &^ 0xff) | uint32(tokenLen)
	arena := automaton.vocabArena
	for idx := hash & vocabMask; ; idx = (idx + 1) & vocabMask {
		slot := vocabTable[idx]
		if slot.tokenID == 0 {
			return 0, 0
		}
		if slot.hashLen == wantHashLen {
			start := int(slot.key64)
			if arena[start:start+tokenLen] == token {
				return slot.tokenID, slot.rootNext
			}
		}
	}
}

func lookupCompactEdgeBinary(edges []compactEdge, off, count, tokenID uint16) (uint16, bool) {
	lo := int(off)
	hi := lo + int(count)
	for lo < hi {
		mid := lo + (hi-lo)>>1
		midID := edges[mid].tokenID
		if midID == tokenID {
			return edges[mid].next, true
		}
		if midID < tokenID {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return 0, false
}

type builderState struct {
	transitions map[uint16]uint16
	outputs     []MatchPayload
}

type AutomatonBuilder struct {
	states    []builderState
	vocabMap  map[string]uint16
	vocabList []string
	maxPatLen int
}

func NewAutomatonBuilder() *AutomatonBuilder {
	return &AutomatonBuilder{
		states: []builderState{
			{transitions: make(map[uint16]uint16, 64)},
		},
		vocabMap:  make(map[string]uint16, 128),
		vocabList: make([]string, 0, 128),
	}
}

func (builder *AutomatonBuilder) internToken(token string) uint16 {
	if tokenID, ok := builder.vocabMap[token]; ok {
		return tokenID
	}
	if len(builder.vocabList) >= math.MaxUint16 {
		panic("safety: automaton vocabulary exceeds uint16 limit")
	}
	if len(token) > math.MaxUint8 {
		panic("safety: automaton token exceeds uint8 limit")
	}
	tokenID := uint16(len(builder.vocabList) + 1)
	builder.vocabList = append(builder.vocabList, token)
	builder.vocabMap[token] = tokenID
	return tokenID
}

func (builder *AutomatonBuilder) Add(pattern string, kind, subkind, weight uint8) {
	words := strings.Fields(pattern)
	if len(words) == 0 || len(words) > 255 {
		return
	}

	state := uint16(0)
	for _, word := range words {
		tokenID := builder.internToken(word)
		if builder.states[state].transitions == nil {
			builder.states[state].transitions = make(map[uint16]uint16, 2)
		}
		nextState, exists := builder.states[state].transitions[tokenID]
		if !exists {
			if len(builder.states) >= math.MaxUint16 {
				panic("safety: automaton states exceed uint16 limit")
			}
			nextState = uint16(len(builder.states))
			builder.states = append(builder.states, builderState{})
			builder.states[state].transitions[tokenID] = nextState
		}
		state = nextState
	}

	if len(words) > builder.maxPatLen {
		builder.maxPatLen = len(words)
	}
	payload := MatchPayload{
		Kind:    kind,
		Subkind: subkind,
		Weight:  weight,
		Length:  uint8(len(words)),
	}
	for idx, existing := range builder.states[state].outputs {
		if existing.Kind == payload.Kind && existing.Subkind == payload.Subkind {
			if payload.Weight > existing.Weight {
				builder.states[state].outputs[idx] = payload
			}
			return
		}
	}
	builder.states[state].outputs = append(builder.states[state].outputs, payload)
}

func (builder *AutomatonBuilder) Build() *TokenAutomaton {
	if len(builder.vocabList) == 0 {
		return &TokenAutomaton{}
	}

	numStates := len(builder.states)
	if numStates > math.MaxUint16 {
		panic("safety: automaton states exceed uint16 limit")
	}
	fails := make([]uint16, numStates)
	dictLinks := make([]uint16, numStates)
	queue := make([]uint16, 0, numStates)

	rootEdges := make([]compactEdge, 0, len(builder.states[0].transitions))
	for tokenID, nextState := range builder.states[0].transitions {
		rootEdges = append(rootEdges, compactEdge{tokenID: tokenID, next: nextState})
	}
	slices.SortFunc(rootEdges, func(left, right compactEdge) int {
		return cmp.Compare(left.tokenID, right.tokenID)
	})

	rootNext := make([]uint16, len(builder.vocabList)+1)
	for _, edge := range rootEdges {
		rootNext[edge.tokenID] = edge.next
		fails[edge.next] = 0
		dictLinks[edge.next] = 0
		queue = append(queue, edge.next)
	}

	var sortedEdges []compactEdge
	for head := 0; head < len(queue); head++ {
		curr := queue[head]
		transitions := builder.states[curr].transitions
		if len(transitions) == 0 {
			continue
		}
		sortedEdges = sortedEdges[:0]
		for tokenID, nextState := range transitions {
			sortedEdges = append(sortedEdges, compactEdge{tokenID: tokenID, next: nextState})
		}
		slices.SortFunc(sortedEdges, func(left, right compactEdge) int {
			return cmp.Compare(left.tokenID, right.tokenID)
		})
		for _, edge := range sortedEdges {
			tokenID := edge.tokenID
			nextState := edge.next
			failState := fails[curr]
			for failState != 0 {
				if _, ok := builder.states[failState].transitions[tokenID]; ok {
					break
				}
				failState = fails[failState]
			}
			if failState == 0 {
				fails[nextState] = rootNext[tokenID]
			} else {
				fails[nextState] = builder.states[failState].transitions[tokenID]
			}

			resolvedFail := fails[nextState]
			if len(builder.states[resolvedFail].outputs) > 0 {
				dictLinks[nextState] = resolvedFail
			} else {
				dictLinks[nextState] = dictLinks[resolvedFail]
			}
			queue = append(queue, nextState)
		}
	}

	for idx := 1; idx < numStates; idx++ {
		f := fails[idx]
		for f != 0 && len(builder.states[f].transitions) == 0 {
			f = fails[f]
		}
		fails[idx] = f
	}

	totalEdges := 0
	totalOutputs := 0
	for idx := 1; idx < numStates; idx++ {
		transCount := len(builder.states[idx].transitions)
		if transCount > 1 {
			totalEdges += transCount
		}
		totalOutputs += len(builder.states[idx].outputs)
	}
	if totalEdges > math.MaxUint16 {
		panic("safety: automaton edges exceed uint16 limit")
	}
	if totalOutputs > math.MaxUint16 {
		panic("safety: automaton outputs exceed uint16 limit")
	}

	states := make([]acState, numStates)
	edges := make([]compactEdge, 0, totalEdges)
	outputs := make([]MatchPayload, 0, totalOutputs)

	for idx := 1; idx < numStates; idx++ {
		compiledState := acState{
			fail:     fails[idx],
			dictLink: dictLinks[idx],
		}
		transitions := builder.states[idx].transitions
		if len(transitions) == 1 {
			for tokenID, nextState := range transitions {
				compiledState.edgeOff = tokenID
				compiledState.inlineNext = nextState
				compiledState.edgeCount = 1
			}
		} else if len(transitions) > 1 {
			edgeStart := uint16(len(edges))
			for tokenID, nextState := range transitions {
				edges = append(edges, compactEdge{tokenID: tokenID, next: nextState})
			}
			slices.SortFunc(edges[edgeStart:], func(left, right compactEdge) int {
				return cmp.Compare(left.tokenID, right.tokenID)
			})
			compiledState.edgeOff = edgeStart
			compiledState.edgeCount = uint16(len(transitions))
		}
		stateOutputs := builder.states[idx].outputs
		if len(stateOutputs) > 0 {
			compiledState.outOff = uint16(len(outputs))
			compiledState.outCount = uint16(len(stateOutputs))
			outputs = append(outputs, stateOutputs...)
		}
		states[idx] = compiledState
	}

	tokenHashes := make([]uint32, len(builder.vocabList)+1)
	for idx, token := range builder.vocabList {
		tokenHashes[idx+1] = hashAutomatonToken(token)
	}

	for idx := 1; idx < numStates; idx++ {
		st := &states[idx]
		if st.edgeCount == 1 && st.fail == 0 {
			st.edgeHint = uint16(tokenHashes[st.edgeOff])
		} else if st.edgeCount > 0 || st.fail != 0 {
			var hintMask uint16
			for s := uint16(idx); s != 0; s = states[s].fail {
				cur := states[s]
				if cur.edgeCount == 1 {
					hintMask |= uint16(1) << (tokenHashes[cur.edgeOff] & 15)
				} else if cur.edgeCount > 1 {
					endEdge := int(cur.edgeOff) + int(cur.edgeCount)
					for edgeIdx := int(cur.edgeOff); edgeIdx < endEdge; edgeIdx++ {
						hintMask |= uint16(1) << (tokenHashes[edges[edgeIdx].tokenID] & 15)
					}
				}
			}
			st.edgeHint = hintMask
		}
	}

	arenaLen := 0
	for _, token := range builder.vocabList {
		if len(token) > 8 {
			arenaLen += len(token)
		}
	}
	if arenaLen > math.MaxUint16 {
		panic("safety: automaton vocabulary arena exceeds uint16 limit")
	}

	var arenaBuilder strings.Builder
	arenaBuilder.Grow(arenaLen)

	tableSize := 16
	for tableSize < len(builder.vocabList)*2 {
		tableSize <<= 1
	}
	vocabMask := uint32(tableSize - 1)
	vocabTable := make([]vocabSlot, tableSize)

	oovWords := minOOVFilterWords
	for oovWords < maxOOVFilterWords && oovWords*64 < len(builder.vocabList)*10 {
		oovWords <<= 1
	}
	oovMask := uint32(oovWords - 1)
	filterBuf := make([]uint64, oovWords*2)
	rootOOVFilter := filterBuf[:oovWords:oovWords]
	oovFilter := filterBuf[oovWords : oovWords*2 : oovWords*2]

	for idx, token := range builder.vocabList {
		tokenID := uint16(idx + 1)
		tokenLen := len(token)
		var key64 uint64
		if tokenLen <= 8 {
			key64 = packTokenKey64(token)
		} else {
			key64 = uint64(arenaBuilder.Len())
			arenaBuilder.WriteString(token)
		}
		hash := tokenHashes[tokenID]
		wordIdx, bitMask := oovFilterWordAndMask(hash, oovMask)
		oovFilter[wordIdx] |= bitMask
		if rootNext[tokenID] != 0 {
			rootOOVFilter[wordIdx] |= bitMask
		}
		slotIdx := hash & vocabMask
		for vocabTable[slotIdx].tokenID != 0 {
			slotIdx = (slotIdx + 1) & vocabMask
		}
		vocabTable[slotIdx] = vocabSlot{
			key64:    key64,
			hashLen:  (hash &^ 0xff) | uint32(tokenLen),
			tokenID:  tokenID,
			rootNext: rootNext[tokenID],
		}
	}

	return &TokenAutomaton{
		rootOOVFilter: rootOOVFilter,
		oovFilter:     oovFilter,
		oovMask:       oovMask,
		vocabArena:    arenaBuilder.String(),
		vocabTable:    vocabTable,
		vocabMask:     vocabMask,
		maxPatLen:     builder.maxPatLen,
		states:        states,
		edges:         edges,
		outputs:       outputs,
	}
}

func (automaton *TokenAutomaton) HasToken(token string) bool {
	if automaton == nil || len(automaton.vocabTable) == 0 {
		return false
	}
	hash, key64 := hashAndKeyToken(token)
	return automaton.HasTokenHashedKey(token, hash, key64)
}

func (automaton *TokenAutomaton) HasTokenHashed(token string, hash uint32) bool {
	if automaton == nil || len(automaton.vocabTable) == 0 || hash == 0 {
		return false
	}
	var key64 uint64
	if len(token) <= 8 {
		key64 = packTokenKey64(token)
	}
	return automaton.HasTokenHashedKey(token, hash, key64)
}

func (automaton *TokenAutomaton) HasTokenHashedKey(token string, hash uint32, key64 uint64) bool {
	if automaton == nil || len(automaton.vocabTable) == 0 || hash == 0 {
		return false
	}
	wordIdx, mask := oovFilterWordAndMask(hash, automaton.oovMask)
	if automaton.oovFilter[wordIdx]&mask != mask {
		return false
	}
	var tokenID uint16
	if key64 != 0 {
		tokenID, _ = automaton.lookupVocabSlotKey64(hash, key64)
	} else {
		tokenID, _ = automaton.lookupVocabSlot(token, hash, 0)
	}
	return tokenID != 0
}

func (automaton *TokenAutomaton) stepNonRoot(state, tokenID, rootNextState uint16) uint16 {
	states := automaton.states
	edges := automaton.edges
	for state != 0 {
		currState := states[state]
		edgeCount := currState.edgeCount
		if edgeCount == 1 {
			if currState.edgeOff == tokenID {
				return currState.inlineNext
			}
			state = currState.fail
			continue
		}
		if edgeCount <= 8 {
			endEdge := int(currState.edgeOff) + int(edgeCount)
			for edgeIdx := int(currState.edgeOff); edgeIdx < endEdge; edgeIdx++ {
				if edges[edgeIdx].tokenID == tokenID {
					return edges[edgeIdx].next
				}
			}
			state = currState.fail
			continue
		}
		if nextState, ok := lookupCompactEdgeBinary(edges, currState.edgeOff, edgeCount, tokenID); ok {
			return nextState
		}
		state = currState.fail
	}
	return rootNextState
}

func (automaton *TokenAutomaton) emitStateOutputs(currState acState, idx int, visit func(startPos, endPos int, payload MatchPayload) bool) bool {
	states := automaton.states
	outputs := automaton.outputs
	if currState.outCount > 0 {
		end := int(currState.outOff) + int(currState.outCount)
		for outIdx := int(currState.outOff); outIdx < end; outIdx++ {
			output := outputs[outIdx]
			if !visit(idx-int(output.Length)+1, idx, output) {
				return false
			}
		}
	}
	for link := currState.dictLink; link != 0; link = states[link].dictLink {
		linkState := states[link]
		end := int(linkState.outOff) + int(linkState.outCount)
		for outIdx := int(linkState.outOff); outIdx < end; outIdx++ {
			output := outputs[outIdx]
			if !visit(idx-int(output.Length)+1, idx, output) {
				return false
			}
		}
	}
	return true
}

func (automaton *TokenAutomaton) Scan(tokens []string, visit func(startPos, endPos int, payload MatchPayload) bool) {
	if automaton == nil || len(tokens) == 0 || len(automaton.vocabTable) == 0 {
		return
	}

	states := automaton.states
	rootOOVFilter := automaton.rootOOVFilter
	oovFilter := automaton.oovFilter
	oovMask := automaton.oovMask
	_ = rootOOVFilter[oovMask]
	_ = oovFilter[oovMask]
	state := uint16(0)

	for idx, token := range tokens {
		hash, key64 := hashAndKeyToken(token)
		wordIdx, mask := oovFilterWordAndMask(hash, oovMask)
		if state == 0 {
			if rootOOVFilter[wordIdx]&mask != mask {
				continue
			}
			if key64 != 0 {
				_, state = automaton.lookupVocabSlotKey64(hash, key64)
			} else {
				_, state = automaton.lookupVocabSlot(token, hash, 0)
			}
			if state == 0 {
				continue
			}
		} else {
			prevState := states[state]
			singleNoFail := prevState.edgeCount == 1 && prevState.fail == 0
			var hintMatch bool
			if singleNoFail {
				hintMatch = uint16(hash) == prevState.edgeHint
			} else {
				hintMatch = (prevState.edgeHint & (uint16(1) << (hash & 15))) != 0
			}
			if !hintMatch {
				if rootOOVFilter[wordIdx]&mask != mask {
					state = 0
					continue
				}
				if key64 != 0 {
					_, state = automaton.lookupVocabSlotKey64(hash, key64)
				} else {
					_, state = automaton.lookupVocabSlot(token, hash, 0)
				}
				if state == 0 {
					continue
				}
			} else {
				if oovFilter[wordIdx]&mask != mask {
					state = 0
					continue
				}
				var tokenID, rootNextState uint16
				if key64 != 0 {
					tokenID, rootNextState = automaton.lookupVocabSlotKey64(hash, key64)
				} else {
					tokenID, rootNextState = automaton.lookupVocabSlot(token, hash, 0)
				}
				if tokenID == 0 {
					state = 0
					continue
				}
				if singleNoFail {
					if tokenID == prevState.edgeOff {
						state = prevState.inlineNext
					} else {
						state = rootNextState
					}
				} else {
					state = automaton.stepNonRoot(state, tokenID, rootNextState)
				}
				if state == 0 {
					continue
				}
			}
		}

		currState := states[state]
		if currState.outCount|currState.dictLink != 0 {
			if !automaton.emitStateOutputs(currState, idx, visit) {
				return
			}
		}
		if currState.edgeCount == 0 {
			state = currState.fail
		}
	}
}

func (automaton *TokenAutomaton) ScanHashed(tokens []string, hashes []uint32, visit func(startPos, endPos int, payload MatchPayload) bool) {
	if automaton == nil || len(tokens) == 0 || len(automaton.vocabTable) == 0 {
		return
	}
	if len(hashes) < len(tokens) {
		automaton.Scan(tokens, visit)
		return
	}

	hashes = hashes[:len(tokens)]
	_ = tokens[len(hashes)-1]
	states := automaton.states
	rootOOVFilter := automaton.rootOOVFilter
	oovFilter := automaton.oovFilter
	oovMask := automaton.oovMask
	_ = rootOOVFilter[oovMask]
	_ = oovFilter[oovMask]
	state := uint16(0)

	for idx, hash := range hashes {
		if hash == 0 {
			state = 0
			continue
		}
		wordIdx, mask := oovFilterWordAndMask(hash, oovMask)
		if state == 0 {
			if rootOOVFilter[wordIdx]&mask != mask {
				continue
			}
			token := tokens[idx]
			if len(token) <= 8 && len(token) > 0 {
				_, state = automaton.lookupVocabSlotKey64(hash, packTokenKey64(token))
			} else {
				_, state = automaton.lookupVocabSlot(token, hash, 0)
			}
			if state == 0 {
				continue
			}
		} else {
			prevState := states[state]
			singleNoFail := prevState.edgeCount == 1 && prevState.fail == 0
			var hintMatch bool
			if singleNoFail {
				hintMatch = uint16(hash) == prevState.edgeHint
			} else {
				hintMatch = (prevState.edgeHint & (uint16(1) << (hash & 15))) != 0
			}
			if !hintMatch {
				if rootOOVFilter[wordIdx]&mask != mask {
					state = 0
					continue
				}
				token := tokens[idx]
				if len(token) <= 8 && len(token) > 0 {
					_, state = automaton.lookupVocabSlotKey64(hash, packTokenKey64(token))
				} else {
					_, state = automaton.lookupVocabSlot(token, hash, 0)
				}
				if state == 0 {
					continue
				}
			} else {
				if oovFilter[wordIdx]&mask != mask {
					state = 0
					continue
				}
				token := tokens[idx]
				var tokenID, rootNextState uint16
				if len(token) <= 8 && len(token) > 0 {
					tokenID, rootNextState = automaton.lookupVocabSlotKey64(hash, packTokenKey64(token))
				} else {
					tokenID, rootNextState = automaton.lookupVocabSlot(token, hash, 0)
				}
				if tokenID == 0 {
					state = 0
					continue
				}
				if singleNoFail {
					if tokenID == prevState.edgeOff {
						state = prevState.inlineNext
					} else {
						state = rootNextState
					}
				} else {
					state = automaton.stepNonRoot(state, tokenID, rootNextState)
				}
				if state == 0 {
					continue
				}
			}
		}

		currState := states[state]
		if currState.outCount|currState.dictLink != 0 {
			if !automaton.emitStateOutputs(currState, idx, visit) {
				return
			}
		}
		if currState.edgeCount == 0 {
			state = currState.fail
		}
	}
}

func (automaton *TokenAutomaton) ScanHashedKeys(tokens []string, hashes []uint32, keys []uint64, visit func(startPos, endPos int, payload MatchPayload) bool) {
	if automaton == nil || len(tokens) == 0 || len(automaton.vocabTable) == 0 {
		return
	}
	if len(hashes) < len(tokens) || len(keys) < len(tokens) {
		automaton.ScanHashed(tokens, hashes, visit)
		return
	}

	hashes = hashes[:len(tokens)]
	keys = keys[:len(tokens)]
	_ = tokens[len(hashes)-1]
	states := automaton.states
	rootOOVFilter := automaton.rootOOVFilter
	oovFilter := automaton.oovFilter
	oovMask := automaton.oovMask
	_ = rootOOVFilter[oovMask]
	_ = oovFilter[oovMask]
	state := uint16(0)

	for idx, hash := range hashes {
		if hash == 0 {
			state = 0
			continue
		}
		wordIdx, mask := oovFilterWordAndMask(hash, oovMask)
		if state == 0 {
			if rootOOVFilter[wordIdx]&mask != mask {
				continue
			}
			if key := keys[idx]; key != 0 {
				_, state = automaton.lookupVocabSlotKey64(hash, key)
			} else {
				_, state = automaton.lookupVocabSlot(tokens[idx], hash, 0)
			}
			if state == 0 {
				continue
			}
		} else {
			prevState := states[state]
			singleNoFail := prevState.edgeCount == 1 && prevState.fail == 0
			var hintMatch bool
			if singleNoFail {
				hintMatch = uint16(hash) == prevState.edgeHint
			} else {
				hintMatch = (prevState.edgeHint & (uint16(1) << (hash & 15))) != 0
			}
			if !hintMatch {
				if rootOOVFilter[wordIdx]&mask != mask {
					state = 0
					continue
				}
				if key := keys[idx]; key != 0 {
					_, state = automaton.lookupVocabSlotKey64(hash, key)
				} else {
					_, state = automaton.lookupVocabSlot(tokens[idx], hash, 0)
				}
				if state == 0 {
					continue
				}
			} else {
				if oovFilter[wordIdx]&mask != mask {
					state = 0
					continue
				}
				var tokenID, rootNextState uint16
				if key := keys[idx]; key != 0 {
					tokenID, rootNextState = automaton.lookupVocabSlotKey64(hash, key)
				} else {
					tokenID, rootNextState = automaton.lookupVocabSlot(tokens[idx], hash, 0)
				}
				if tokenID == 0 {
					state = 0
					continue
				}
				if singleNoFail {
					if tokenID == prevState.edgeOff {
						state = prevState.inlineNext
					} else {
						state = rootNextState
					}
				} else {
					state = automaton.stepNonRoot(state, tokenID, rootNextState)
				}
				if state == 0 {
					continue
				}
			}
		}

		currState := states[state]
		if currState.outCount|currState.dictLink != 0 {
			if !automaton.emitStateOutputs(currState, idx, visit) {
				return
			}
		}
		if currState.edgeCount == 0 {
			state = currState.fail
		}
	}
}

func (automaton *TokenAutomaton) HasAnyMatchHashedKeys(tokens []string, hashes []uint32, keys []uint64) bool {
	if automaton == nil || len(tokens) == 0 || len(automaton.vocabTable) == 0 {
		return false
	}
	n := min(len(tokens), min(len(hashes), len(keys)))
	hashes = hashes[:n]
	keys = keys[:n]
	_ = tokens[n-1]
	states := automaton.states
	rootOOVFilter := automaton.rootOOVFilter
	oovFilter := automaton.oovFilter
	oovMask := automaton.oovMask
	_ = rootOOVFilter[oovMask]
	_ = oovFilter[oovMask]
	state := uint16(0)

	for idx, hash := range hashes {
		if hash == 0 {
			state = 0
			continue
		}
		wordIdx, mask := oovFilterWordAndMask(hash, oovMask)
		if state == 0 {
			if rootOOVFilter[wordIdx]&mask != mask {
				continue
			}
			if key := keys[idx]; key != 0 {
				_, state = automaton.lookupVocabSlotKey64(hash, key)
			} else {
				_, state = automaton.lookupVocabSlot(tokens[idx], hash, 0)
			}
			if state == 0 {
				continue
			}
		} else {
			prevState := states[state]
			singleNoFail := prevState.edgeCount == 1 && prevState.fail == 0
			var hintMatch bool
			if singleNoFail {
				hintMatch = uint16(hash) == prevState.edgeHint
			} else {
				hintMatch = (prevState.edgeHint & (uint16(1) << (hash & 15))) != 0
			}
			if !hintMatch {
				if rootOOVFilter[wordIdx]&mask != mask {
					state = 0
					continue
				}
				if key := keys[idx]; key != 0 {
					_, state = automaton.lookupVocabSlotKey64(hash, key)
				} else {
					_, state = automaton.lookupVocabSlot(tokens[idx], hash, 0)
				}
				if state == 0 {
					continue
				}
			} else {
				if oovFilter[wordIdx]&mask != mask {
					state = 0
					continue
				}
				var tokenID, rootNextState uint16
				if key := keys[idx]; key != 0 {
					tokenID, rootNextState = automaton.lookupVocabSlotKey64(hash, key)
				} else {
					tokenID, rootNextState = automaton.lookupVocabSlot(tokens[idx], hash, 0)
				}
				if tokenID == 0 {
					state = 0
					continue
				}
				if singleNoFail {
					if tokenID == prevState.edgeOff {
						state = prevState.inlineNext
					} else {
						state = rootNextState
					}
				} else {
					state = automaton.stepNonRoot(state, tokenID, rootNextState)
				}
				if state == 0 {
					continue
				}
			}
		}

		currState := states[state]
		if currState.outCount|currState.dictLink != 0 {
			return true
		}
		if currState.edgeCount == 0 {
			state = currState.fail
		}
	}
	return false
}
