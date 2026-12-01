// SPDX-FileCopyrightText: 2026 tao3k team and Contributors
//
// SPDX-License-Identifier: Apache-2.0 AND LGPL-2.1-or-later

//go:build unix

package composer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadBoundedCommandOutputCapsOversizedStreamAndReapsChild(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Exact limit passes cleanly.
	exact, err := readBoundedCommandOutput(ctx, 16, "sh", "-c", "printf '0123456789abcdef'")
	if err != nil {
		t.Fatalf("expected exact-limit command to succeed, got %v", err)
	}
	if len(exact) != 16 {
		t.Fatalf("expected 16 bytes, got %d", len(exact))
	}

	// Oversized stream (512 KiB vs 4 KiB cap) MUST fail closed with ErrAttachmentTooLarge
	// and kill+reap the producer immediately without buffering all 512 KiB.
	start := time.Now()
	_, err = readBoundedCommandOutput(ctx, 4096, "sh", "-c", "dd if=/dev/zero bs=1024 count=512 2>/dev/null")
	if !errors.Is(err, ErrAttachmentTooLarge) {
		t.Fatalf("expected ErrAttachmentTooLarge for oversized stdout, got %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("oversized child was not killed/reaped promptly: %v", time.Since(start))
	}

	// Context cancellation MUST terminate and reap a stalled clipboard provider promptly.
	cctx, ccancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer ccancel()
	cstart := time.Now()
	_, err = readBoundedCommandOutput(cctx, 4096, "sh", "-c", "sleep 10")
	if err == nil {
		t.Fatalf("expected cancellation error for stalled command")
	}
	if time.Since(cstart) > 3*time.Second {
		t.Fatalf("cancelled child was not reaped promptly: %v", time.Since(cstart))
	}
}

func TestReadBoundedFileEnforcesCap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "clip.png")
	if err := os.WriteFile(path, make([]byte, 2048), 0o600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	if data, err := readBoundedFile(path, 2048); err != nil || len(data) != 2048 {
		t.Fatalf("expected exact-cap file read to succeed, got len=%d err=%v", len(data), err)
	}
	if _, err := readBoundedFile(path, 1024); !errors.Is(err, ErrAttachmentTooLarge) {
		t.Fatalf("expected ErrAttachmentTooLarge for oversized file, got %v", err)
	}
}
