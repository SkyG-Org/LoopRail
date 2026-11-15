package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// KindSlots caps the steps of each kind running at once across every
// process that names the same folder, so the runs of one home share them.
// A running step holds a lock on one of <dir>/<kind>/slot-<n>.lock, with n
// below its process's limit, so processes started with different limits
// share the lower slots. A lock goes with its process, so a run that dies
// gives its slots back.
type KindSlots struct {
	Dir    string
	Limits map[string]int
	// Poll is how often a step waiting for a slot tries again.
	Poll time.Duration
}

const kindSlotPoll = 250 * time.Millisecond

func kindSlotPath(dir, kind string, n int) string {
	return filepath.Join(dir, kind, fmt.Sprintf("slot-%d.lock", n))
}

// Acquire waits for a slot of kind and returns the function that gives it
// back. waiting, when not nil, is called once if the step has to wait. A
// kind with no limit, or "", takes no slot.
func (k *KindSlots) Acquire(ctx context.Context, kind string, waiting func(max int)) (func(), error) {
	if k == nil || kind == "" || k.Limits[kind] < 1 {
		return func() {}, nil
	}
	max := k.Limits[kind]
	if err := os.MkdirAll(filepath.Join(k.Dir, kind), 0o755); err != nil {
		return nil, fmt.Errorf("the %s slots: %w", kind, err)
	}
	var timer *time.Timer
	for {
		f, err := k.take(kind, max)
		if err != nil {
			return nil, fmt.Errorf("taking a %s slot: %w", kind, err)
		}
		if f != nil {
			return func() { f.Close() }, nil
		}
		if timer == nil {
			if waiting != nil {
				waiting(max)
			}
			timer = time.NewTimer(k.poll())
			defer timer.Stop()
		} else {
			timer.Reset(k.poll())
		}
		select {
		case <-timer.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (k *KindSlots) poll() time.Duration {
	if k.Poll > 0 {
		return k.Poll
	}
	return kindSlotPoll
}

func (k *KindSlots) take(kind string, max int) (*os.File, error) {
	for n := range max {
		f, err := os.OpenFile(kindSlotPath(k.Dir, kind, n), os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			return nil, err
		}
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			return f, nil
		}
		f.Close()
	}
	return nil, nil
}

// Running counts the slots of kind below max that some step holds.
func (k *KindSlots) Running(kind string, max int) int {
	held := 0
	for n := range max {
		f, err := os.Open(kindSlotPath(k.Dir, kind, n))
		if err != nil {
			continue
		}
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			held++
		}
		f.Close()
	}
	return held
}
