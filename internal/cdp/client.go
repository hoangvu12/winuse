package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/hoangvu12/winuse/internal/agent"
)

// DefaultTimeout bounds a call whose context has no deadline (use-browser's
// defaultTimeout, ub/cdp.go:34).
const DefaultTimeout = 15 * time.Second

// Client is a CDP JSON-RPC client over one Transport, with flattened
// sessions: a page or frame session is addressed by the sessionId on each
// message, all over the one browser-level connection. One reader goroutine
// matches responses to pending calls by id and routes events to their
// subscribers; calls are safe from any number of goroutines. When the
// connection ends, every pending and later call fails with ErrClosed.
type Client struct {
	t Transport
	// agents says the transport carries the requesting Agent's ID with each
	// command (AgentCarrier).
	agents bool

	writeMu sync.Mutex // one message on the wire at a time

	mu        sync.Mutex
	nextID    int64
	pending   map[int64]*pendingCall
	subs      map[*Subscription]struct{}
	listeners map[*listener]struct{}
	err       error // why the connection ended; nil while open

	done chan struct{}
}

type pendingCall struct {
	method    string
	sessionID string
	ch        chan callResult // buffered 1: the reader never blocks on it
}

type callResult struct {
	raw json.RawMessage
	err error
}

// Error is a CDP error response to a call.
type Error struct {
	Method  string
	Code    int
	Message string
	Data    string // the error's optional data field
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Method, e.Message) }

// Event is one CDP event: its method, the session it came from ("" for
// the browser-level connection) and its params.
type Event struct {
	Method    string
	SessionID string
	Params    json.RawMessage
}

// wireMessage is any message from the browser: a response (ID set) or an
// event (Method set).
type wireMessage struct {
	ID        *int64          `json:"id"`
	Method    string          `json:"method"`
	SessionID string          `json:"sessionId"`
	Params    json.RawMessage `json:"params"`
	Result    json.RawMessage `json:"result"`
	Error     *struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	} `json:"error"`
}

// NewClient starts a client over an open transport. The client owns the
// transport from here on: Close closes it.
func NewClient(t Transport) *Client {
	carrier, _ := t.(AgentCarrier)
	c := &Client{
		t:         t,
		agents:    carrier != nil && carrier.CarriesAgent(),
		pending:   map[int64]*pendingCall{},
		subs:      map[*Subscription]struct{}{},
		listeners: map[*listener]struct{}{},
		done:      make(chan struct{}),
	}
	go c.readLoop()
	return c
}

// Call sends a browser-level command (no session) and waits for its result.
func (c *Client) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	return c.CallSession(ctx, "", method, params)
}

// CallSession sends a command to a flattened session ("" is the browser)
// and waits for its result, ctx's end, or the connection's end. A context
// without a deadline gets DefaultTimeout.
func (c *Client) CallSession(ctx context.Context, sessionID, method string, params any) (json.RawMessage, error) {
	return c.Send(ctx, sessionID, method, params).Wait(ctx)
}

// Pending is a command Send put on the wire, its answer still to come.
type Pending struct {
	c      *Client
	id     int64
	method string
	ch     chan callResult // nil when sending failed (err)
	err    error
}

// Send puts a command on the wire now and returns at once; Wait collects
// its answer. A browser runs one session's commands in the order they
// arrive, so commands sent one after another from one goroutine run in that
// order, while their round trips overlap. ctx names the Agent the command
// is for; its deadline is Wait's.
func (c *Client) Send(ctx context.Context, sessionID, method string, params any) *Pending {
	if params == nil {
		params = struct{}{}
	}
	call := &pendingCall{method: method, sessionID: sessionID, ch: make(chan callResult, 1)}
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return &Pending{method: method, err: fmt.Errorf("%s: %w", method, err)}
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = call
	c.mu.Unlock()

	msg := map[string]any{"id": id, "method": method, "params": params}
	if sessionID != "" {
		msg["sessionId"] = sessionID
	}
	if c.agents {
		msg["agent"] = agent.FromContext(ctx).ID
	}
	data, err := json.Marshal(msg)
	if err != nil {
		c.forget(id)
		return &Pending{method: method, err: fmt.Errorf("%s: %w", method, err)}
	}
	c.writeMu.Lock()
	err = c.t.WriteText(data)
	c.writeMu.Unlock()
	if err != nil {
		c.forget(id)
		return &Pending{method: method, err: fmt.Errorf("%s: %w", method, err)}
	}
	return &Pending{c: c, id: id, method: method, ch: call.ch}
}

// Wait waits for the answer, ctx's end, or the connection's end. A context
// without a deadline gets DefaultTimeout. Wait once per Pending.
func (p *Pending) Wait(ctx context.Context) (json.RawMessage, error) {
	if p.err != nil {
		return nil, p.err
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}
	select {
	case r := <-p.ch:
		return r.raw, r.err
	case <-ctx.Done():
		p.c.forget(p.id)
		return nil, fmt.Errorf("%s: %w", p.method, ctx.Err())
	}
}

// forget drops a pending call whose caller gave up; a late response is
// then ignored.
func (c *Client) forget(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// Done is closed once the connection has ended.
func (c *Client) Done() <-chan struct{} { return c.done }

// Err reports why the connection ended (wrapping ErrClosed), or nil while
// it is open.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Alive reports whether the connection is still open.
func (c *Client) Alive() bool { return c.Err() == nil }

// Close ends the connection: pending calls fail with ErrClosed and every
// subscription's channel closes once its queued events are read.
func (c *Client) Close() error {
	c.shutdown(ErrClosed)
	err := c.t.Close()
	<-c.done
	return err
}

// readLoop is the one reader: it runs until the transport fails.
func (c *Client) readLoop() {
	defer close(c.done)
	for {
		data, err := c.t.ReadMessage(time.Time{})
		if err != nil {
			c.shutdown(fmt.Errorf("%w: %v", ErrClosed, err))
			return
		}
		var m wireMessage
		if json.Unmarshal(data, &m) != nil {
			continue // not CDP; ignore it like use-browser does
		}
		if m.ID != nil {
			c.resolve(*m.ID, &m)
			continue
		}
		if m.Method != "" {
			c.dispatch(Event{Method: m.Method, SessionID: m.SessionID, Params: m.Params})
		}
	}
}

// errorData is an error's data as text: a JSON string unquoted, anything
// else as sent.
func errorData(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

// resolve hands a response to its pending call.
func (c *Client) resolve(id int64, m *wireMessage) {
	c.mu.Lock()
	call := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if call == nil {
		return // the caller gave up
	}
	if m.Error != nil {
		call.ch <- callResult{err: &Error{Method: call.method, Code: m.Error.Code, Message: m.Error.Message, Data: errorData(m.Error.Data)}}
		return
	}
	call.ch <- callResult{raw: m.Result}
}

// dispatch queues an event on every matching subscription, then calls the
// matching listeners. A session the browser detached fails its pending
// calls at once instead of leaving them to time out.
func (c *Client) dispatch(ev Event) {
	for _, l := range c.queue(ev) {
		l.f(ev)
	}
}

// queue does dispatch's work under the lock and returns the listeners to
// call once it is released (a listener may Listen or stop).
func (c *Client) queue(ev Event) []*listener {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ev.Method == "Target.detachedFromTarget" {
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(ev.Params, &p) == nil && p.SessionID != "" {
			for id, call := range c.pending {
				if call.sessionID == p.SessionID {
					delete(c.pending, id)
					call.ch <- callResult{err: fmt.Errorf("%s: %w", call.method, ErrSessionDetached)}
				}
			}
		}
	}
	for s := range c.subs {
		if s.matches(ev) {
			s.push(ev)
		}
	}
	var ls []*listener
	for l := range c.listeners {
		if l.matches(ev) {
			ls = append(ls, l)
		}
	}
	return ls
}

// listener is one Listen: its filter and its function.
type listener struct {
	sessionID string
	method    string
	f         func(Event)
}

func (l *listener) matches(ev Event) bool {
	return ev.SessionID == l.sessionID && (l.method == "" || ev.Method == l.method)
}

// Listen calls f with every event of one session ("" for the browser-level
// connection) and one method ("" for every method of that session) until
// stop. Unlike a Subscription, f runs on the reader goroutine, in wire
// order: an event the browser sent before a command's answer has been
// through f by the time the command's Wait returns. So f must be quick, and
// must not call the Client or wait on anything that does; it may call stop.
// An event being dispatched while stop runs may still reach f once. On a
// closed client f is never called.
func (c *Client) Listen(sessionID, method string, f func(Event)) (stop func()) {
	l := &listener{sessionID: sessionID, method: method, f: f}
	c.mu.Lock()
	if c.err == nil {
		c.listeners[l] = struct{}{}
	}
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.listeners, l)
		c.mu.Unlock()
	}
}

// ErrSessionDetached fails the pending calls of a session the browser
// detached (the tab closed or navigated to another process).
var ErrSessionDetached = errors.New("the page session was detached")

// shutdown records why the connection ended, fails every pending call and
// ends every subscription. Only the first reason counts.
func (c *Client) shutdown(reason error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return
	}
	c.err = reason
	for id, call := range c.pending {
		delete(c.pending, id)
		call.ch <- callResult{err: fmt.Errorf("%s: %w", call.method, reason)}
	}
	for s := range c.subs {
		delete(c.subs, s)
		s.end()
	}
	clear(c.listeners)
}

// Subscribe starts receiving the events of one session ("" for the
// browser-level connection) and one method ("" for every method of that
// session). Events are queued without bound, so a slow reader never
// stalls the connection or loses a dialog; Close the subscription when
// done. On a closed client the subscription is already ended.
func (c *Client) Subscribe(sessionID, method string) *Subscription {
	s := &Subscription{
		c:         c,
		sessionID: sessionID,
		method:    method,
		notify:    make(chan struct{}, 1),
		stop:      make(chan struct{}),
		out:       make(chan Event),
	}
	go s.pump()
	c.mu.Lock()
	if c.err != nil {
		s.end()
	} else {
		c.subs[s] = struct{}{}
	}
	c.mu.Unlock()
	return s
}

// Subscription delivers one filter's events in arrival order.
type Subscription struct {
	c         *Client
	sessionID string
	method    string

	mu       sync.Mutex
	queue    []Event
	ended    bool // the client is gone: deliver what is queued, then close
	notify   chan struct{}
	stop     chan struct{}
	stopOnce sync.Once
	out      chan Event
}

// Events is the channel the subscription's events arrive on. It closes
// after Close, or once the connection ended and the queue is drained.
func (s *Subscription) Events() <-chan Event { return s.out }

// Close stops the subscription and discards anything still queued.
func (s *Subscription) Close() {
	s.c.mu.Lock()
	delete(s.c.subs, s)
	s.c.mu.Unlock()
	s.stopOnce.Do(func() { close(s.stop) })
}

func (s *Subscription) matches(ev Event) bool {
	return ev.SessionID == s.sessionID && (s.method == "" || ev.Method == s.method)
}

func (s *Subscription) push(ev Event) {
	s.mu.Lock()
	s.queue = append(s.queue, ev)
	s.mu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *Subscription) end() {
	s.mu.Lock()
	s.ended = true
	s.mu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// pump moves queued events to the output channel, one at a time.
func (s *Subscription) pump() {
	defer close(s.out)
	for {
		s.mu.Lock()
		if len(s.queue) == 0 {
			ended := s.ended
			s.mu.Unlock()
			if ended {
				return
			}
			select {
			case <-s.notify:
			case <-s.stop:
				return
			}
			continue
		}
		ev := s.queue[0]
		s.queue = s.queue[1:]
		s.mu.Unlock()
		select {
		case s.out <- ev:
		case <-s.stop:
			return
		}
	}
}
