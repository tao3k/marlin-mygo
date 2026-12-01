// SPDX-FileCopyrightText: 2026 tao3k team and Contributors
//
// SPDX-License-Identifier: Apache-2.0 AND LGPL-2.1-or-later

package pluginhost

import (
	"errors"
	"fmt"
	"testing"
)

func TestExecutionBreakerCancelLeaseIgnoresUnknownIDsAndRevokesActiveLease(t *testing.T) {
	breaker := NewExecutionBreaker(10, nil)

	// Cancelling unknown/empty IDs must NOT pollute consumedLeases unboundedly.
	breaker.CancelLease("")
	for i := 0; i < 200; i++ {
		breaker.CancelLease(fmt.Sprintf("forged-unknown-%d", i))
	}
	breaker.mu.Lock()
	polluted := len(breaker.consumedLeases)
	breaker.mu.Unlock()
	if polluted != 0 {
		t.Fatalf("consumedLeases polluted by %d unknown CancelLease calls, want 0", polluted)
	}

	// Active lease cancellation MUST revoke the lease and block commit.
	lease, err := breaker.AcquireToolLease("agent-1", "workspace_search")
	if err != nil {
		t.Fatalf("AcquireToolLease failed: %v", err)
	}
	breaker.CancelLease(lease.ID)
	if err := breaker.CommitToolEffect(lease); !errors.Is(err, ErrLeaseAlreadyConsumed) {
		t.Fatalf("CommitToolEffect after CancelLease = %v, want ErrLeaseAlreadyConsumed", err)
	}
}
