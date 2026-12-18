//go:build !((darwin || linux) && (amd64 || arm64))

package bashtool

import (
	"context"
	"errors"
	"os/exec"

	gr "github.com/pulseaiclub/gr"
)

func runNativeShell(ctx context.Context, command string, onChunk func(string)) (gr.Result, error) {
	cmd, err := buildShellCommand(ctx, command)
	if err != nil {
		return gr.Result{}, err
	}
	output := &shellOutputWriter{cb: newCappedBuffer(BashMaxCollectBytes), onChunk: onChunk}
	cmd.Stdout = output
	cmd.Stderr = output
	waitErr := cmd.Run()
	result := gr.Result{Output: output.Collected()}
	if errors.Is(ctx.Err(), context.Canceled) {
		result.Cancelled = true
		return result, nil
	}
	if waitErr == nil {
		code := 0
		result.ExitCode = &code
		return result, nil
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](waitErr); ok {
		code := exitErr.ExitCode()
		result.ExitCode = &code
		return result, nil
	}
	return result, waitErr
}
