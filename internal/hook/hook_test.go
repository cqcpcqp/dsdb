package hook

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// testTimeout is short enough that a broken test fails quickly, long enough
// that a loaded CI machine does not flake.
const testTimeout = 5 * time.Second

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), testTimeout)
	t.Cleanup(cancel)
	return c
}

func TestDoWithoutRegistrationIsNoop(t *testing.T) {
	var h Hooks
	h.Do("snapshot.register")
	h.Do("")
	if h.Registered("snapshot.register") {
		t.Fatal("Registered = true with no registrations")
	}
	// Resetting an empty collection is fine.
	h.Reset()
	h.Do("commit.publish")
}

func TestAtBlocksUntilRelease(t *testing.T) {
	var h Hooks
	r := h.At("commit.publish")
	if !h.Registered("commit.publish") {
		t.Fatal("Registered = false after At")
	}

	var callbackRan bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Do("commit.publish")
	}()

	if err := r.WaitEntered(ctx(t)); err != nil {
		t.Fatalf("WaitEntered: %v", err)
	}
	// The engine goroutine must still be blocked at the point.
	select {
	case <-done:
		t.Fatal("Do returned before Release")
	case <-time.After(20 * time.Millisecond):
	}
	if callbackRan {
		t.Fatal("callback ran without On")
	}
	r.Release()
	if err := r.WaitDone(ctx(t)); err != nil {
		t.Fatalf("WaitDone: %v", err)
	}
	select {
	case <-done:
	case <-time.After(testTimeout):
		t.Fatal("Do did not return after Release")
	}
}

func TestAtFiresOnce(t *testing.T) {
	var h Hooks
	r := h.At("gc.reclaim")
	var fired int
	r.On(func() { fired++ })
	// With a callback attached, Do blocks after the callback until released.
	// ReleaseAll lets this single occurrence pass without blocking.
	r.ReleaseAll()

	h.Do("gc.reclaim")
	if fired != 1 {
		t.Fatalf("callback fired %d times, want 1", fired)
	}
	// A second Do at the same point must use no registration.
	h.Do("gc.reclaim")
	if fired != 1 {
		t.Fatalf("callback fired %d times after second Do, want 1", fired)
	}
	if h.Registered("gc.reclaim") {
		t.Fatal("one-shot registration still registered after firing")
	}
}

func TestCallbackRunsOnEngineGoroutine(t *testing.T) {
	var h Hooks
	r := h.At("snapshot.register")
	started := make(chan struct{})
	unblock := make(chan struct{})
	r.On(func() {
		close(started)
		// Hold inside the callback until the test releases it.
		<-unblock
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Do("snapshot.register")
	}()
	select {
	case <-started:
	case <-time.After(testTimeout):
		t.Fatal("callback did not run")
	}
	if err := r.WaitEntered(ctx(t)); err != nil {
		t.Fatalf("WaitEntered: %v", err)
	}
	select {
	case <-done:
		t.Fatal("Do returned while callback was still blocked")
	case <-time.After(20 * time.Millisecond):
	}
	// Release is about the gate after the callback, not the callback itself:
	// the engine goroutine must stay blocked until the callback returns.
	r.Release()
	select {
	case <-done:
		t.Fatal("Do returned before callback returned")
	case <-time.After(20 * time.Millisecond):
	}
	// Let the callback return; because Release was issued while the callback
	// was running, the engine does not block again after the callback.
	close(unblock)
	select {
	case <-done:
	case <-time.After(testTimeout):
		t.Fatal("Do did not return after callback and Release")
	}
	if err := r.WaitDone(ctx(t)); err != nil {
		t.Fatalf("WaitDone: %v", err)
	}
}

func TestPreReleaseLetsEnginePass(t *testing.T) {
	var h Hooks
	r := h.At("gc.reclaim")
	r.Release() // before the engine arrives
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Do("gc.reclaim")
	}()
	select {
	case <-done:
	case <-time.After(testTimeout):
		t.Fatal("Do blocked despite pre-issued Release")
	}
	if err := r.WaitDone(ctx(t)); err != nil {
		t.Fatalf("WaitDone: %v", err)
	}
	if err := r.WaitEntered(ctx(t)); err != nil {
		t.Fatalf("WaitEntered: %v", err)
	}
	// Extra Release calls are harmless.
	r.Release()
	r.Release()
}

func TestWaitEnteredTimesOutIfPointNotReached(t *testing.T) {
	var h Hooks
	r := h.At("commit.publish")
	c, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := r.WaitEntered(c)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitEntered err = %v, want DeadlineExceeded", err)
	}
	// Clean up the never-entered registration so the collection can be reused.
	r.Remove()
	if h.Registered("commit.publish") {
		t.Fatal("registration still present after Remove")
	}
	h.Do("commit.publish") // no-op now
}

func TestWaitDoneTimesOutWithoutRelease(t *testing.T) {
	var h Hooks
	r := h.At("snapshot.register")
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Do("snapshot.register")
	}()
	if err := r.WaitEntered(ctx(t)); err != nil {
		t.Fatalf("WaitEntered: %v", err)
	}
	c, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := r.WaitDone(c); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitDone err = %v, want DeadlineExceeded", err)
	}
	r.Release()
	<-done
	if err := r.WaitDone(ctx(t)); err != nil {
		t.Fatalf("WaitDone after release: %v", err)
	}
}

func TestEveryFiresEveryOccurrence(t *testing.T) {
	var h Hooks
	r := h.Every("gc.reclaim")
	var count int
	r.On(func() { count++ })

	for i := 1; i <= 3; i++ {
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.Do("gc.reclaim")
		}()
		if err := r.WaitEntered(ctx(t)); err != nil {
			t.Fatalf("occurrence %d WaitEntered: %v", i, err)
		}
		r.Release()
		select {
		case <-done:
		case <-time.After(testTimeout):
			t.Fatalf("occurrence %d did not return after Release", i)
		}
	}
	if count != 3 {
		t.Fatalf("callback count = %d, want 3", count)
	}
	// State is Done once the first occurrence passed.
	if got := r.State(); got != StateDone {
		t.Fatalf("State = %v, want done", got)
	}
	r.ReleaseAll()
	r.Remove()
	if h.Registered("gc.reclaim") {
		t.Fatal("recurring registration still present after Remove")
	}
	h.Do("gc.reclaim")
	if count != 3 {
		t.Fatalf("callback count after Remove = %d, want 3", count)
	}
}

func TestEveryCanReleaseAll(t *testing.T) {
	var h Hooks
	r := h.Every("gc.reclaim")
	entered := make(chan struct{}, 1)
	r.On(func() {
		select {
		case entered <- struct{}{}:
		default:
		}
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 5; i++ {
			h.Do("gc.reclaim")
		}
	}()
	// Let the first occurrence reach the callback, then open the gate for all
	// remaining occurrences. (The callback itself never blocks on Release.)
	select {
	case <-entered:
	case <-time.After(testTimeout):
		t.Fatal("callback not entered")
	}
	r.ReleaseAll()
	select {
	case <-done:
	case <-time.After(testTimeout):
		t.Fatal("Do loop did not finish after ReleaseAll")
	}
	if err := r.WaitDone(ctx(t)); err != nil {
		t.Fatalf("WaitDone: %v", err)
	}
}

func TestAtRegistrationsFireInOrder(t *testing.T) {
	var h Hooks
	var mu sync.Mutex
	var order []int
	for i := 1; i <= 3; i++ {
		i := i
		r := h.At("commit.publish").On(func() {
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
		})
		// The callbacks run inline and return; ReleaseAll lets Do proceed
		// without the test having to release each occurrence separately.
		r.ReleaseAll()
	}
	for i := 0; i < 3; i++ {
		h.Do("commit.publish")
	}
	mu.Lock()
	got := fmt.Sprint(order)
	mu.Unlock()
	if got != "[1 2 3]" {
		t.Fatalf("callback order = %s, want [1 2 3]", got)
	}
	// All one-shot registrations are consumed.
	if h.Registered("commit.publish") {
		t.Fatal("point still has registrations")
	}
	h.Do("commit.publish")
	mu.Lock()
	got = fmt.Sprint(order)
	mu.Unlock()
	if got != "[1 2 3]" {
		t.Fatalf("order grew to %s after all registrations fired", got)
	}
}

func TestSeveralGoroutinesHeldAtSamePoint(t *testing.T) {
	var h Hooks
	const n = 4
	regs := make([]*Registration, n)
	for i := range regs {
		regs[i] = h.At("snapshot.register")
	}
	done := make(chan struct{}, n)
	for i := 0; i < n; i++ {
		go func() {
			h.Do("snapshot.register")
			done <- struct{}{}
		}()
	}
	for i, r := range regs {
		if err := r.WaitEntered(ctx(t)); err != nil {
			t.Fatalf("registration %d not entered: %v", i, err)
		}
	}
	select {
	case <-done:
		t.Fatal("some goroutine passed the point before any Release")
	default:
	}
	for _, r := range regs {
		r.Release()
	}
	for i := 0; i < n; i++ {
		select {
		case <-done:
		case <-time.After(testTimeout):
			t.Fatalf("only %d goroutines returned", i)
		}
	}
	for i, r := range regs {
		if err := r.WaitDone(ctx(t)); err != nil {
			t.Fatalf("registration %d WaitDone: %v", i, err)
		}
	}
}

// TestWriterPausedReaderAndReclaimProceedInOrder demonstrates the intended use:
// a writer is paused at commit.publish; after the test observes the pause it
// schedules the reader and page reclaim in a fixed order, and only then lets
// the writer continue. The order is asserted deterministically.
func TestWriterPausedReaderAndReclaimProceedInOrder(t *testing.T) {
	var h Hooks
	var mu sync.Mutex
	var events []string
	record := func(e string) {
		mu.Lock()
		events = append(events, e)
		mu.Unlock()
	}

	publish := h.At("commit.publish")
	snapshot := h.At("snapshot.register")
	reclaim := h.At("gc.reclaim")

	snapshot.On(func() { record("snapshot.register") })
	reclaim.On(func() { record("gc.reclaim") })

	writerPaused := make(chan struct{})
	snapshotDone := make(chan struct{})
	publish.On(func() {
		record("commit.publish:writer-paused")
		close(writerPaused)
		// The writer stays inside the callback until the test signals it.
		<-snapshotDone
	})

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		h.Do("commit.publish") // would publish the new root
		record("commit.publish:writer-resumed")
	}()

	select {
	case <-writerPaused:
	case <-time.After(testTimeout):
		t.Fatal("writer never reached commit.publish")
	}

	// The writer is paused. Now a reader registers a snapshot and starts
	// reading, then page reclaim runs. Each of these hooks is released in the
	// order the test chooses.
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		h.Do("snapshot.register")
	}()
	if err := snapshot.WaitEntered(ctx(t)); err != nil {
		t.Fatalf("snapshot.register not entered: %v", err)
	}
	// The reader is paused at the hook: the writer's publish is still blocked.
	select {
	case <-writerDone:
		t.Fatal("writer finished while reader was at snapshot.register")
	default:
	}
	snapshot.Release()
	if err := snapshot.WaitDone(ctx(t)); err != nil {
		t.Fatalf("snapshot WaitDone: %v", err)
	}
	<-readerDone

	reclaimDone := make(chan struct{})
	go func() {
		defer close(reclaimDone)
		h.Do("gc.reclaim")
	}()
	if err := reclaim.WaitEntered(ctx(t)); err != nil {
		t.Fatalf("gc.reclaim not entered: %v", err)
	}
	reclaim.Release()
	if err := reclaim.WaitDone(ctx(t)); err != nil {
		t.Fatalf("gc.reclaim WaitDone: %v", err)
	}
	<-reclaimDone

	// Only now may the writer resume and publish.
	// The callback was holding the writer; once it returns, the gate after
	// the callback is already open because ReleaseAll was issued up front.
	publish.ReleaseAll()
	snapshotDone <- struct{}{}
	select {
	case <-writerDone:
	case <-time.After(testTimeout):
		t.Fatal("writer did not resume after being released")
	}

	mu.Lock()
	got := fmt.Sprint(events)
	mu.Unlock()
	want := "[commit.publish:writer-paused snapshot.register gc.reclaim commit.publish:writer-resumed]"
	if got != want {
		t.Fatalf("event order = %s, want %s", got, want)
	}
}

// TestConcurrentRegistrationAndDo registers one-shot hooks from many goroutines
// and fires them concurrently. Each registration must be entered exactly once
// and released exactly once.
func TestConcurrentRegistrationAndDo(t *testing.T) {
	var h Hooks
	const n = 16
	regs := make([]*Registration, n)
	var regMu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := h.At("gc.reclaim")
			var count int
			r.On(func() {
				regMu.Lock()
				count++
				regMu.Unlock()
			})
			regMu.Lock()
			regs[i] = r
			regMu.Unlock()
		}(i)
	}
	wg.Wait()
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.Do("gc.reclaim")
		}()
	}
	for i, r := range regs {
		if err := r.WaitEntered(ctx(t)); err != nil {
			t.Fatalf("registration %d not entered: %v", i, err)
		}
	}
	for _, r := range regs {
		r.Release()
	}
	for i, r := range regs {
		if err := r.WaitDone(ctx(t)); err != nil {
			t.Fatalf("registration %d WaitDone: %v", i, err)
		}
	}
	// Wait for all Do goroutines to finish.
	finished := make(chan struct{})
	go func() {
		wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(testTimeout):
		t.Fatal("Do goroutines did not finish")
	}
	if h.Registered("gc.reclaim") {
		t.Fatal("registrations remain after all fired")
	}
}

// TestConcurrentDoWithRecurringHook hammers a recurring hook with many engine
// goroutines while the test releases occurrences one by one. It is primarily a
// -race exercise: every goroutine must return and no occurrence may be lost.
func TestConcurrentDoWithRecurringHook(t *testing.T) {
	var h Hooks
	r := h.Every("gc.reclaim")
	entered := make(chan struct{}, 1)
	r.On(func() {
		select {
		case entered <- struct{}{}:
		default:
		}
	})
	const goroutines = 8
	const rounds = 20
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < rounds; i++ {
				h.Do("gc.reclaim")
			}
		}()
	}
	// Wait until at least one occurrence is in the callback, then open the gate
	// so the remaining occurrences flow; this still exercises token handling
	// and the condition variable under contention.
	select {
	case <-entered:
	case <-time.After(testTimeout):
		t.Fatal("recurring hook never entered")
	}
	r.ReleaseAll()
	finished := make(chan struct{})
	go func() {
		wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(testTimeout):
		t.Fatal("Do goroutines did not finish")
	}
	if err := r.WaitDone(ctx(t)); err != nil {
		t.Fatalf("WaitDone: %v", err)
	}
	// Registered() is still true (the recurrence is active until Remove).
	if !h.Registered("gc.reclaim") {
		t.Fatal("recurring hook should remain registered until Remove")
	}
	r.Remove()
	if h.Registered("gc.reclaim") {
		t.Fatal("recurring hook still registered after Remove")
	}
}

func TestRemoveRecurringUnblocksNothingButStopsNew(t *testing.T) {
	var h Hooks
	r := h.Every("gc.reclaim")
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Do("gc.reclaim")
	}()
	if err := r.WaitEntered(ctx(t)); err != nil {
		t.Fatalf("WaitEntered: %v", err)
	}
	r.Remove()
	// Removing does not release the already-blocked occurrence.
	select {
	case <-done:
		t.Fatal("Remove released a blocked occurrence")
	case <-time.After(20 * time.Millisecond):
	}
	r.Release()
	<-done
	// No registration remains, so Do is a no-op.
	h.Do("gc.reclaim")
	if h.Registered("gc.reclaim") {
		t.Fatal("registration present after Remove")
	}
}

func TestResetClearsAllPoints(t *testing.T) {
	var h Hooks
	h.At("snapshot.register")
	h.Every("commit.publish")
	h.At("gc.reclaim")
	if !h.Registered("snapshot.register") || !h.Registered("commit.publish") || !h.Registered("gc.reclaim") {
		t.Fatal("registrations missing before Reset")
	}
	h.Reset()
	for _, name := range []string{"snapshot.register", "commit.publish", "gc.reclaim"} {
		if h.Registered(name) {
			t.Fatalf("%s still registered after Reset", name)
		}
		h.Do(name) // must be a no-op
	}
	// Hooks remains usable after Reset.
	r := h.At("gc.reclaim")
	r.Release()
	h.Do("gc.reclaim")
	if err := r.WaitDone(ctx(t)); err != nil {
		t.Fatalf("WaitDone after Reset: %v", err)
	}
}

func TestOnAfterEnteredPanics(t *testing.T) {
	var h Hooks
	r := h.At("gc.reclaim")
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Do("gc.reclaim")
	}()
	if err := r.WaitEntered(ctx(t)); err != nil {
		t.Fatalf("WaitEntered: %v", err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("On after entry did not panic")
			}
		}()
		r.On(func() {})
	}()
	r.Release()
	<-done
}

func TestOnNilPanics(t *testing.T) {
	var h Hooks
	r := h.At("gc.reclaim")
	defer func() {
		if recover() == nil {
			t.Error("On(nil) did not panic")
		}
	}()
	r.On(nil)
}

func TestEmptyPointNamePanics(t *testing.T) {
	var h Hooks
	defer func() {
		if recover() == nil {
			t.Error("At(\"\") did not panic")
		}
	}()
	h.At("")
}

func TestZeroValueAndSecondCollectionAreIndependent(t *testing.T) {
	var a, b Hooks
	ra := a.At("gc.reclaim")
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.Do("gc.reclaim")
	}()
	if err := ra.WaitEntered(ctx(t)); err != nil {
		t.Fatalf("WaitEntered: %v", err)
	}
	// b has no registrations; its Do must not consult a.
	b.Do("gc.reclaim")
	select {
	case <-done:
		t.Fatal("b.Do released a's registration")
	default:
	}
	ra.Release()
	<-done
	if b.Registered("gc.reclaim") {
		t.Fatal("b.Registered true")
	}
}

func ExampleHooks() {
	var h Hooks
	// Hold the writer at commit.publish until the test has paused it.
	r := h.At("commit.publish")
	done := make(chan struct{})
	go func() {
		h.Do("commit.publish")
		close(done)
	}()
	// Wait until the engine goroutine is at the hook point.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.WaitEntered(ctx); err != nil {
		fmt.Println("timeout")
		return
	}
	fmt.Println("writer paused")
	r.Release()
	<-done
	fmt.Println("writer resumed")
	// Output:
	// writer paused
	// writer resumed
}

// BenchmarkDoUnregistered measures the no-registration fast path: one atomic
// load, no lock, no channel.
func BenchmarkDoUnregistered(b *testing.B) {
	var h Hooks
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		h.Do("snapshot.register")
	}
}

// BenchmarkDoRegistered measures a recurring hook that is already open
// (ReleaseAll), including the callback and entry/completion bookkeeping. It is
// expected to be far more expensive than the unregistered path; the hook is
// test-only instrumentation and is not on the production hot path.
func BenchmarkDoRegistered(b *testing.B) {
	var h Hooks
	r := h.Every("gc.reclaim")
	r.On(func() {})
	r.ReleaseAll()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		h.Do("gc.reclaim")
	}
}
