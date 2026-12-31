package fault

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// memFile is an in-memory File used to count underlying calls precisely.
type memFile struct {
	data      []byte
	writeCall int
	readCall  int
	syncCall  int
	truncCall int
	closeCall int
	// failAfterWrite, when >= 0, makes the next WriteAt return this error
	// after writing nothing; used to test that a before-fault never reaches it.
	writeErr error
}

func (m *memFile) ReadAt(p []byte, off int64) (int, error) {
	m.readCall++
	if off >= int64(len(m.data)) {
		return 0, io.EOF
	}
	n := copy(p, m.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (m *memFile) WriteAt(p []byte, off int64) (int, error) {
	m.writeCall++
	if m.writeErr != nil {
		return 0, m.writeErr
	}
	end := int(off) + len(p)
	if end > len(m.data) {
		grown := make([]byte, end)
		copy(grown, m.data)
		m.data = grown
	}
	n := copy(m.data[off:], p)
	return n, nil
}

func (m *memFile) Sync() error {
	m.syncCall++
	return nil
}

func (m *memFile) Truncate(size int64) error {
	m.truncCall++
	if size < int64(len(m.data)) {
		m.data = m.data[:size]
	}
	return nil
}

func (m *memFile) Close() error {
	m.closeCall++
	return nil
}

func TestTransparentWithoutTrigger(t *testing.T) {
	m := &memFile{}
	p := MustNewPlan(
		// Nothing should fire for these operations/counts.
		Rule{Op: OpWriteAt, Nth: 5, Kind: KindFail},
		Rule{Op: OpSync, Nth: 3, Kind: KindFail},
		Rule{Op: OpReadAt, Nth: 2, Phase: PhaseAfter, Kind: KindFail},
	)
	w := Wrap(m, p)
	for i := 0; i < 4; i++ {
		if _, err := w.WriteAt([]byte{byte(i)}, int64(i)); err != nil {
			t.Fatalf("WriteAt #%d unexpectedly failed: %v", i+1, err)
		}
	}
	if err := w.Sync(); err != nil {
		t.Fatalf("Sync unexpectedly failed: %v", err)
	}
	buf := make([]byte, 4)
	if n, err := w.ReadAt(buf, 0); err != nil || n != 4 || !bytes.Equal(buf, []byte{0, 1, 2, 3}) {
		t.Fatalf("ReadAt = (%d, %v, %v), want (4, nil, [0 1 2 3])", n, err, buf)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close unexpectedly failed: %v", err)
	}
	if m.writeCall != 4 || m.syncCall != 1 || m.readCall != 1 || m.closeCall != 1 {
		t.Fatalf("underlying calls = write:%d sync:%d read:%d close:%d, want 4/1/1/1",
			m.writeCall, m.syncCall, m.readCall, m.closeCall)
	}
}

func TestNilAndEmptyPlanAreTransparent(t *testing.T) {
	for name, plan := range map[string]*Plan{"nil": nil, "empty": MustNewPlan()} {
		m := &memFile{}
		w := Wrap(m, plan)
		if n, err := w.WriteAt([]byte("hello"), 0); err != nil || n != 5 {
			t.Fatalf("%s: WriteAt = (%d, %v)", name, n, err)
		}
		if err := w.Sync(); err != nil {
			t.Fatalf("%s: Sync = %v", name, err)
		}
		if got := string(m.data); got != "hello" {
			t.Fatalf("%s: data = %q", name, got)
		}
	}
}

func TestNthTriggersExactlyOnce(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpWriteAt, Nth: 3, Kind: KindFail}))
	for i := 1; i <= 6; i++ {
		_, err := w.WriteAt([]byte("x"), int64(i-1))
		want := i == 3
		if want && !errors.Is(err, ErrWrite) {
			t.Fatalf("WriteAt #%d: err = %v, want ErrWrite", i, err)
		}
		if !want && err != nil {
			t.Fatalf("WriteAt #%d: unexpected err = %v", i, err)
		}
	}
	// The failed call must not have reached the underlying file.
	if m.writeCall != 5 {
		t.Fatalf("underlying writes = %d, want 5", m.writeCall)
	}
	if c := w.Calls(OpWriteAt); c != 6 {
		t.Fatalf("Calls(WriteAt) = %d, want 6", c)
	}
	// Call #1 at offset 0 and call #2 at offset 1 are written; call #3 at
	// offset 2 never reached the file, so the byte at offset 2 stays zero.
	if got := string(m.data); got != "xx\x00xxx" {
		t.Fatalf("data after writes = %q", got)
	}
}

func TestPerOpCountersAreIndependent(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(
		Rule{Op: OpWriteAt, Nth: 1, Kind: KindFail},
		Rule{Op: OpSync, Nth: 1, Kind: KindFail},
	))
	if _, err := w.WriteAt([]byte("x"), 0); !errors.Is(err, ErrWrite) {
		t.Fatalf("WriteAt err = %v, want ErrWrite", err)
	}
	if err := w.Sync(); !errors.Is(err, ErrSync) {
		t.Fatalf("Sync err = %v, want ErrSync", err)
	}
	// A second write is not affected: the rule is one-shot.
	if _, err := w.WriteAt([]byte("y"), 1); err != nil {
		t.Fatalf("second WriteAt = %v", err)
	}
	if err := w.Sync(); err != nil {
		t.Fatalf("second Sync = %v", err)
	}
	if w.Calls(OpWriteAt) != 2 || w.Calls(OpSync) != 2 {
		t.Fatalf("counts = write:%d sync:%d, want 2/2", w.Calls(OpWriteAt), w.Calls(OpSync))
	}
}

func TestSyncFailureBeforeSkipsUnderlying(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpSync, Nth: 1, Kind: KindFail}))
	if err := w.Sync(); !errors.Is(err, ErrSync) {
		t.Fatalf("Sync err = %v, want ErrSync", err)
	}
	if m.syncCall != 0 {
		t.Fatalf("underlying Sync called %d times, want 0", m.syncCall)
	}
	if err := w.Sync(); err != nil {
		t.Fatalf("second Sync = %v", err)
	}
	if m.syncCall != 1 {
		t.Fatalf("underlying Sync called %d times, want 1", m.syncCall)
	}
}

func TestSyncFailureAfterPerformsUnderlying(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpSync, Nth: 1, Phase: PhaseAfter, Kind: KindFail, Err: syscall.EIO}))
	err := w.Sync()
	if !errors.Is(err, syscall.EIO) {
		t.Fatalf("Sync err = %v, want syscall.EIO", err)
	}
	if m.syncCall != 1 {
		t.Fatalf("underlying Sync called %d times, want 1", m.syncCall)
	}
	// Second Sync is clean.
	if err := w.Sync(); err != nil {
		t.Fatalf("second Sync = %v", err)
	}
	if m.syncCall != 2 {
		t.Fatalf("underlying Sync called %d times, want 2", m.syncCall)
	}
}

func TestEnospc(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpWriteAt, Nth: 2, Kind: KindFail, Err: syscall.ENOSPC}))
	if _, err := w.WriteAt([]byte("a"), 0); err != nil {
		t.Fatalf("WriteAt #1 = %v", err)
	}
	_, err := w.WriteAt([]byte("b"), 1)
	if !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("WriteAt #2 err = %v, want syscall.ENOSPC", err)
	}
	var fe *Error
	if !errors.As(err, &fe) {
		t.Fatalf("errors.As(*Error) failed for %v", err)
	}
	if fe.Op != OpWriteAt || fe.Nth != 2 || fe.Kind != KindFail || fe.Phase != PhaseBefore || fe.Off != 1 {
		t.Fatalf("fault error fields = %+v", *fe)
	}
	if m.writeCall != 1 {
		t.Fatalf("underlying writes = %d, want 1 (failed call must not reach file)", m.writeCall)
	}
	if w.Crashed() {
		t.Fatal("Crashed() = true after non-crash fault")
	}
}

func TestShortWrite(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpWriteAt, Nth: 1, Kind: KindShortWrite, Bytes: 3}))
	page := []byte("0123456789")
	n, err := w.WriteAt(page, 0)
	if n != 3 {
		t.Fatalf("n = %d, want 3", n)
	}
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("err = %v, want io.ErrShortWrite", err)
	}
	var fe *Error
	if !errors.As(err, &fe) || fe.Kind != KindShortWrite || fe.Phase != PhaseBefore || fe.Nth != 1 {
		t.Fatalf("fault error = %+v", err)
	}
	if got := string(m.data); got != "012" {
		t.Fatalf("file data = %q, want prefix %q", got, "012")
	}
	// One-shot: the next write is complete.
	n, err = w.WriteAt([]byte("abc"), 10)
	if n != 3 || err != nil {
		t.Fatalf("second WriteAt = (%d, %v)", n, err)
	}
}

func TestShortWriteZeroBytes(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpWriteAt, Nth: 1, Kind: KindShortWrite, Bytes: 0}))
	n, err := w.WriteAt([]byte("abc"), 0)
	if n != 0 || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("WriteAt = (%d, %v), want (0, io.ErrShortWrite)", n, err)
	}
	if m.writeCall != 1 {
		t.Fatalf("underlying writes = %d, want 1 (zero-length prefix write)", m.writeCall)
	}
	if len(m.data) != 0 {
		t.Fatalf("data = %q, want empty", m.data)
	}
}

func TestTornWrite(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpWriteAt, Nth: 2, Kind: KindTornWrite, Bytes: 4}))
	if _, err := w.WriteAt([]byte("XXXXXXXXXX"), 0); err != nil {
		t.Fatalf("WriteAt #1 = %v", err)
	}
	n, err := w.WriteAt([]byte("ABCDEFGHIJ"), 0)
	if n != 4 {
		t.Fatalf("n = %d, want 4", n)
	}
	if !errors.Is(err, ErrTornWrite) {
		t.Fatalf("err = %v, want ErrTornWrite", err)
	}
	if !errors.Is(err, syscall.EIO) {
		t.Fatalf("err = %v, want it to also wrap syscall.EIO", err)
	}
	var fe *Error
	if !errors.As(err, &fe) || fe.Kind != KindTornWrite || fe.Phase != PhaseBefore || fe.Nth != 2 {
		t.Fatalf("fault error = %+v", err)
	}
	if got := string(m.data); got != "ABCDXXXXXX" {
		t.Fatalf("file data = %q, want torn page %q", got, "ABCDXXXXXX")
	}
	// The rest of the page is the old content, not the new content.
	if bytes.Equal(m.data, []byte("ABCDEFGHIJ")) {
		t.Fatal("torn write unexpectedly wrote the full page")
	}
}

func TestAfterWriteFailurePersistsData(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpWriteAt, Nth: 1, Phase: PhaseAfter, Kind: KindFail, Err: syscall.ENOSPC}))
	n, err := w.WriteAt([]byte("hello"), 0)
	if n != 5 {
		t.Fatalf("n = %d, want 5", n)
	}
	if !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("err = %v, want syscall.ENOSPC", err)
	}
	if got := string(m.data); got != "hello" {
		t.Fatalf("data = %q, want %q (after-fault must perform the write)", got, "hello")
	}
	var fe *Error
	if !errors.As(err, &fe) || fe.Phase != PhaseAfter {
		t.Fatalf("fault error = %+v", err)
	}
	// A PhaseAfter fault does not crash the wrapper.
	if _, err := w.WriteAt([]byte("world"), 5); err != nil {
		t.Fatalf("second WriteAt = %v", err)
	}
}

func TestAfterWriteFailureReplacesUnderlyingError(t *testing.T) {
	m := &memFile{writeErr: syscall.EIO}
	w := Wrap(m, MustNewPlan(Rule{Op: OpWriteAt, Nth: 1, Phase: PhaseAfter, Kind: KindFail, Err: syscall.ENOSPC}))
	_, err := w.WriteAt([]byte("x"), 0)
	if !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("err = %v, want injected ENOSPC to win", err)
	}
	if errors.Is(err, ErrPlan) {
		t.Fatalf("err = %v, injected error should not wrap ErrPlan", err)
	}
}

func TestDefaultErrorsByOp(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(
		Rule{Op: OpReadAt, Nth: 1, Kind: KindFail},
		Rule{Op: OpTruncate, Nth: 1, Kind: KindFail},
		Rule{Op: OpClose, Nth: 1, Kind: KindFail},
		Rule{Op: OpWriteAt, Nth: 1, Kind: KindFail},
		Rule{Op: OpSync, Nth: 1, Kind: KindFail},
	))
	if _, err := w.ReadAt(make([]byte, 1), 0); !errors.Is(err, ErrIO) {
		t.Fatalf("ReadAt err = %v, want ErrIO", err)
	}
	if err := w.Truncate(0); !errors.Is(err, ErrIO) {
		t.Fatalf("Truncate err = %v, want ErrIO", err)
	}
	if err := w.Close(); !errors.Is(err, ErrIO) {
		t.Fatalf("Close err = %v, want ErrIO", err)
	}
	if _, err := w.WriteAt([]byte("x"), 0); !errors.Is(err, ErrWrite) {
		t.Fatalf("WriteAt err = %v, want ErrWrite", err)
	}
	if err := w.Sync(); !errors.Is(err, ErrSync) {
		t.Fatalf("Sync err = %v, want ErrSync", err)
	}
	// All defaults wrap EIO.
	for _, err := range []error{ErrIO, ErrWrite, ErrSync} {
		if !errors.Is(err, syscall.EIO) {
			t.Fatalf("%v does not wrap syscall.EIO", err)
		}
	}
	if m.readCall != 0 || m.truncCall != 0 || m.closeCall != 0 || m.writeCall != 0 || m.syncCall != 0 {
		t.Fatalf("before-faults reached the underlying file: read:%d trunc:%d close:%d write:%d sync:%d",
			m.readCall, m.truncCall, m.closeCall, m.writeCall, m.syncCall)
	}
}

func TestBeforeReadFailureSkipsUnderlying(t *testing.T) {
	m := &memFile{data: []byte("abc")}
	w := Wrap(m, MustNewPlan(Rule{Op: OpReadAt, Nth: 1, Kind: KindFail}))
	n, err := w.ReadAt(make([]byte, 3), 0)
	if n != 0 || !errors.Is(err, ErrIO) {
		t.Fatalf("ReadAt = (%d, %v), want (0, ErrIO)", n, err)
	}
	if m.readCall != 0 {
		t.Fatalf("underlying reads = %d, want 0", m.readCall)
	}
}

func TestCrashStopsWrapper(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(
		Rule{Op: OpSync, Nth: 2, Phase: PhaseBefore, Kind: KindCrash},
		Rule{Op: OpWriteAt, Nth: 1, Kind: KindFail}, // must not matter after crash
	))
	// Write #1 is faulted (Nth 1). Use #2 for success.
	if _, err := w.WriteAt([]byte("a"), 0); !errors.Is(err, ErrWrite) {
		t.Fatalf("WriteAt #1 = %v, want ErrWrite", err)
	}
	if _, err := w.WriteAt([]byte("b"), 1); err != nil {
		t.Fatalf("WriteAt #2 = %v", err)
	}
	if err := w.Sync(); err != nil {
		t.Fatalf("Sync #1 = %v", err)
	}
	if w.Crashed() {
		t.Fatal("Crashed() = true before crash rule")
	}
	if err := w.Sync(); !errors.Is(err, ErrCrashed) {
		t.Fatalf("Sync #2 = %v, want ErrCrashed", err)
	}
	if !w.Crashed() {
		t.Fatal("Crashed() = false after crash rule")
	}
	if m.syncCall != 1 {
		t.Fatalf("underlying Sync calls = %d, want 1 (crashing Sync must not reach file)", m.syncCall)
	}
	// Every subsequent call returns ErrCrashed without touching the file or
	// advancing counters.
	callsBefore := []int{w.Calls(OpWriteAt), w.Calls(OpReadAt), w.Calls(OpSync), w.Calls(OpTruncate), w.Calls(OpClose)}
	if _, err := w.WriteAt([]byte("c"), 2); !errors.Is(err, ErrCrashed) {
		t.Fatalf("WriteAt after crash = %v, want ErrCrashed", err)
	}
	if _, err := w.ReadAt(make([]byte, 1), 0); !errors.Is(err, ErrCrashed) {
		t.Fatalf("ReadAt after crash = %v, want ErrCrashed", err)
	}
	if err := w.Sync(); !errors.Is(err, ErrCrashed) {
		t.Fatalf("Sync after crash = %v, want ErrCrashed", err)
	}
	if err := w.Truncate(0); !errors.Is(err, ErrCrashed) {
		t.Fatalf("Truncate after crash = %v, want ErrCrashed", err)
	}
	if err := w.Close(); !errors.Is(err, ErrCrashed) {
		t.Fatalf("Close after crash = %v, want ErrCrashed", err)
	}
	callsAfter := []int{w.Calls(OpWriteAt), w.Calls(OpReadAt), w.Calls(OpSync), w.Calls(OpTruncate), w.Calls(OpClose)}
	for i := range callsBefore {
		if callsBefore[i] != callsAfter[i] {
			t.Fatalf("counters advanced after crash: before %v after %v", callsBefore, callsAfter)
		}
	}
	if m.writeCall != 1 || m.readCall != 0 || m.syncCall != 1 || m.truncCall != 0 || m.closeCall != 0 {
		t.Fatalf("calls after crash reached file: write:%d read:%d sync:%d trunc:%d close:%d",
			m.writeCall, m.readCall, m.syncCall, m.truncCall, m.closeCall)
	}
	var fe *Error
	if !errors.As(w.Sync(), &fe) || fe.Nth != 0 || fe.Kind != KindCrash {
		t.Fatalf("post-crash fault error = %+v", fe)
	}
}

func TestCrashAfterPerformsOperation(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpSync, Nth: 1, Phase: PhaseAfter, Kind: KindCrash}))
	if err := w.Sync(); !errors.Is(err, ErrCrashed) {
		t.Fatalf("Sync = %v, want ErrCrashed", err)
	}
	if m.syncCall != 1 {
		t.Fatalf("underlying Sync calls = %d, want 1", m.syncCall)
	}
	if !w.Crashed() {
		t.Fatal("Crashed() = false")
	}
	if err := w.Sync(); !errors.Is(err, ErrCrashed) {
		t.Fatalf("second Sync = %v, want ErrCrashed", err)
	}
	if m.syncCall != 1 {
		t.Fatalf("underlying Sync calls after crash = %d, want 1", m.syncCall)
	}
}

func TestCrashOnWriteBeforeSkipsFile(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpWriteAt, Nth: 1, Phase: PhaseBefore, Kind: KindCrash}))
	if _, err := w.WriteAt([]byte("x"), 0); !errors.Is(err, ErrCrashed) {
		t.Fatalf("WriteAt = %v, want ErrCrashed", err)
	}
	if m.writeCall != 0 || len(m.data) != 0 {
		t.Fatalf("crashing WriteAt reached file: writes=%d data=%q", m.writeCall, m.data)
	}
}

func TestErrorFormatting(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpWriteAt, Nth: 1, Phase: PhaseBefore, Kind: KindFail, Err: syscall.ENOSPC}))
	_, err := w.WriteAt([]byte("x"), 4096)
	var fe *Error
	if !errors.As(err, &fe) {
		t.Fatalf("errors.As(*Error) failed for %v", err)
	}
	msg := err.Error()
	for _, want := range []string{"write_at(offset=4096)", "#1", "before", "fail", syscall.ENOSPC.Error()} {
		if !strings.Contains(msg, want) {
			t.Errorf("Error() = %q, want it to contain %q", msg, want)
		}
	}
	// A post-crash error has Nth 0 and a distinct message.
	w2 := Wrap(&memFile{}, MustNewPlan(Rule{Op: OpSync, Nth: 1, Kind: KindCrash}))
	_ = w2.Sync()
	err = w2.Sync()
	if !errors.Is(err, ErrCrashed) {
		t.Fatalf("post-crash err = %v, want ErrCrashed", err)
	}
	if !strings.Contains(err.Error(), "simulated crash") {
		t.Errorf("post-crash Error() = %q", err.Error())
	}
	// String methods should not panic and should name known values.
	if PhaseAfter.String() != "after" || PhaseBefore.String() != "before" {
		t.Error("Phase.String mismatch")
	}
	if KindShortWrite.String() != "short_write" || KindTornWrite.String() != "torn_write" || KindFail.String() != "fail" || KindCrash.String() != "crash" {
		t.Error("Kind.String mismatch")
	}
	if got := Phase(9).String(); got == "" {
		t.Error("unknown Phase.String is empty")
	}
	if got := Kind(9).String(); got == "" {
		t.Error("unknown Kind.String is empty")
	}
}

func TestTruncateAndCloseNormalAndFaulted(t *testing.T) {
	m := &memFile{data: []byte("0123456789")}
	w := Wrap(m, MustNewPlan(
		Rule{Op: OpTruncate, Nth: 1, Phase: PhaseBefore, Kind: KindFail, Err: syscall.EIO},
		Rule{Op: OpClose, Nth: 1, Phase: PhaseAfter, Kind: KindFail, Err: syscall.EIO},
	))
	if err := w.Truncate(4); !errors.Is(err, syscall.EIO) {
		t.Fatalf("Truncate #1 = %v, want EIO", err)
	}
	if m.truncCall != 0 || len(m.data) != 10 {
		t.Fatalf("before-fault Truncate reached file: calls=%d len=%d", m.truncCall, len(m.data))
	}
	if err := w.Truncate(4); err != nil {
		t.Fatalf("Truncate #2 = %v", err)
	}
	if len(m.data) != 4 {
		t.Fatalf("len after Truncate = %d, want 4", len(m.data))
	}
	// Close #1 closes the underlying file and then reports the injected error.
	if err := w.Close(); !errors.Is(err, syscall.EIO) {
		t.Fatalf("Close #1 = %v, want EIO", err)
	}
	if m.closeCall != 1 {
		t.Fatalf("underlying Close calls = %d, want 1", m.closeCall)
	}
	// Close #2 is clean.
	if err := w.Close(); err != nil {
		t.Fatalf("Close #2 = %v", err)
	}
	if m.closeCall != 2 {
		t.Fatalf("underlying Close calls = %d, want 2", m.closeCall)
	}
}

func TestUnknownOpAndNilFile(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan())
	if got := w.Calls(Op("bogus")); got != 0 {
		t.Fatalf("Calls(bogus) = %d, want 0", got)
	}
	if got := Op("bogus").index(); got != -1 {
		t.Fatalf("index(bogus) = %d, want -1", got)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("Wrap(nil, nil) did not panic")
		}
	}()
	Wrap(nil, nil)
}

func TestMultipleRulesSameOpDifferentNth(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(
		Rule{Op: OpWriteAt, Nth: 1, Kind: KindShortWrite, Bytes: 2},
		Rule{Op: OpWriteAt, Nth: 3, Kind: KindTornWrite, Bytes: 1},
		Rule{Op: OpWriteAt, Nth: 5, Kind: KindFail, Err: syscall.ENOSPC},
	))
	page := []byte("abcdef")
	for i := 1; i <= 6; i++ {
		n, err := w.WriteAt(page, 0)
		switch i {
		case 1:
			if n != 2 || !errors.Is(err, io.ErrShortWrite) {
				t.Fatalf("WriteAt #1 = (%d, %v), want short write", n, err)
			}
		case 3:
			if n != 1 || !errors.Is(err, ErrTornWrite) {
				t.Fatalf("WriteAt #3 = (%d, %v), want torn write", n, err)
			}
		case 5:
			if n != 0 || !errors.Is(err, syscall.ENOSPC) {
				t.Fatalf("WriteAt #5 = (%d, %v), want ENOSPC", n, err)
			}
		default:
			if n != len(page) || err != nil {
				t.Fatalf("WriteAt #%d = (%d, %v), want full write", i, n, err)
			}
		}
	}
	if got := string(m.data); got != "abcdef" {
		t.Fatalf("final data = %q, want %q", got, "abcdef")
	}
	if w.Calls(OpWriteAt) != 6 {
		t.Fatalf("Calls(WriteAt) = %d, want 6", w.Calls(OpWriteAt))
	}
}

func TestPlanValidation(t *testing.T) {
	bad := []struct {
		name string
		rule Rule
	}{
		{"zero rule", Rule{}},
		{"unknown op", Rule{Op: "fsync", Nth: 1, Kind: KindFail}},
		{"nth zero", Rule{Op: OpWriteAt, Nth: 0, Kind: KindFail}},
		{"nth negative", Rule{Op: OpWriteAt, Nth: -1, Kind: KindFail}},
		{"unknown kind", Rule{Op: OpWriteAt, Nth: 1, Kind: Kind(99)}},
		{"unknown phase", Rule{Op: OpWriteAt, Nth: 1, Phase: Phase(7), Kind: KindFail}},
		{"short write on sync", Rule{Op: OpSync, Nth: 1, Kind: KindShortWrite, Bytes: 1}},
		{"torn write on read", Rule{Op: OpReadAt, Nth: 1, Kind: KindTornWrite, Bytes: 1}},
		{"short write after", Rule{Op: OpWriteAt, Nth: 1, Phase: PhaseAfter, Kind: KindShortWrite}},
		{"torn write after", Rule{Op: OpWriteAt, Nth: 1, Phase: PhaseAfter, Kind: KindTornWrite, Bytes: 1}},
		{"torn write zero bytes", Rule{Op: OpWriteAt, Nth: 1, Kind: KindTornWrite, Bytes: 0}},
		{"short write negative", Rule{Op: OpWriteAt, Nth: 1, Kind: KindShortWrite, Bytes: -1}},
		{"short write with err", Rule{Op: OpWriteAt, Nth: 1, Kind: KindShortWrite, Bytes: 1, Err: syscall.EIO}},
		{"torn write with err", Rule{Op: OpWriteAt, Nth: 1, Kind: KindTornWrite, Bytes: 1, Err: syscall.EIO}},
		{"fail with bytes", Rule{Op: OpWriteAt, Nth: 1, Kind: KindFail, Bytes: 1}},
		{"crash with bytes", Rule{Op: OpWriteAt, Nth: 1, Kind: KindCrash, Bytes: 1}},
		{"crash with err", Rule{Op: OpWriteAt, Nth: 1, Kind: KindCrash, Err: syscall.EIO}},
	}
	for _, tc := range bad {
		if _, err := NewPlan(tc.rule); err == nil {
			t.Errorf("%s: NewPlan accepted invalid rule %+v", tc.name, tc.rule)
		} else if !errors.Is(err, ErrPlan) {
			t.Errorf("%s: err = %v, want ErrPlan", tc.name, err)
		}
	}

	if _, err := NewPlan(
		Rule{Op: OpWriteAt, Nth: 1, Kind: KindFail},
		Rule{Op: OpWriteAt, Nth: 1, Kind: KindCrash},
	); err == nil || !errors.Is(err, ErrPlan) {
		t.Fatalf("duplicate rule err = %v, want ErrPlan", err)
	}
	// Same Nth for different ops is fine.
	if _, err := NewPlan(
		Rule{Op: OpWriteAt, Nth: 1, Kind: KindFail},
		Rule{Op: OpSync, Nth: 1, Kind: KindFail},
	); err != nil {
		t.Fatalf("distinct ops same Nth: %v", err)
	}
}

func TestMustNewPlanPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("MustNewPlan did not panic on invalid rule")
		}
	}()
	MustNewPlan(Rule{Op: OpWriteAt, Nth: 0, Kind: KindFail})
}

func TestPlanIsImmutableAndCopyable(t *testing.T) {
	plan := MustNewPlan(Rule{Op: OpWriteAt, Nth: 1, Kind: KindFail})
	w1 := Wrap(&memFile{}, plan)
	w2 := Wrap(&memFile{}, plan)
	if _, err := w1.WriteAt([]byte("x"), 0); !errors.Is(err, ErrWrite) {
		t.Fatalf("wrapper 1 WriteAt = %v, want ErrWrite", err)
	}
	// A second wrapper built from the same plan has its own counters, so its
	// Nth=1 also fires.
	if _, err := w2.WriteAt([]byte("y"), 0); !errors.Is(err, ErrWrite) {
		t.Fatalf("wrapper 2 WriteAt = %v, want ErrWrite", err)
	}
	// Rules() returns a copy; mutating it must not change the plan.
	rules := plan.Rules()
	rules[0].Nth = 99
	if plan.Rules()[0].Nth != 1 {
		t.Fatal("mutating Rules() result changed the plan")
	}
	if plan.Len() != 1 {
		t.Fatalf("Len() = %d, want 1", plan.Len())
	}
	if (*Plan)(nil).Len() != 0 || (*Plan)(nil).Rules() != nil {
		t.Fatal("nil plan should have no rules")
	}
}

func TestWriteFaultBytesOutOfRange(t *testing.T) {
	m := &memFile{}
	w := Wrap(m, MustNewPlan(Rule{Op: OpWriteAt, Nth: 1, Kind: KindShortWrite, Bytes: 4}))
	// The rule was valid for a 10-byte page, but this call passes only 2 bytes.
	_, err := w.WriteAt([]byte("ab"), 0)
	if !errors.Is(err, ErrPlan) {
		t.Fatalf("err = %v, want ErrPlan", err)
	}
	if m.writeCall != 0 {
		t.Fatalf("underlying writes = %d, want 0", m.writeCall)
	}
	// The rule consumed call #1; a larger write afterwards is untouched.
	if n, err := w.WriteAt([]byte("abcdef"), 0); err != nil || n != 6 {
		t.Fatalf("second WriteAt = (%d, %v), want (6, nil)", n, err)
	}
}

func TestRealTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "page.db")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	defer f.Close()

	w := Wrap(f, MustNewPlan(
		Rule{Op: OpWriteAt, Nth: 1, Kind: KindShortWrite, Bytes: 100},
		Rule{Op: OpSync, Nth: 2, Kind: KindFail, Err: syscall.ENOSPC},
	))

	page := bytes.Repeat([]byte("A"), 4096)
	// Page 1: short write. Only 100 bytes reach the file.
	n, err := w.WriteAt(page, 0)
	if n != 100 || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("WriteAt #1 = (%d, %v), want (100, io.ErrShortWrite)", n, err)
	}
	// Sync #1: clean.
	if err := w.Sync(); err != nil {
		t.Fatalf("Sync #1 = %v", err)
	}
	// Write page 2 cleanly.
	if n, err := w.WriteAt(bytes.Repeat([]byte("B"), 4096), 4096); n != 4096 || err != nil {
		t.Fatalf("WriteAt #2 = (%d, %v)", n, err)
	}
	// Sync #2: fails with ENOSPC (before). The data was written but not synced.
	if err := w.Sync(); !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("Sync #2 = %v, want ENOSPC", err)
	}

	// Verify the on-disk bytes independently of the wrapper.
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if len(got) != 8192 {
		t.Fatalf("file length = %d, want 8192", len(got))
	}
	if !bytes.Equal(got[:100], bytes.Repeat([]byte("A"), 100)) {
		t.Fatalf("first 100 bytes = %q", got[:100])
	}
	if !bytes.Equal(got[100:4096], make([]byte, 4096-100)) {
		t.Fatalf("bytes 100..4096 should be zero after short write")
	}
	if !bytes.Equal(got[4096:], bytes.Repeat([]byte("B"), 4096)) {
		t.Fatalf("second page was not written correctly")
	}
	// The wrapper still counts all calls.
	if w.Calls(OpWriteAt) != 2 || w.Calls(OpSync) != 2 {
		t.Fatalf("calls = write:%d sync:%d, want 2/2", w.Calls(OpWriteAt), w.Calls(OpSync))
	}
	// A clean write+sync after the one-shot rules works through the wrapper.
	if n, err := w.WriteAt([]byte("tail"), 8192); n != 4 || err != nil {
		t.Fatalf("WriteAt #3 = (%d, %v)", n, err)
	}
	if err := w.Sync(); err != nil {
		t.Fatalf("Sync #3 = %v", err)
	}
}

// TestConcurrentAccess exercises the wrapper from many goroutines under -race.
// Which goroutine observes a given fault is intentionally unspecified, but the
// total number of faults and the count of underlying calls are deterministic.
func TestConcurrentAccess(t *testing.T) {
	const goroutines = 8
	const iters = 200
	m := &memFile{}
	p := MustNewPlan(
		Rule{Op: OpWriteAt, Nth: 100, Kind: KindFail},
		Rule{Op: OpWriteAt, Nth: 400, Kind: KindShortWrite, Bytes: 1},
		Rule{Op: OpReadAt, Nth: 50, Phase: PhaseAfter, Kind: KindFail},
		Rule{Op: OpSync, Nth: 30, Kind: KindFail},
	)
	w := Wrap(m, p)

	var wg sync.WaitGroup
	var mu sync.Mutex
	var writeErrs, readErrs, syncErrs int
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			buf := make([]byte, 4)
			for i := 0; i < iters; i++ {
				_, werr := w.WriteAt([]byte("data"), int64((g*iters+i)%64))
				_, rerr := w.ReadAt(buf, 0)
				serr := w.Sync()
				mu.Lock()
				if werr != nil {
					writeErrs++
				}
				if rerr != nil && !errors.Is(rerr, io.EOF) {
					readErrs++
				}
				if serr != nil {
					syncErrs++
				}
				mu.Unlock()
			}
		}(g)
	}
	wg.Wait()

	total := goroutines * iters
	if writeErrs != 2 {
		t.Fatalf("write errors = %d, want 2 (Nth 100 fail + Nth 400 short write)", writeErrs)
	}
	if readErrs != 1 {
		t.Fatalf("read errors = %d, want 1", readErrs)
	}
	if syncErrs != 1 {
		t.Fatalf("sync errors = %d, want 1", syncErrs)
	}
	if w.Calls(OpWriteAt) != total || w.Calls(OpReadAt) != total || w.Calls(OpSync) != total {
		t.Fatalf("calls = write:%d read:%d sync:%d, want %d each", w.Calls(OpWriteAt), w.Calls(OpReadAt), w.Calls(OpSync), total)
	}
	// Two write calls were faulted: Nth 100 failed before any write, while
	// Nth 400 performed a one-byte prefix write, so only the former skipped
	// the underlying call. The PhaseAfter read fault still read.
	if m.writeCall != total-1 {
		t.Fatalf("underlying writes = %d, want %d", m.writeCall, total-1)
	}
	if m.readCall != total {
		t.Fatalf("underlying reads = %d, want %d", m.readCall, total)
	}
	if m.syncCall != total-1 {
		t.Fatalf("underlying syncs = %d, want %d", m.syncCall, total-1)
	}
}

func Example() {
	// A page file is wrapped with a plan. On the second WriteAt, only the first
	// 100 bytes are persisted and the call reports a torn write.
	m := &memFile{}
	w := Wrap(m, MustNewPlan(
		Rule{Op: OpWriteAt, Nth: 2, Kind: KindTornWrite, Bytes: 100},
	))
	page := bytes.Repeat([]byte{'A'}, 4096)
	_, _ = w.WriteAt(page, 0) // write 1: clean
	n, err := w.WriteAt(page, 4096)
	fmt.Println(n, errors.Is(err, ErrTornWrite), len(m.data))
	// Output:
	// 100 true 4196
}
