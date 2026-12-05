package statestore

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type recorder struct {
	mu    sync.Mutex
	warns []string
	exits []int
}

func (r *recorder) warn(m string) { r.mu.Lock(); r.warns = append(r.warns, m); r.mu.Unlock() }
func (r *recorder) exit(c int)    { r.mu.Lock(); r.exits = append(r.exits, c); r.mu.Unlock() }
func (r *recorder) snapshot() ([]string, []int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.warns...), append([]int{}, r.exits...)
}

func holdStore(api API) *S3Store {
	return NewS3Store(S3Location{Bucket: "b", Prefix: "p/"}, api, S3Options{Holder: "me@host", Warn: func(string) {}})
}

func TestHoldTakesAndReleasesTheLock(t *testing.T) {
	api := NewMemoryAPI()
	store := holdStore(api)
	var r recorder
	handle, err := Hold(store, LockRequest{Command: "state push"}, HoldOptions{Warn: r.warn, Exit: r.exit, Signals: make(chan os.Signal, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if text, ok := api.Text("p/state.lock"); !ok || !strings.Contains(text, `"command":"state push"`) {
		t.Fatalf("lock %q %v", text, ok)
	}
	if _, err := Hold(holdStore(api), LockRequest{Command: "apply"}, HoldOptions{Signals: make(chan os.Signal, 1)}); err == nil || !strings.Contains(err.Error(), "state is locked by me@host") {
		t.Fatalf("a second hold: %v", err)
	}
	handle.Release()
	handle.Release()
	if _, ok := api.Text("p/state.lock"); ok {
		t.Fatal("the lock was kept")
	}
	if warns, _ := r.snapshot(); len(warns) != 0 {
		t.Fatalf("warnings %v", warns)
	}
}

func TestHoldInterruptsOnceThenExits(t *testing.T) {
	api := NewMemoryAPI()
	var r recorder
	signals := make(chan os.Signal, 2)
	handle, err := Hold(holdStore(api), LockRequest{Command: "apply"}, HoldOptions{Warn: r.warn, Exit: r.exit, Signals: signals})
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Release()
	signals <- os.Interrupt
	select {
	case <-handle.Context.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the first interrupt did not end the context")
	}
	if _, exits := r.snapshot(); len(exits) != 0 {
		t.Fatalf("exited early: %v", exits)
	}
	signals <- os.Interrupt
	deadline := time.Now().Add(2 * time.Second)
	for {
		warns, exits := r.snapshot()
		if len(exits) == 1 {
			if exits[0] != 130 || len(warns) != 2 || !strings.HasPrefix(warns[0], "interrupted; finishing the current step") || !strings.HasPrefix(warns[1], "exiting with the lock still held; run `cloudgear state unlock --force`") {
				t.Fatalf("%v %v", warns, exits)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no exit: %v", warns)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestHoldWithLocalStateHoldsNothing(t *testing.T) {
	var exits []int
	handle, err := Hold(nil, LockRequest{Command: "state push"}, HoldOptions{Exit: func(c int) { exits = append(exits, c) }})
	if err != nil {
		t.Fatal(err)
	}
	handle.Release()
	handle.Interrupt()
	if len(exits) != 1 || exits[0] != 130 {
		t.Fatalf("exits %v", exits)
	}
}

type slowAPI struct {
	*MemoryAPI
	block chan struct{}
}

func (s slowAPI) Delete(ctx context.Context, key string, cond Condition) error {
	select {
	case <-s.block:
	case <-ctx.Done():
		return ctx.Err()
	}
	return s.MemoryAPI.Delete(ctx, key, cond)
}

func TestHoldReleaseGivesUpAfterTheTimeout(t *testing.T) {
	api := slowAPI{NewMemoryAPI(), make(chan struct{})}
	var r recorder
	handle, err := Hold(holdStore(api), LockRequest{Command: "apply"}, HoldOptions{Warn: r.warn, ReleaseTimeout: 50 * time.Millisecond, Signals: make(chan os.Signal, 1)})
	if err != nil {
		t.Fatal(err)
	}
	handle.Release()
	warns, _ := r.snapshot()
	if len(warns) != 1 || warns[0] != "lock not released (timed out after 50 ms); run `cloudgear state unlock --force` after checking that no run is active" {
		t.Fatalf("%v", warns)
	}
}

func TestReadLock(t *testing.T) {
	api := NewMemoryAPI()
	store := holdStore(api)
	if _, held, err := store.ReadLock(context.Background()); err != nil || held {
		t.Fatalf("%v %v", held, err)
	}
	api.Set("p/state.lock", "not json")
	if info, held, err := store.ReadLock(context.Background()); err != nil || !held || info != nil {
		t.Fatalf("%v %v %v", info, held, err)
	}
	api.Set("p/state.lock", `{"id":"1","holder":"h","command":"c","since":"s","pid":3}`)
	if info, held, err := store.ReadLock(context.Background()); err != nil || !held || info.Holder != "h" {
		t.Fatalf("%v %v %v", info, held, err)
	}
}

// putHook runs before the first put reaches the bucket: the moment a user can interrupt the lock being taken.
type putHook struct {
	*MemoryAPI
	once sync.Once
	hook func()
}

func (p *putHook) Put(ctx context.Context, key, text string, cond Condition) (string, error) {
	p.once.Do(p.hook)
	time.Sleep(30 * time.Millisecond)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return p.MemoryAPI.Put(ctx, key, text, cond)
}

func TestAnInterruptWhileTakingTheLockDoesNotLeaveItBehind(t *testing.T) {
	signals := make(chan os.Signal, 1)
	api := &putHook{MemoryAPI: NewMemoryAPI(), hook: func() { signals <- os.Interrupt }}
	var r recorder
	_, err := Hold(holdStore(api), LockRequest{Command: "state push"}, HoldOptions{Warn: r.warn, Exit: r.exit, Signals: signals})
	if err == nil || err.Error() != "Interrupted before the command started" {
		t.Fatalf("%v", err)
	}
	if _, ok := api.Text("p/state.lock"); ok {
		t.Fatal("the lock was left behind")
	}
}
