// Package hook provides named, test-only interleaving points for the storage
// engine.
//
// The engine declares a single Hooks value and calls Do at chosen points, for
// example:
//
//	var Hooks hook.Hooks
//	...
//	Hooks.Do("snapshot.register")
//
// When nothing is registered for a name, Do returns immediately after one
// atomic load and takes no lock and no channel. Tests register callbacks with
// At (one occurrence) or Every (every occurrence), wait for the engine to
// arrive with WaitEntered, and let it continue with Release.
//
// This package does not know about snapshots, commits or page reclamation; it
// only named points. See docs/FAULT.md for the suggested point names and how
// they map to docs/DESIGN.md section 4.4.
package hook

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
)

// State is the lifecycle state of a Registration.
type State int

const (
	// StatePending means the registration has not been entered yet.
	StatePending State = iota
	// StateEntered means an occurrence is currently inside the callback or
	// waiting to be released.
	StateEntered
	// StateDone means an occurrence has passed the hook point and returned to
	// the engine. A recurring registration can move back to StateEntered if a
	// later occurrence arrives.
	StateDone
)

func (s State) String() string {
	switch s {
	case StatePending:
		return "pending"
	case StateEntered:
		return "entered"
	case StateDone:
		return "done"
	default:
		return fmt.Sprintf("State(%d)", int(s))
	}
}

// Registration is a handle for one registered callback. It is created by
// Hooks.At or Hooks.Every and is safe for concurrent use by the test and the
// engine goroutines.
//
// A one-shot registration (At) fires at most once. A recurring registration
// (Every) fires on every Do call for its point until Remove or Reset, and may
// have several occurrences blocked at once if several engine goroutines reach
// the point concurrently; each Release unblocks one of them.
type Registration struct {
	p      *Point
	repeat bool

	mu      sync.Mutex
	cond    *sync.Cond // signalled when a release token is added or the gate closes
	on      func()
	hasOn   bool
	active  bool // still queued at its point
	closed  bool // ReleaseAll was called
	tokens  int  // release tokens not yet consumed by an occurrence
	entries int
	dones   int
	state   State

	entered chan struct{} // closed on first entry
	done    chan struct{} // closed when the first occurrence passes
}

// On attaches fn as the callback for this registration. It must be called
// before the registration is first entered; calling it later panics, as does
// passing nil.
//
// The callback runs on the engine goroutine that called Do and is expected to
// block until the test has set up the next step, or to perform the test's
// action inline. Do does not call the callback again for the same occurrence.
// The callback must not panic.
func (r *Registration) On(fn func()) *Registration {
	if fn == nil {
		panic("hook: On called with nil func")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries > 0 {
		panic("hook: On called after the registration was already entered")
	}
	r.on = fn
	r.hasOn = true
	return r
}

// Release allows one occurrence at this hook point to continue. For a one-shot
// registration this unblocks the (single) occurrence. For a recurring
// registration each Release unblocks one pending or next-arriving occurrence.
// Release can be called before the engine arrives and is idempotent for a
// one-shot registration; ReleaseAll is the way to let every future occurrence
// through without further calls.
func (r *Registration) Release() {
	r.mu.Lock()
	r.tokens++
	r.cond.Signal()
	r.mu.Unlock()
}

// ReleaseAll closes the gate permanently: the current occurrence, if any, and
// every future occurrence of this registration pass without blocking. Release
// tokens already issued remain harmless.
func (r *Registration) ReleaseAll() {
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		r.cond.Broadcast()
	}
	r.mu.Unlock()
}

// Remove removes the registration from its point so future Do calls do not use
// it. A one-shot registration that has already fired is already removed. A
// currently blocked occurrence is not released by Remove; call Release or
// ReleaseAll for that. After a recurring registration is removed, no new Do
// call fires it.
func (r *Registration) Remove() {
	h := r.p.h
	h.mu.Lock()
	defer h.mu.Unlock()
	r.mu.Lock()
	active := r.active
	r.active = false
	r.mu.Unlock()
	if !active {
		return
	}
	p := r.p
	for i, reg := range p.regs {
		if reg == r {
			p.regs = append(p.regs[:i], p.regs[i+1:]...)
			break
		}
	}
	h.armed.Add(-1)
}

// WaitEntered blocks until the engine goroutine has reached the hook point and
// invoked the callback (if any), then returns nil. If ctx ends first it returns
// an error wrapping ctx.Err(). Callers should pass a context with a timeout in
// tests so that a scheduling bug fails rather than hangs.
func (r *Registration) WaitEntered(ctx context.Context) error {
	if ctx == nil {
		panic("hook: WaitEntered called with nil context")
	}
	select {
	case <-r.entered:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("hook: waiting to enter point %q: %w", r.p.name, ctx.Err())
	}
}

// WaitDone blocks until the engine goroutine has passed the hook point (after
// Release) for the first occurrence, then returns nil. If ctx ends first it
// returns an error wrapping ctx.Err().
func (r *Registration) WaitDone(ctx context.Context) error {
	if ctx == nil {
		panic("hook: WaitDone called with nil context")
	}
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("hook: waiting for point %q to finish: %w", r.p.name, ctx.Err())
	}
}

// State reports the current lifecycle state.
func (r *Registration) State() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// Point is one named hook point.
type Point struct {
	h    *Hooks
	name string
	regs []*Registration
}

// Hooks is a collection of named hook points. The zero value is ready for use.
// The recommended pattern is one package-level value in the engine:
//
//	var Hooks hook.Hooks
//
// Hooks is safe for concurrent use. With nothing registered, Do performs one
// atomic load and returns; it does not allocate, lock or communicate.
type Hooks struct {
	mu    sync.Mutex
	pts   map[string]*Point
	armed atomic.Int32
}

// At registers a one-shot callback for the named point. Exactly one future Do
// call at that point will use this registration. A point may have several
// registrations; they are used in registration order, each by a different Do
// call.
func (h *Hooks) At(name string) *Registration {
	return h.register(name, false)
}

// Every registers a recurring callback for the named point. It is used by
// every Do call at that point until Remove or Reset. A recurring registration
// claims all Do calls from the moment it is the earliest active registration
// for the point; later registrations for the same point wait behind it. To hold
// one occurrence and let the rest through, either put one-shot registrations
// before it or release each occurrence with Release.
func (h *Hooks) Every(name string) *Registration {
	return h.register(name, true)
}

func (h *Hooks) register(name string, repeat bool) *Registration {
	if name == "" {
		panic("hook: empty point name")
	}
	r := &Registration{
		repeat:  repeat,
		active:  true,
		entered: make(chan struct{}),
		done:    make(chan struct{}),
	}
	r.cond = sync.NewCond(&r.mu)
	h.mu.Lock()
	if h.pts == nil {
		h.pts = make(map[string]*Point)
	}
	p := h.pts[name]
	if p == nil {
		p = &Point{h: h, name: name}
		h.pts[name] = p
	}
	r.p = p
	p.regs = append(p.regs, r)
	h.armed.Add(1)
	h.mu.Unlock()
	return r
}

// Do is called by engine code at a named interleaving point.
//
// Semantics:
//   - With no registration for name, Do returns immediately: one atomic load,
//     no lock, no channel, no callback.
//   - Otherwise the earliest still-active registration for name is chosen.
//     A one-shot registration is removed before it fires; a recurring one
//     stays queued. If no registration remains for name, Do returns.
//   - The chosen registration's callback, if any, runs on the calling (engine)
//     goroutine. After the callback returns, Do blocks until the occurrence is
//     released (Release, or ReleaseAll). ReleaseAll or a pre-issued Release
//     lets it pass without blocking. Then Do returns to the engine.
//   - The registration's first entry and first completion are observable with
//     WaitEntered and WaitDone.
//
// Do must not be called while holding an engine mutex that other hook
// participants need; see docs/FAULT.md for the recommended placement.
func (h *Hooks) Do(name string) {
	if h.armed.Load() == 0 {
		return
	}
	h.mu.Lock()
	p := h.pts[name]
	if p == nil || len(p.regs) == 0 {
		h.mu.Unlock()
		return
	}
	r := p.regs[0]
	if !r.repeat {
		p.regs = p.regs[1:]
		h.armed.Add(-1)
		r.mu.Lock()
		r.active = false
		r.mu.Unlock()
	}
	h.mu.Unlock()
	r.enter()
}

// Registered reports whether the point currently has any registration. It is
// intended for tests and diagnostics; engine code should only call Do.
func (h *Hooks) Registered(name string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.pts[name]
	return p != nil && len(p.regs) > 0
}

// Reset removes all registrations. It must not be called while an occurrence
// is blocked, because that occurrence would never be released; use it in test
// cleanup after all engine goroutines have passed their points.
func (h *Hooks) Reset() {
	h.mu.Lock()
	for _, p := range h.pts {
		for _, r := range p.regs {
			r.mu.Lock()
			r.active = false
			r.mu.Unlock()
		}
	}
	h.pts = nil
	h.armed.Store(0)
	h.mu.Unlock()
}

// enter runs one occurrence of the registration.
func (r *Registration) enter() {
	r.mu.Lock()
	r.state = StateEntered
	r.entries++
	first := r.entries == 1
	fn, hasOn := r.on, r.hasOn
	r.mu.Unlock()

	if first {
		close(r.entered)
	}
	if hasOn {
		fn()
	}

	r.mu.Lock()
	for r.tokens == 0 && !r.closed {
		r.cond.Wait()
	}
	if r.tokens > 0 {
		r.tokens--
	}
	r.dones++
	r.state = StateDone
	if r.dones == 1 {
		close(r.done)
	}
	r.mu.Unlock()
}
