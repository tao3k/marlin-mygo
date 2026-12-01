// SPDX-FileCopyrightText: 2026 tao3k team and Contributors
//
// SPDX-License-Identifier: Apache-2.0 AND LGPL-2.1-or-later

package async

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
)

// FencedLane is a bounded, generation-fenced coalescing async executor:
//   - Single-slot latest-wins coalescing prevents mailbox floods under bursts.
//   - Every Submit advances a monotonic epoch and cancels stale in-flight work.
//   - Completions carrying epoch < activeEpoch are deterministically dropped.
type FencedLane[Req, Res any] struct {
	mu           sync.Mutex
	activeEpoch  atomic.Uint64
	appliedEpoch atomic.Uint64
	panicCount   atomic.Uint64
	errCount     atomic.Uint64
	lastErr      error
	hasPending   bool
	pendingReq   Req
	pendingEpoch uint64
	running      bool
	cancelRun    context.CancelFunc
	closed       bool
	drained      chan struct{}
	worker       func(ctx context.Context, req Req) (Res, error)
	onCommit     func(epoch uint64, res Res)
	onError      func(epoch uint64, err error)
}

// NewFencedLane constructs a FencedLane backed by worker and onCommit.
func NewFencedLane[Req, Res any](
	worker func(ctx context.Context, req Req) (Res, error),
	onCommit func(epoch uint64, res Res),
) *FencedLane[Req, Res] {
	return &FencedLane[Req, Res]{
		worker:   worker,
		onCommit: onCommit,
	}
}

// Submit enqueues req under a fresh monotonic epoch, coalescing any queued
// request (latest-wins) and cancelling stale in-flight work.
func (l *FencedLane[Req, Res]) Submit(req Req) uint64 {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return 0
	}
	ep := l.activeEpoch.Add(1)
	l.pendingReq = req
	l.pendingEpoch = ep
	l.hasPending = true
	if l.cancelRun != nil {
		l.cancelRun()
	}
	if !l.running {
		l.running = true
		l.drained = make(chan struct{})
		go l.runLoop()
	}
	l.mu.Unlock()
	return ep
}

// AdvanceEpoch bumps the active epoch directly (e.g. on an immediate user
// interaction) so any older in-flight async completion is dropped.
func (l *FencedLane[Req, Res]) AdvanceEpoch() uint64 {
	l.mu.Lock()
	ep := l.activeEpoch.Add(1)
	l.appliedEpoch.Store(ep)
	if l.cancelRun != nil {
		l.cancelRun()
	}
	l.mu.Unlock()
	return ep
}

// ActiveEpoch returns the highest issued epoch.
func (l *FencedLane[Req, Res]) ActiveEpoch() uint64 { return l.activeEpoch.Load() }

// AppliedEpoch returns the highest committed epoch.
func (l *FencedLane[Req, Res]) AppliedEpoch() uint64 { return l.appliedEpoch.Load() }

// PanicCount returns the number of recovered worker panics safely contained by runLoop.
func (l *FencedLane[Req, Res]) PanicCount() uint64 { return l.panicCount.Load() }

// ErrCount returns the number of worker errors (including recovered panics) observed by runLoop.
func (l *FencedLane[Req, Res]) ErrCount() uint64 { return l.errCount.Load() }

// LastError returns the most recent worker error or panic error observed by runLoop.
func (l *FencedLane[Req, Res]) LastError() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastErr
}

// SetOnError installs an explicit failure observer invoked outside l.mu whenever
// a worker returns an error or panics, preventing silent error erasure.
func (l *FencedLane[Req, Res]) SetOnError(fn func(epoch uint64, err error)) {
	l.mu.Lock()
	l.onError = fn
	l.mu.Unlock()
}

// Close cancels in-flight work, rejects future submissions, and waits for drain.
func (l *FencedLane[Req, Res]) Close() {
	_ = l.CloseWithContext(context.Background())
}

// CloseWithContext cancels in-flight work, rejects future submissions, and waits
// for drain up to ctx completion, returning ctx.Err() if drain does not finish in time.
func (l *FencedLane[Req, Res]) CloseWithContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	l.mu.Lock()
	if l.closed {
		ch := l.drained
		l.mu.Unlock()
		if ch == nil {
			return nil
		}
		select {
		case <-ch:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	l.closed = true
	l.hasPending = false
	if l.cancelRun != nil {
		l.cancelRun()
	}
	ch := l.drained
	l.mu.Unlock()
	if ch == nil {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *FencedLane[Req, Res]) invokeWorkerSafe(ctx context.Context, req Req) (res Res, err error, panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			l.panicCount.Add(1)
			err = fmt.Errorf("fenced_lane: worker panic: %v", r)
			panicked = true
		}
	}()
	res, err = l.worker(ctx, req)
	return res, err, false
}

func (l *FencedLane[Req, Res]) runLoop() {
	defer func() {
		l.mu.Lock()
		l.running = false
		l.cancelRun = nil
		ch := l.drained
		l.mu.Unlock()
		if ch != nil {
			close(ch)
		}
	}()
	for {
		l.mu.Lock()
		if l.closed || !l.hasPending {
			l.mu.Unlock()
			return
		}
		req := l.pendingReq
		ep := l.pendingEpoch
		l.hasPending = false
		ctx, cancel := context.WithCancel(context.Background())
		l.cancelRun = cancel
		l.mu.Unlock()

		res, err, panicked := l.invokeWorkerSafe(ctx, req)
		cancel()

		if panicked || err != nil {
			l.errCount.Add(1)
			wrapped := err
			if !panicked {
				wrapped = fmt.Errorf("fenced_lane: worker epoch %d: %w", ep, err)
			}
			l.mu.Lock()
			l.lastErr = wrapped
			errCb := l.onError
			l.mu.Unlock()
			if errCb != nil {
				errCb(ep, wrapped)
			}
			continue
		}
		l.mu.Lock()
		if !l.closed && ep == l.activeEpoch.Load() && ep > l.appliedEpoch.Load() {
			l.appliedEpoch.Store(ep)
			cb := l.onCommit
			l.mu.Unlock()
			if cb != nil {
				cb(ep, res)
			}
			continue
		}
		l.mu.Unlock()
	}
}
