package uia

import (
	"context"
	"sync"
	"time"

	"github.com/hoangvu12/winuse/internal/agent"
	"github.com/hoangvu12/winuse/internal/wstate"
)

// store keeps the live Elements behind each Window's latest Window State,
// one per Agent and Window (multi-agent ticket 03, ADR 0014 Decision 2):
// another Agent's read of a Window never changes what this Agent's
// Element Indexes mean. Requests that name no Agent share the default
// Agent's Window States, which is the single store winuse had before. It
// is client-level (not worker-level): live UIA elements belong to the
// process's MTA, so they stay valid when a wedged worker is replaced. All
// COM calls on them still go through Run, which guarantees a live worker.
//
// Replacements are generation-aware: every read takes a sequence number
// when it starts (beginRead) and may install its Elements only when it is
// newer than what is stored (install). A read whose job completes after a
// newer read stored its Elements (the wedged-worker case, where an
// abandoned job's provider call eventually returns late) releases its own
// Elements instead, so it can neither clobber the newer Window State the
// agent actually saw nor release that state's Elements under a running
// Action resolving an Element Index. Abandoned runs are refused outright
// (installRead, finding 5).
//
// Hand-outs are AddRef'd (element): a newer install releases only the
// stored reference, so an Element an Action is using cannot be freed
// under it; the Action releases its own reference on the worker thread
// when it is done (finding 4).
//
// Memory (ADR 0014, Consequences): an Agent other than the default one
// that has not used the store for idle loses its Window States, and the
// store holds at most maxStates Window States, dropping the least
// recently used. Both happen on install, which runs on a COM thread, so
// the dropped Elements are released there.
type store struct {
	discarded bool
	mu        sync.Mutex
	states    map[storeKey]*windowState
	lastUse   map[string]time.Time
	readSeq   uint64
	addRef    func(comPtr)
	release   func(comPtr)

	now       func() time.Time // the clock; injectable for tests
	idle      time.Duration    // an Agent idle this long loses its Window States; 0 never
	maxStates int              // the most Window States stored across Agents
}

// storeKey is one Agent's Window.
type storeKey struct {
	agent string
	hwnd  uint64
}

// defaultAgent is the store key of requests that name no Agent.
const defaultAgent = agent.DefaultID

// Store limits: an Agent idle this long loses its Window States (the
// helper's default idle period, after which a single-Agent helper exits
// anyway), and at most this many Window States are kept.
const (
	defaultAgentIdle = 5 * time.Minute
	defaultMaxStates = 256
)

// windowState is one Window's stored live Elements, the Window State
// they back (its Elements, the name:/id: reference space of ticket 11),
// and the read that produced them.
type windowState struct {
	seq      uint64
	elems    []comPtr
	elements []wstate.Element
	origins  map[int]any // the Page Elements' origins by Element Index (splice.go); nil for a UIA-only read
	used     time.Time   // the last time the Agent installed or used it

	// base is how many Elements the read itself stored; find and region
	// reads add theirs after it (add, desktop-parity 04).
	base int
	// added maps the RuntimeId of each added Element to its Element Index
	// (desktop-parity 17), so the same Element is never added twice.
	added map[string]int
	// partial says the read did not see the whole Window (WalkResult.
	// Partial, or a Page read cut by its caps): a name:/id: reference then
	// never takes its one match as unique (reliability council 03).
	partial bool
	// doubted holds the added Elements a partial fresh read found as a
	// reference's one match: the refusal named their indexes, and the cache
	// never answers that reference with them.
	doubted map[int]bool
	// acted says an Action has run on an Element of this Window State: it
	// may have moved others, so their bounds are no longer compared.
	acted bool
}

func newStore(addRef, release func(comPtr)) *store {
	return &store{
		states:    map[storeKey]*windowState{},
		lastUse:   map[string]time.Time{},
		addRef:    addRef,
		release:   release,
		now:       time.Now,
		idle:      defaultAgentIdle,
		maxStates: defaultMaxStates,
	}
}

// storeAgent is the store key of the Agent a request comes from.
func storeAgent(ctx context.Context) string {
	return agent.Key(ctx)
}

// SetAgentIdle sets how long an Agent may stay idle before the store
// drops its Window States (the helper passes its own idle period); 0
// keeps them for the helper's lifetime. The default Agent never loses
// them this way.
func (c *Client) SetAgentIdle(d time.Duration) {
	c.store.mu.Lock()
	c.store.idle = d
	c.store.mu.Unlock()
}

// touch marks the Agent and its state as used now. Callers hold s.mu.
func (s *store) touch(agent string, st *windowState) time.Time {
	now := s.now()
	s.lastUse[agent] = now
	if st != nil {
		st.used = now
	}
	return now
}

// beginRead allocates the sequence number of a tree read that is starting.
func (s *store) beginRead() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readSeq++
	return s.readSeq
}

// install stores elems (and the Window State elements they back) as the
// Agent's live Elements of hwnd when seq is newer than the stored read's,
// releasing the previous Elements. A superseded read (an abandoned
// worker's job completing after a newer read) has its elems released
// instead; the newer Window State is left untouched. Then the idle
// Agents' Window States and those past the cap are dropped. Callers run
// on a COM thread: the worker whose walk produced the Elements. partial
// says the read did not see the whole Window.
func (s *store) install(agent string, hwnd uint64, seq uint64, elems []comPtr, elements []wstate.Element, partial bool) {
	key := storeKey{agent, hwnd}
	s.mu.Lock()
	st := s.states[key]
	if s.discarded || st != nil && seq <= st.seq {
		s.mu.Unlock()
		for _, p := range elems {
			s.release(p)
		}
		return
	}
	var old []comPtr
	if st != nil {
		old = st.elems
	}
	if len(elems) == 0 {
		delete(s.states, key)
		s.touch(agent, nil)
	} else {
		st = &windowState{seq: seq, elems: elems, elements: elements, base: len(elements), partial: partial}
		s.states[key] = st
		s.touch(agent, st)
	}
	old = append(old, s.evict(key)...)
	s.mu.Unlock()
	for _, p := range old {
		s.release(p)
	}
}

// evict drops the Window States of the Agents idle past s.idle (never the
// default Agent's) and then the least recently used ones past
// s.maxStates, never keep's, and returns their Elements for release.
// Callers hold s.mu.
func (s *store) evict(keep storeKey) []comPtr {
	var dropped []comPtr
	drop := func(k storeKey) {
		dropped = append(dropped, s.states[k].elems...)
		delete(s.states, k)
	}
	if s.idle > 0 {
		cutoff := s.now().Add(-s.idle)
		for a, at := range s.lastUse {
			if a == defaultAgent || a == keep.agent || !at.Before(cutoff) {
				continue
			}
			for k := range s.states {
				if k.agent == a {
					drop(k)
				}
			}
			delete(s.lastUse, a)
		}
	}
	for s.maxStates > 0 && len(s.states) > s.maxStates {
		var oldest storeKey
		var oldestAt time.Time
		found := false
		for k, st := range s.states {
			if k == keep {
				continue
			}
			if !found || st.used.Before(oldestAt) {
				oldest, oldestAt, found = k, st.used, true
			}
		}
		if !found {
			break
		}
		drop(oldest)
	}
	return dropped
}

// lookupState is the Agent's stored state of hwnd, marked used; nil when
// the Agent has none. Callers hold s.mu.
func (s *store) lookupState(agent string, hwnd uint64) *windowState {
	st := s.states[storeKey{agent, hwnd}]
	s.touch(agent, st)
	return st
}

// element returns the live element for an Element Index of the Agent's
// latest Window State of hwnd, AddRef'd for the caller: a newer install
// releases the stored reference, and without a reference of its own the
// caller's Element could be freed while it still uses it. The caller
// releases it when done (on the worker thread, through the same store).
func (s *store) element(agent string, hwnd uint64, index int) (comPtr, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.lookupState(agent, hwnd)
	if st == nil || index < 0 || index >= len(st.elems) {
		return nil, false
	}
	el := st.elems[index]
	if el != nil {
		s.addRef(el)
	}
	return el, true
}

// elements returns every live element of the Agent's latest Window State
// of hwnd, each AddRef'd for the caller (nil entries stay nil), with the
// Window State Elements they back: the point hit-test's input (point.go,
// headless-max ticket 11). The caller releases each non-nil element.
func (s *store) elements(agent string, hwnd uint64) ([]comPtr, []wstate.Element, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.lookupState(agent, hwnd)
	if st == nil {
		return nil, nil, false
	}
	out := make([]comPtr, len(st.elems))
	for i, el := range st.elems {
		if el != nil {
			s.addRef(el)
			out[i] = el
		}
	}
	return out, st.elements, true
}

// state returns the Elements of the Agent's latest stored Window State of
// hwnd: the space name:/id: references resolve against (ticket 11). Pure
// metadata: no COM, no worker; the live Element behind a resolved Index
// is probed by the Action's own step.
func (s *store) state(agent string, hwnd uint64) ([]wstate.Element, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.lookupState(agent, hwnd)
	if st == nil {
		return nil, false
	}
	return st.elements, true
}

// has reports whether the Agent has a stored Window State of hwnd
// (distinguishing a Window with no state at all from an index beyond the
// stored one).
func (s *store) has(agent string, hwnd uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.states[storeKey{agent, hwnd}]
	return ok
}

// noState is the error for an Agent with no Window State of hwnd: plain
// ErrNoState, or a NotReadByAgentError (which matches ErrNoState too) when
// another Agent has read the Window (ADR 0014 Decision 2: each Agent
// reads a Window before it acts on it).
func (s *store) noState(agent string, hwnd uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.noStateLocked(agent, hwnd)
}

// noStateLocked is noState for callers that hold s.mu.
func (s *store) noStateLocked(agent string, hwnd uint64) error {
	for k := range s.states {
		if k.hwnd == hwnd && k.agent != agent {
			return &NotReadByAgentError{WindowID: hwnd}
		}
	}
	return errNoState(hwnd)
}

// add stores more live Elements of hwnd for the Agent after the ones its
// latest Window State holds (desktop-parity 04, option c: find, region
// reads and live reference resolution add Element Indexes, a full read
// replaces them all) and returns each one's Element Index. ids are their
// RuntimeIds (desktop-parity 17): an Element already added keeps its
// index, and the new handle to it is released instead of stored. An Agent
// with no Window State of hwnd gets one holding only these, numbered from
// 0, which its next full read replaces. The lists are copied, so a caller
// still reading the old ones (reference resolution) is not disturbed.
func (s *store) add(agent string, hwnd uint64, elems []comPtr, elements []wstate.Element, ids []string) []int {
	key := storeKey{agent, hwnd}
	s.mu.Lock()
	st := s.states[key]
	if st == nil {
		st = &windowState{}
		s.states[key] = st
	}
	if st.added == nil {
		st.added = map[string]int{}
	}
	n := len(st.elems)
	newElems := append(make([]comPtr, 0, n+len(elems)), st.elems...)
	newElements := append(make([]wstate.Element, 0, n+len(elements)), st.elements...)
	indexes := make([]int, len(elems))
	var dup []comPtr
	for i, p := range elems {
		id := ""
		if i < len(ids) {
			id = ids[i]
		}
		if at, ok := st.added[id]; ok && id != "" {
			indexes[i] = at
			dup = append(dup, p)
			continue
		}
		indexes[i] = len(newElems)
		if id != "" {
			st.added[id] = len(newElems)
		}
		newElems = append(newElems, p)
		newElements = append(newElements, elements[i])
	}
	st.elems, st.elements = newElems, newElements
	s.touch(agent, st)
	dropped := append(dup, s.evict(key)...)
	s.mu.Unlock()
	for _, p := range dropped {
		s.release(p)
	}
	return indexes
}

// refState returns what reference resolution reads of the Agent's latest
// Window State of hwnd: its Elements, how many of them its read stored
// (the rest were added by find, a region read or a fresh read), whether
// that read was partial, and the doubted added Elements (a copy).
func (s *store) refState(agent string, hwnd uint64) (cacheView, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.lookupState(agent, hwnd)
	if st == nil {
		return cacheView{}, false
	}
	cv := cacheView{els: st.elements, base: st.base, partial: st.partial, ok: true}
	for i := range st.doubted {
		if cv.doubted == nil {
			cv.doubted = map[int]bool{}
		}
		cv.doubted[i] = true
	}
	return cv, true
}

// doubt marks the Element at index of the Agent's Window State of hwnd as
// one a partial fresh read found as a reference's one match.
func (s *store) doubt(agent string, hwnd uint64, index int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.lookupState(agent, hwnd)
	if st == nil || index < 0 || index >= len(st.elements) {
		return
	}
	if st.doubted == nil {
		st.doubted = map[int]bool{}
	}
	st.doubted[index] = true
}

func (s *store) acted(agent string, hwnd uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.states[storeKey{agent, hwnd}]
	return st != nil && st.acted
}

func (s *store) markActed(agent string, hwnd uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.states[storeKey{agent, hwnd}]; st != nil {
		st.acted = true
	}
}

// releaseAll drops every stored Window of every Agent. Called on the
// worker thread.
func (s *store) releaseAll() {
	s.mu.Lock()
	all := s.states
	s.states = map[storeKey]*windowState{}
	s.lastUse = map[string]time.Time{}
	s.mu.Unlock()
	for _, st := range all {
		for _, p := range st.elems {
			s.release(p)
		}
	}
}
