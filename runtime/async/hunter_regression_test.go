// SPDX-FileCopyrightText: 2026 tao3k team and Contributors
//
// SPDX-License-Identifier: Apache-2.0 AND LGPL-2.1-or-later

package async

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFencedLaneRecordsWorkerErrorsWithoutSilentSwallow(t *testing.T) {
	sentinel := errors.New("backend unavailable")
	var (
		mu         sync.Mutex
		observedEp uint64
		observed   error
		done       = make(chan struct{}, 1)
	)
	lane := NewFencedLane[string, string](
		func(_ context.Context, _ string) (string, error) {
			return "", sentinel
		},
		func(_ uint64, _ string) {
			t.Errorf("onCommit must not fire on worker error")
		},
	)
	lane.SetOnError(func(epoch uint64, err error) {
		mu.Lock()
		observedEp = epoch
		observed = err
		mu.Unlock()
		select {
		case done <- struct{}{}:
		default:
		}
	})

	ep := lane.Submit("req-1")
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for FencedLane onError callback")
	}
	lane.Close()

	if lane.AppliedEpoch() != 0 {
		t.Fatalf("AppliedEpoch = %d, want 0 after worker error", lane.AppliedEpoch())
	}
	if lane.ErrCount() != 1 {
		t.Fatalf("ErrCount = %d, want 1", lane.ErrCount())
	}
	if !errors.Is(lane.LastError(), sentinel) {
		t.Fatalf("LastError = %v, want wrapped %v", lane.LastError(), sentinel)
	}
	mu.Lock()
	defer mu.Unlock()
	if observedEp != ep || !errors.Is(observed, sentinel) {
		t.Fatalf("onError received (ep=%d, err=%v), want (ep=%d, wrapped %v)", observedEp, observed, ep, sentinel)
	}
}

func TestFencedLanePanicSurfacesTypedErrorAndCloseWithContextBoundsDrain(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	lane := NewFencedLane[string, string](
		func(_ context.Context, req string) (string, error) {
			if req == "panic" {
				panic("boom-worker")
			}
			close(started)
			<-release
			return "ok", nil
		},
		nil,
	)

	panicDone := make(chan error, 1)
	lane.SetOnError(func(_ uint64, err error) {
		select {
		case panicDone <- err:
		default:
		}
	})
	lane.Submit("panic")
	select {
	case perr := <-panicDone:
		if perr == nil || !strings.Contains(perr.Error(), "boom-worker") {
			t.Fatalf("expected typed panic error containing boom-worker, got %v", perr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for panic onError callback")
	}
	if lane.PanicCount() != 1 || lane.ErrCount() != 1 {
		t.Fatalf("got PanicCount=%d ErrCount=%d, want 1, 1", lane.PanicCount(), lane.ErrCount())
	}

	// Block worker and verify CloseWithContext returns DeadlineExceeded without hanging.
	lane.Submit("block")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for blocking worker to start")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := lane.CloseWithContext(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("CloseWithContext = %v, want context.DeadlineExceeded", err)
	}
	close(release)
	if err := lane.CloseWithContext(context.Background()); err != nil {
		t.Fatalf("final CloseWithContext after worker release failed: %v", err)
	}
}

func TestPermitPoolAbandonQueuedPreventsPermanentCapacityLeak(t *testing.T) {
	pool := NewPermitPool(2, 2)

	// Repeatedly fill the pool to capacity and abandon while still Queued.
	// Without Queued -> Done (AbandonQueued), the 3rd Admit would permanently fail with ErrPoolOverloaded.
	for round := 0; round < 20; round++ {
		id1, err := pool.Admit()
		if err != nil {
			t.Fatalf("round %d admit #1 failed: %v", round, err)
		}
		id2, err := pool.Admit()
		if err != nil {
			t.Fatalf("round %d admit #2 failed: %v", round, err)
		}
		if _, err := pool.Admit(); !errors.Is(err, ErrPoolOverloaded) {
			t.Fatalf("round %d expected ErrPoolOverloaded at ceiling, got %v", round, err)
		}
		if !pool.AbandonQueued(id1) {
			t.Fatalf("round %d AbandonQueued(%d) returned false", round, id1)
		}
		if pool.AbandonQueued(id1) {
			t.Fatalf("round %d duplicate AbandonQueued(%d) must return false", round, id1)
		}
		if !pool.AbandonQueued(id2) {
			t.Fatalf("round %d AbandonQueued(%d) returned false", round, id2)
		}
		admitted, queued := pool.Stats()
		if admitted != 0 || queued != 0 {
			t.Fatalf("round %d leaked capacity: admitted=%d queued=%d", round, admitted, queued)
		}
	}
	if pool.Rotations() == 0 {
		t.Fatalf("expected at least 1 quiescent map rotation after 40 abandoned permits")
	}

	// AbandonQueued MUST refuse a Running permit (preserves Cleanup/Drain ownership).
	id, err := pool.Admit()
	if err != nil {
		t.Fatalf("final Admit failed: %v", err)
	}
	if !pool.Start(id) {
		t.Fatalf("Start(%d) failed", id)
	}
	if pool.AbandonQueued(id) {
		t.Fatalf("AbandonQueued(%d) must refuse PermitRunning", id)
	}
	if !pool.BeginCancelCleanup(id) || !pool.Drain(id) {
		t.Fatalf("running permit must still cleanly transition Running -> Cleanup -> Drain")
	}
}
