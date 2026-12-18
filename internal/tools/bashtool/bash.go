package bashtool

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

const (
	bashDefaultTimeout = 300
)

var bashDescription = `Run a shell command and return combined stdout/stderr.

Use for build, test, git, and OS tasks that read/ls/find/grep/edit/write cannot
do. Do not use for cat, head, tail, ls(1), find(1), grep, or rg — those have dedicated
tools. Large output is truncated with the retained output written to a temp file.`

// BashTool returns the bash tool definition + handler.
func BashTool() tooldef.Tool {
	return tooldef.NewTool(
		tooldef.WithDefinition(core.ToolDefinition{
			Name:        "bash",
			Description: bashDescription,
			Params: &core.FunctionParameters{
				Type: "object",
				Properties: core.Object{
					"command": core.Object{
						"type":        "string",
						"description": "Shell command to run. Example: go test ./...",
					},
					"timeout": core.Object{
						"type":        "integer",
						"description": "Timeout in seconds, 1-3600. Example: 120 (default: 300).",
					},
				},
				Required: []string{"command"},
			},
		}),
		tooldef.WithDetail(bashDetail),
		tooldef.WithHandler(runBash),
	)
}

func bashDetail(in bashInput) string {
	return strings.TrimSpace(in.Command)
}

type bashInput struct {
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

func runBash(ctx context.Context, in bashInput) (tooldef.Result, error) {
	cmd := strings.TrimSpace(in.Command)
	if cmd == "" {
		return tooldef.Result{}, errors.New("empty command")
	}

	timeout := in.Timeout
	if timeout <= 0 {
		timeout = bashDefaultTimeout
	}
	if timeout > 3600 {
		timeout = 3600
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	cb := newCappedBuffer(BashMaxCollectBytes)
	result, err := runNativeShell(ctx, cmd, nil)
	_, _ = cb.WriteString(result.Output)
	if result.Cancelled || result.TimedOut {
		out := "(no output)"
		if ctx.Err() != nil {
			return tooldef.Result{
				Content: out + "\n(command canceled or timed out)",
				Detail:  cmd,
				Output:  out + "\n(command canceled or timed out)",
			}, nil
		}
	}

	out := formatBashOutput(cb.String(), cb.Truncated())
	if strings.TrimSpace(out) == "" {
		out = "(no output)"
	}

	content := out
	if err != nil {
		if ctx.Err() != nil {
			content = out + "\n(command canceled or timed out)"
		} else {
			content = fmt.Sprintf("%s\n(exit error: %v)", out, err)
		}
	} else if result.ExitCode != nil && *result.ExitCode != 0 {
		content = fmt.Sprintf("%s\n(exit error: exit status %d)", out, *result.ExitCode)
	}
	return tooldef.Result{Content: content, Detail: cmd, Output: content}, nil
}
