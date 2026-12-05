package statestore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// StaleHint is what to try when a run died holding the lock.
const StaleHint = "run `cloudgear state unlock --force` after checking that no run is active"

// ReadLock returns the lock holder's information; held is false when there is no lock, and info is nil when the lock
// file cannot be read.
func (s *S3Store) ReadLock(ctx context.Context) (info *LockInfo, held bool, err error) {
	lock, err := s.readLock(ctx)
	if err != nil || lock == nil {
		return nil, false, err
	}
	return lock.info, true, nil
}

// Handle is a lock held for the length of a command.
type Handle struct {
	// Release gives the lock back, within a timeout; it may be called more than once.
	Release func()
	// Context ends when the run is interrupted once (finish the current step, then stop) or when the lock is released.
	Context context.Context
	// Interrupt behaves as if the user pressed Ctrl-C.
	Interrupt func()
}

// HoldOptions are for tests: they replace the process's signals, warnings and exit.
type HoldOptions struct {
	Warn           func(message string)
	Exit           func(code int)
	ReleaseTimeout time.Duration
	Signals        chan os.Signal
}

// Hold takes the state lock and watches for interrupts, as holdLock in src/deploy/state-store.ts does. A nil store (local
// state) holds nothing.
func Hold(store *S3Store, request LockRequest, options HoldOptions) (*Handle, error) {
	warn := options.Warn
	if warn == nil {
		warn = func(message string) { fmt.Fprintf(os.Stderr, "cloudgear: %s\n", message) }
	}
	exit := options.Exit
	if exit == nil {
		exit = os.Exit
	}
	ctx, cancel := context.WithCancel(context.Background())
	if store == nil {
		return &Handle{Release: cancel, Context: ctx, Interrupt: func() { exit(130) }}, nil
	}
	timeout := options.ReleaseTimeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	var mu sync.Mutex
	var release Release
	interrupts := 0
	interrupt := func() {
		mu.Lock()
		interrupts++
		first, held := interrupts == 1, release != nil
		mu.Unlock()
		if first {
			cancel()
			warn("interrupted; finishing the current step and releasing the lock (interrupt again to exit at once)")
			return
		}
		if held {
			warn("exiting with the lock still held; " + StaleHint)
		} else {
			warn("exiting while the lock was being taken; if the state stays locked, " + StaleHint)
		}
		exit(130)
	}
	signals := options.Signals
	if signals == nil {
		signals = make(chan os.Signal, 4)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-signals:
				interrupt()
			case <-done:
				return
			}
		}
	}()
	var detach sync.Once
	stop := func() {
		detach.Do(func() {
			if options.Signals == nil {
				signal.Stop(signals)
			}
			close(done)
		})
	}
	// Taking the lock is not cancelled by an interrupt: it finishes, and is released at once if the user gave up.
	taken, err := store.Lock(context.Background(), request)
	if err != nil {
		stop()
		cancel()
		return nil, err
	}
	mu.Lock()
	release = taken
	mu.Unlock()
	var once sync.Once
	handle := &Handle{Context: ctx, Interrupt: interrupt}
	handle.Release = func() {
		defer cancel()
		stop()
		once.Do(func() {
			releaseCtx, stopTimer := context.WithTimeout(context.Background(), timeout)
			defer stopTimer()
			if err := taken(releaseCtx); err != nil {
				message := err.Error()
				if errors.Is(err, context.DeadlineExceeded) {
					message = fmt.Sprintf("timed out after %d ms", timeout.Milliseconds())
				}
				warn(fmt.Sprintf("lock not released (%s); %s", message, StaleHint))
			}
		})
	}
	if ctx.Err() != nil {
		handle.Release()
		return nil, errors.New("Interrupted before the command started")
	}
	return handle, nil
}
