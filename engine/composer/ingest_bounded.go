// SPDX-FileCopyrightText: 2026 tao3k team and Contributors
//
// SPDX-License-Identifier: Apache-2.0 AND LGPL-2.1-or-later

package composer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
)

// readBoundedCommandOutput runs an external clipboard/picker command and reads
// stdout through a fail-closed pipe capped at maxBytes+1 bytes. If output
// exceeds maxBytes, the child process is immediately killed and reaped and
// ErrAttachmentTooLarge is returned without buffering the remainder in memory.
func readBoundedCommandOutput(ctx context.Context, maxBytes int, name string, args ...string) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, fmt.Errorf("%w (non-positive byte limit %d)", ErrAttachmentTooLarge, maxBytes)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("composer: stdout pipe for %s: %w", name, err)
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("composer: start %s: %w", name, err)
	}

	data, readErr := io.ReadAll(io.LimitReader(stdout, int64(maxBytes)+1))
	if len(data) > maxBytes {
		// Terminate and reap immediately so an oversized clipboard provider cannot
		// block on a full pipe or leave a zombie child behind.
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = stdout.Close()
		_ = cmd.Wait()
		return nil, fmt.Errorf("%w (%s > %s)", ErrAttachmentTooLarge, FormatByteSize(len(data)), FormatByteSize(maxBytes))
	}

	waitErr := cmd.Wait()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, fmt.Errorf("composer: %s cancelled: %w", name, ctxErr)
	}
	if readErr != nil {
		return nil, fmt.Errorf("composer: read %s stdout: %w", name, readErr)
	}
	if waitErr != nil {
		return nil, waitErr
	}
	return data, nil
}

// readBoundedFile reads a temporary clipboard file with a fail-closed limit of
// maxBytes+1 bytes so oversized clipboard payloads cannot exhaust host memory.
func readBoundedFile(path string, maxBytes int) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, fmt.Errorf("%w (non-positive byte limit %d)", ErrAttachmentTooLarge, maxBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("%w (%s > %s)", ErrAttachmentTooLarge, FormatByteSize(len(data)), FormatByteSize(maxBytes))
	}
	return data, nil
}

func isAttachmentOversizeErr(err error) bool {
	return errors.Is(err, ErrAttachmentTooLarge)
}
