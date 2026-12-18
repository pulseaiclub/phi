//go:build (darwin || linux) && (amd64 || arm64)

package bashtool

import (
	"context"
	"strings"

	gr "github.com/pulseaiclub/gr"

	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

func nativeShellEnv() map[string]string {
	env := make(map[string]string)
	for _, entry := range shellEnv() {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			env[key] = value
		}
	}
	return env
}

func runNativeShell(ctx context.Context, command string, onChunk func(string)) (gr.Result, error) {
	cwd, _ := tooldef.Cwd(ctx)
	shell := gr.New()
	defer shell.Close()
	return shell.Run(ctx, gr.RunOptions{
		Command: command,
		Cwd:     cwd,
		Env:     nativeShellEnv(),
		OnChunk: onChunk,
	})
}
