// Package fault provides deterministic, sequence-numbered fault injection for
// the file I/O path used by the storage engine.
//
// A Plan is an immutable list of Rules. Wrap a page file (anything satisfying
// File, such as *os.File or the engine's own file type) with a Plan and use the
// returned Wrapper in place of the file:
//
//	plan := fault.MustNewPlan(
//		fault.Rule{Op: fault.OpWriteAt, Nth: 2, Phase: fault.PhaseBefore, Kind: fault.KindTornWrite, Bytes: 100},
//		fault.Rule{Op: fault.OpSync, Nth: 1, Phase: fault.PhaseBefore, Kind: fault.KindFail, Err: syscall.ENOSPC},
//	)
//	w := fault.Wrap(rawFile, plan)
//	_, _ = w.WriteAt(page, 4096) // torn write: 100 bytes persisted, error returned
//
// Faults are located by "the Nth call of this operation kind" and never use
// randomness, clocks or sleeps. Each rule fires at most once. Errors returned
// by the Wrapper wrap sentinel errors (ErrWrite, ErrSync, ErrTornWrite,
// ErrCrashed) and/or the configured error, so errors.Is works; in particular
// syscall.ENOSPC can be matched with errors.Is(err, syscall.ENOSPC).
//
// The package is test infrastructure. Production engine code should define its
// own narrow file interface and receive either *os.File or (in tests) a
// *fault.Wrapper; the engine itself does not need to import this package.
package fault

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"syscall"
)

// Op identifies a file operation kind. Each kind has its own call counter, and
// a rule's Nth refers to the Nth call of the rule's Op.
type Op string

const (
	OpReadAt   Op = "read_at"
	OpWriteAt  Op = "write_at"
	OpSync     Op = "sync"
	OpTruncate Op = "truncate"
	OpClose    Op = "close"
)

func (o Op) valid() bool {
	switch o {
	case OpReadAt, OpWriteAt, OpSync, OpTruncate, OpClose:
		return true
	}
	return false
}

func (o Op) index() int {
	switch o {
	case OpReadAt:
		return 0
	case OpWriteAt:
		return 1
	case OpSync:
		return 2
	case OpTruncate:
		return 3
	case OpClose:
		return 4
	}
	return -1
}

// Phase says when a fault is applied relative to the underlying operation.
type Phase int

const (
	// PhaseBefore applies the fault instead of the underlying operation: no
	// underlying call is made. For WriteAt this is where short and torn
	// writes live (they perform a prefix write and then report an error).
	PhaseBefore Phase = iota
	// PhaseAfter performs the underlying operation completely and normally,
	// then reports the fault error. It models "the bytes or the sync actually
	// took effect, but the caller was told the operation failed" - the
	// uncertain-outcome case described in docs/DESIGN.md section 4.3.
	// ShortWrite and TornWrite are not valid with PhaseAfter.
	PhaseAfter
)

func (p Phase) String() string {
	switch p {
	case PhaseBefore:
		return "before"
	case PhaseAfter:
		return "after"
	default:
		return fmt.Sprintf("Phase(%d)", int(p))
	}
}

// Kind is the injected fault.
type Kind int

const (
	// KindFail returns an error without (PhaseBefore) or after (PhaseAfter)
	// performing the operation. The error is Rule.Err when set, otherwise
	// ErrWrite for WriteAt, ErrSync for Sync and ErrIO for the other
	// operations. Use Err: syscall.ENOSPC to inject a full disk.
	KindFail Kind = iota + 1
	// KindShortWrite is only valid on WriteAt with PhaseBefore. It writes the
	// first Rule.Bytes bytes of the buffer through the underlying WriteAt and
	// then returns (Bytes, io.ErrShortWrite). Bytes must satisfy
	// 0 <= Bytes < len(p).
	KindShortWrite
	// KindTornWrite is only valid on WriteAt with PhaseBefore. It writes the
	// first Rule.Bytes bytes of the buffer through the underlying WriteAt and
	// then returns (Bytes, error) where the error wraps ErrTornWrite (and
	// syscall.EIO). Bytes must satisfy 1 <= Bytes < len(p).
	KindTornWrite
	// KindCrash stops the Wrapper: the triggering operation returns
	// ErrCrashed (before or after performing the operation, according to
	// Phase), and every later operation on the Wrapper returns ErrCrashed
	// without touching the underlying file or advancing counters. It simulates
	// an in-process stop only; it does not simulate a kernel crash, killed
	// process or power loss.
	KindCrash
)

func (k Kind) String() string {
	switch k {
	case KindFail:
		return "fail"
	case KindShortWrite:
		return "short_write"
	case KindTornWrite:
		return "torn_write"
	case KindCrash:
		return "crash"
	default:
		return fmt.Sprintf("Kind(%d)", int(k))
	}
}

// Sentinel errors. Returned errors wrap these (and, where noted, syscall
// errors), so compare with errors.Is rather than ==.
var (
	// ErrWrite is the default error for a failed WriteAt. It wraps syscall.EIO.
	ErrWrite = fmt.Errorf("fault: write failed: %w", syscall.EIO)
	// ErrSync is the default error for a failed Sync. It wraps syscall.EIO.
	ErrSync = fmt.Errorf("fault: sync failed: %w", syscall.EIO)
	// ErrIO is the default error for failed ReadAt, Truncate and Close. It
	// wraps syscall.EIO.
	ErrIO = fmt.Errorf("fault: I/O failed: %w", syscall.EIO)
	// ErrTornWrite is returned by a torn write. It wraps syscall.EIO.
	ErrTornWrite = fmt.Errorf("fault: torn write: %w", syscall.EIO)
	// ErrCrashed is returned once a KindCrash rule has fired.
	ErrCrashed = errors.New("fault: simulated crash")
	// ErrPlan is wrapped by errors that indicate the plan is invalid or a
	// rule cannot be applied to the actual operation (for example a short
	// write whose Bytes is not smaller than the buffer).
	ErrPlan = errors.New("fault: invalid plan or rule")
)

// Error is the error returned by an injected failure. It wraps the underlying
// sentinel/configured error; use errors.Is.
type Error struct {
	Op    Op
	Phase Phase
	Kind  Kind
	Nth   int // matching call number that triggered the rule; 0 after a crash
	Off   int64
	Err   error
}

func (e *Error) Error() string {
	op := string(e.Op)
	if e.Op == OpReadAt || e.Op == OpWriteAt {
		op = fmt.Sprintf("%s(offset=%d)", e.Op, e.Off)
	}
	if e.Kind == KindCrash && e.Nth == 0 {
		return fmt.Sprintf("fault: simulated crash at %s: %v", op, e.Err)
	}
	return fmt.Sprintf("fault: %s #%d %s kind=%s: %v", op, e.Nth, e.Phase, e.Kind, e.Err)
}

// Unwrap returns the wrapped error.
func (e *Error) Unwrap() error { return e.Err }

// Rule describes one injected fault.
//
// Matching: for each Op the Wrapper counts calls starting at 1. A rule matches
// only the call whose count equals Nth. The rule fires at most once; calls
// after the Nth one are not affected by that rule. Rules are normally written
// with Phase unset (zero value), which is PhaseBefore.
//
// At most one rule may target the same (Op, Nth) pair; NewPlan rejects
// duplicates so the outcome is always unambiguous.
type Rule struct {
	Op    Op    // operation kind to match; required
	Nth   int   // 1-based call number among calls of Op; required, >= 1
	Phase Phase // when to apply the fault; zero value is PhaseBefore
	Kind  Kind  // fault to inject; required
	// Bytes is the number of prefix bytes persisted by KindShortWrite and
	// KindTornWrite. It is ignored (and must be 0) for other kinds.
	Bytes int
	// Err overrides the error of KindFail. If nil, ErrWrite/ErrSync/ErrIO is
	// used according to Op. It must be nil for other kinds.
	Err error
}

func validateRule(r Rule) error {
	if !r.Op.valid() {
		return fmt.Errorf("unknown operation %q", r.Op)
	}
	if r.Nth < 1 {
		return fmt.Errorf("Nth must be >= 1, got %d", r.Nth)
	}
	if r.Phase != PhaseBefore && r.Phase != PhaseAfter {
		return fmt.Errorf("unknown phase %d", int(r.Phase))
	}
	switch r.Kind {
	case KindFail:
		if r.Bytes != 0 {
			return fmt.Errorf("Bytes must be 0 for %s, got %d", r.Kind, r.Bytes)
		}
	case KindShortWrite, KindTornWrite:
		if r.Op != OpWriteAt {
			return fmt.Errorf("%s is only valid for %s, not %s", r.Kind, OpWriteAt, r.Op)
		}
		if r.Phase != PhaseBefore {
			return fmt.Errorf("%s is only valid with %s", r.Kind, PhaseBefore)
		}
		if r.Err != nil {
			return fmt.Errorf("Err must be nil for %s", r.Kind)
		}
		if r.Kind == KindTornWrite && r.Bytes < 1 {
			return fmt.Errorf("Bytes must be >= 1 for %s, got %d", r.Kind, r.Bytes)
		}
		if r.Bytes < 0 {
			return fmt.Errorf("Bytes must be >= 0, got %d", r.Bytes)
		}
	case KindCrash:
		if r.Bytes != 0 {
			return fmt.Errorf("Bytes must be 0 for %s, got %d", r.Kind, r.Bytes)
		}
		if r.Err != nil {
			return fmt.Errorf("Err must be nil for %s", r.Kind)
		}
	default:
		return fmt.Errorf("unknown kind %d", int(r.Kind))
	}
	return nil
}

// Plan is an immutable set of fault rules. A Plan may be shared by several
// Wrappers (for example one per reopened file handle); each Wrapper keeps its
// own call counters and crash state. Build a Plan with NewPlan or MustNewPlan.
type Plan struct {
	rules []Rule
}

// NewPlan validates and copies rules. It returns an error wrapping ErrPlan if
// any rule is invalid or two rules target the same (Op, Nth). A plan with no
// rules is valid and behaves as a transparent wrapper.
func NewPlan(rules ...Rule) (*Plan, error) {
	type key struct {
		op  Op
		nth int
	}
	seen := make(map[key]bool, len(rules))
	out := make([]Rule, len(rules))
	for i, r := range rules {
		if err := validateRule(r); err != nil {
			return nil, fmt.Errorf("%w: rule %d: %v", ErrPlan, i, err)
		}
		k := key{r.Op, r.Nth}
		if seen[k] {
			return nil, fmt.Errorf("%w: rule %d: duplicate rule for %s #%d", ErrPlan, i, r.Op, r.Nth)
		}
		seen[k] = true
		out[i] = r
	}
	return &Plan{rules: out}, nil
}

// MustNewPlan is NewPlan that panics on error. Use it in tests where the rules
// are static.
func MustNewPlan(rules ...Rule) *Plan {
	p, err := NewPlan(rules...)
	if err != nil {
		panic(err)
	}
	return p
}

// Rules returns a copy of the plan's rules in the order given to NewPlan.
func (p *Plan) Rules() []Rule {
	if p == nil {
		return nil
	}
	return append([]Rule(nil), p.rules...)
}

// Len reports the number of rules in the plan.
func (p *Plan) Len() int {
	if p == nil {
		return 0
	}
	return len(p.rules)
}

// ruleFor returns the rule targeting exactly (op, nth), or nil. It does not
// mutate the plan, so a Plan is safe for concurrent use.
func (p *Plan) ruleFor(op Op, nth int) *Rule {
	if p == nil {
		return nil
	}
	for i := range p.rules {
		if p.rules[i].Op == op && p.rules[i].Nth == nth {
			return &p.rules[i]
		}
	}
	return nil
}

// File is the minimal file interface understood by Wrapper. *os.File
// implements it, and so do engine page-file types with these five methods.
type File interface {
	ReadAt(p []byte, off int64) (int, error)
	WriteAt(p []byte, off int64) (int, error)
	Sync() error
	Truncate(size int64) error
	Close() error
}

// Wrapper wraps a File and injects the faults of a Plan.
//
// Operations are serialized by an internal mutex: the call count observed by a
// call is the count at the moment it acquires the mutex, and the underlying
// I/O for that call happens under the same mutex. For sequential calls the
// "Nth call" is therefore exactly deterministic; for concurrent callers it is
// the Nth call to acquire the wrapper, and no particular goroutine is promised
// to be the one that receives a fault.
//
// A Wrapper must not be copied after first use, and every method must be called
// on the same Wrapper that wrapped the file.
type Wrapper struct {
	mu      sync.Mutex
	file    File
	plan    *Plan
	counts  [5]int
	crashed bool
}

// Wrap wraps file with plan. A nil plan is treated as an empty plan. Wrap
// panics if file is nil.
func Wrap(file File, plan *Plan) *Wrapper {
	if file == nil {
		panic("fault: Wrap with nil file")
	}
	return &Wrapper{file: file, plan: plan}
}

// Calls reports how many times op reached the wrapper (including calls that
// were failed or partially executed by a rule). After a KindCrash rule fires,
// later calls return ErrCrashed without advancing counters.
func (w *Wrapper) Calls(op Op) int {
	i := op.index()
	if i < 0 {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.counts[i]
}

// Crashed reports whether a KindCrash rule has fired.
func (w *Wrapper) Crashed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.crashed
}

// ReadAt implements File. A PhaseBefore fault returns (0, err) without reading;
// a PhaseAfter fault returns the bytes read and the injected error; after a
// crash it returns ErrCrashed.
func (w *Wrapper) ReadAt(p []byte, off int64) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.crashed {
		return 0, crashErr(OpReadAt, off)
	}
	w.counts[OpReadAt.index()]++
	r := w.plan.ruleFor(OpReadAt, w.counts[OpReadAt.index()])
	if r != nil && r.Phase == PhaseBefore {
		switch r.Kind {
		case KindFail:
			return 0, failErr(r, OpReadAt, off)
		case KindCrash:
			w.crashed = true
			return 0, ruleCrashErr(r, OpReadAt, off)
		default:
			return 0, planErr(r, OpReadAt, off, "%s is not applicable to %s", r.Kind, OpReadAt)
		}
	}
	n, err := w.file.ReadAt(p, off)
	if r != nil {
		switch r.Kind {
		case KindFail:
			return n, failErr(r, OpReadAt, off)
		case KindCrash:
			w.crashed = true
			return n, ruleCrashErr(r, OpReadAt, off)
		default:
			return n, planErr(r, OpReadAt, off, "%s is not applicable to %s", r.Kind, OpReadAt)
		}
	}
	return n, err
}

// WriteAt implements File.
//
// KindShortWrite/KindTornWrite (PhaseBefore only) write the first Bytes bytes
// through the underlying WriteAt and return (Bytes, error). For PhaseAfter a
// successful underlying write is allowed to complete and then the injected
// error is returned together with the underlying n; any underlying error is
// replaced by the injected error. After a crash it returns ErrCrashed.
func (w *Wrapper) WriteAt(p []byte, off int64) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.crashed {
		return 0, crashErr(OpWriteAt, off)
	}
	w.counts[OpWriteAt.index()]++
	r := w.plan.ruleFor(OpWriteAt, w.counts[OpWriteAt.index()])
	if r != nil && r.Phase == PhaseBefore {
		switch r.Kind {
		case KindFail:
			return 0, failErr(r, OpWriteAt, off)
		case KindShortWrite, KindTornWrite:
			if r.Bytes < 0 || r.Bytes >= len(p) {
				return 0, planErr(r, OpWriteAt, off, "%s Bytes=%d must satisfy 0 <= Bytes < len(p)=%d", r.Kind, r.Bytes, len(p))
			}
			// Only a prefix reaches the file. Any error from that prefix
			// write is not surfaced separately: the injected error is the
			// deterministic outcome the test asked for, and n reports how
			// many bytes the prefix write actually wrote.
			n, _ := w.file.WriteAt(p[:r.Bytes], off)
			base := error(io.ErrShortWrite)
			if r.Kind == KindTornWrite {
				base = ErrTornWrite
			}
			return n, &Error{Op: OpWriteAt, Phase: r.Phase, Kind: r.Kind, Nth: r.Nth, Off: off, Err: base}
		case KindCrash:
			w.crashed = true
			return 0, ruleCrashErr(r, OpWriteAt, off)
		default:
			return 0, planErr(r, OpWriteAt, off, "%s is not applicable to %s", r.Kind, OpWriteAt)
		}
	}
	n, err := w.file.WriteAt(p, off)
	if r != nil {
		switch r.Kind {
		case KindFail:
			return n, failErr(r, OpWriteAt, off)
		case KindCrash:
			w.crashed = true
			return n, ruleCrashErr(r, OpWriteAt, off)
		default:
			return n, planErr(r, OpWriteAt, off, "%s is not applicable with %s", r.Kind, PhaseAfter)
		}
	}
	return n, err
}

// Sync implements File.
//
// A PhaseBefore fault skips the underlying Sync. A PhaseAfter fault performs
// the underlying Sync and then returns the injected error. After a crash it
// returns ErrCrashed.
func (w *Wrapper) Sync() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.crashed {
		return crashErr(OpSync, 0)
	}
	w.counts[OpSync.index()]++
	r := w.plan.ruleFor(OpSync, w.counts[OpSync.index()])
	if r != nil && r.Phase == PhaseBefore {
		switch r.Kind {
		case KindFail:
			return failErr(r, OpSync, 0)
		case KindCrash:
			w.crashed = true
			return ruleCrashErr(r, OpSync, 0)
		default:
			return planErr(r, OpSync, 0, "%s is not applicable to %s", r.Kind, OpSync)
		}
	}
	err := w.file.Sync()
	if r != nil {
		switch r.Kind {
		case KindFail:
			return failErr(r, OpSync, 0)
		case KindCrash:
			w.crashed = true
			return ruleCrashErr(r, OpSync, 0)
		default:
			return planErr(r, OpSync, 0, "%s is not applicable with %s", r.Kind, PhaseAfter)
		}
	}
	return err
}

// Truncate implements File. A PhaseBefore fault skips the underlying Truncate;
// a PhaseAfter fault performs it and then returns the injected error.
func (w *Wrapper) Truncate(size int64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.crashed {
		return crashErr(OpTruncate, 0)
	}
	w.counts[OpTruncate.index()]++
	r := w.plan.ruleFor(OpTruncate, w.counts[OpTruncate.index()])
	if r != nil && r.Phase == PhaseBefore {
		switch r.Kind {
		case KindFail:
			return failErr(r, OpTruncate, 0)
		case KindCrash:
			w.crashed = true
			return ruleCrashErr(r, OpTruncate, 0)
		default:
			return planErr(r, OpTruncate, 0, "%s is not applicable to %s", r.Kind, OpTruncate)
		}
	}
	err := w.file.Truncate(size)
	if r != nil {
		switch r.Kind {
		case KindFail:
			return failErr(r, OpTruncate, 0)
		case KindCrash:
			w.crashed = true
			return ruleCrashErr(r, OpTruncate, 0)
		default:
			return planErr(r, OpTruncate, 0, "%s is not applicable with %s", r.Kind, PhaseAfter)
		}
	}
	return err
}

// Close implements File. A PhaseBefore fault leaves the underlying file open; a
// PhaseAfter fault closes it and then returns the injected error.
func (w *Wrapper) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.crashed {
		return crashErr(OpClose, 0)
	}
	w.counts[OpClose.index()]++
	r := w.plan.ruleFor(OpClose, w.counts[OpClose.index()])
	if r != nil && r.Phase == PhaseBefore {
		switch r.Kind {
		case KindFail:
			return failErr(r, OpClose, 0)
		case KindCrash:
			w.crashed = true
			return ruleCrashErr(r, OpClose, 0)
		default:
			return planErr(r, OpClose, 0, "%s is not applicable to %s", r.Kind, OpClose)
		}
	}
	err := w.file.Close()
	if r != nil {
		switch r.Kind {
		case KindFail:
			return failErr(r, OpClose, 0)
		case KindCrash:
			w.crashed = true
			return ruleCrashErr(r, OpClose, 0)
		default:
			return planErr(r, OpClose, 0, "%s is not applicable with %s", r.Kind, PhaseAfter)
		}
	}
	return err
}

func defaultErr(op Op) error {
	switch op {
	case OpWriteAt:
		return ErrWrite
	case OpSync:
		return ErrSync
	default:
		return ErrIO
	}
}

func failErr(r *Rule, op Op, off int64) error {
	err := r.Err
	if err == nil {
		err = defaultErr(op)
	}
	return &Error{Op: op, Phase: r.Phase, Kind: r.Kind, Nth: r.Nth, Off: off, Err: err}
}

func ruleCrashErr(r *Rule, op Op, off int64) error {
	return &Error{Op: op, Phase: r.Phase, Kind: KindCrash, Nth: r.Nth, Off: off, Err: ErrCrashed}
}

func crashErr(op Op, off int64) error {
	return &Error{Op: op, Kind: KindCrash, Off: off, Err: ErrCrashed}
}

func planErr(r *Rule, op Op, off int64, format string, args ...any) error {
	return &Error{Op: op, Phase: r.Phase, Kind: r.Kind, Nth: r.Nth, Off: off, Err: fmt.Errorf("%w: %s", ErrPlan, fmt.Sprintf(format, args...))}
}
