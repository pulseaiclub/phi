package readtool

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/mcp"
	"github.com/pulseaiclub/phi/internal/skills"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
	"github.com/pulseaiclub/phi/internal/util"
)

const (
	readDefaultMaxLines = 1000
	readDefaultMaxBytes = 50 * 1024
	readMaxFileBytes    = 8 << 20 // 8 MiB
)

var readDescription = fmt.Sprintf(`Read a file and return its contents with an @file path header.

Pass the file path; use offset (1-based) and limit to paginate. Body lines are
N|content — quote the content in edit payloads, not the N| prefix.
Output body is capped at %d lines and %d KiB per call.
Read skills://<name> for SKILL.md or skills://<name>/<file> for a bundled file.
Use the filesystem path in the @file header for shell commands.
Also reads MCP tool definitions: path mcp://<server>/tools/<tool> returns a
compact parameter summary — read before calling a tool with write.`,
	readDefaultMaxLines, readDefaultMaxBytes/1024)

// ReadTool reads files, skill resources from skillPaths, and MCP schemas via pool.
func ReadTool(pool *mcp.Pool, skillPaths ...string) tooldef.Tool {
	return tooldef.NewTool(
		tooldef.WithDefinition(core.ToolDefinition{
			Name:        "read",
			Description: readDescription,
			Params: &core.FunctionParameters{
				Type: "object",
				Properties: core.Object{
					"path": core.Object{
						"type":        "string",
						"description": "File path, skills://<name>[/file], or mcp://<server>/tools/<tool>. Example: src/main.go",
					},
					"offset": core.Object{
						"type":        "integer",
						"description": "First line to return, 1-based. Example: 11",
					},
					"limit": core.Object{
						"type":        "integer",
						"description": fmt.Sprintf("Maximum lines to return; capped at %d.", readDefaultMaxLines),
					},
				},
				Required: []string{"path"},
			},
			Readable: true,
		}),
		tooldef.WithDetail(readDetail),
		tooldef.WithHandler(func(ctx context.Context, in readInput) (tooldef.Result, error) {
			return runRead(ctx, pool, in, skillPaths...)
		}),
	)
}

func readDetail(in readInput) string {
	return strings.TrimSpace(in.Path)
}

type readInput struct {
	Path   string `json:"path"`
	Limit  int    `json:"limit,omitempty"`
	Offset int    `json:"offset,omitempty"`
}

func runRead(ctx context.Context, pool *mcp.Pool, in readInput, skillPaths ...string) (tooldef.Result, error) {
	path := strings.TrimSpace(in.Path)
	if path == "" {
		return tooldef.Result{}, errors.New("path is required")
	}

	if target, err := tooldef.ParseMCPTarget(path); err != nil {
		return tooldef.Result{}, err
	} else if target != nil {
		body, err := tooldef.MCPRead(ctx, pool, target)
		if err != nil {
			return tooldef.Result{}, err
		}
		return tooldef.Result{Content: body, Detail: path, Output: body}, nil
	}

	if err := ctx.Err(); err != nil {
		return tooldef.Result{}, err
	}
	f, err := openFile(ctx, path, skillPaths)
	if err != nil {
		return tooldef.Result{}, err
	}
	defer f.Close()

	raw, err := readFile(f)
	if err != nil {
		return tooldef.Result{}, err
	}
	text := util.NormalizeLF(string(raw))
	filePath := tooldef.RelToCwd(ctx, f.Name())
	header := "@file " + filePath
	detail := filePath
	if skills.IsURL(path) {
		detail = path
	}

	startLine := in.Offset
	startLine = max(startLine, 1)
	limit := in.Limit
	if limit <= 0 || limit > readDefaultMaxLines {
		limit = readDefaultMaxLines
	}

	lines := strings.Split(text, "\n")
	if text == "" {
		out := header + "\n(empty file)"
		return tooldef.Result{Content: out, Detail: detail, Output: out}, nil
	}
	// A trailing newline ends the last line, it does not start another one, so
	// drop the empty element Split leaves behind. Kept, it inflates the line
	// count by one and renders a phantom "N|" row that no file content backs.
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	var (
		b         strings.Builder
		collected int
		bytesN    int
	)
	b.WriteString(header)
	b.WriteByte('\n')

	// An offset past the end matched nothing; say so instead of returning a
	// bare header the caller cannot tell apart from an empty file.
	if startLine > len(lines) {
		noun := "lines"
		if len(lines) == 1 {
			noun = "line"
		}
		fmt.Fprintf(&b, "(offset %d is past the last line; this file has %d %s)\n", startLine, len(lines), noun)
		out := b.String()
		return tooldef.Result{Content: out, Detail: detail, Output: out}, nil
	}

	for lineNo := startLine; lineNo <= len(lines); lineNo++ {
		select {
		case <-ctx.Done():
			return tooldef.Result{}, ctx.Err()
		default:
		}
		line := lines[lineNo-1]
		if bytesN+len(line)+1 > readDefaultMaxBytes {
			fmt.Fprintf(&b, "\n... truncated at %d bytes. Next offset: %d\n", readDefaultMaxBytes, lineNo)
			break
		}
		fmt.Fprintf(&b, "%d|%s\n", lineNo, line)
		bytesN += len(line) + 1
		collected++
		if collected >= limit {
			if lineNo < len(lines) {
				fmt.Fprintf(&b, "... truncated at %d lines. Next offset: %d\n", limit, lineNo+1)
			}
			break
		}
	}

	out := b.String()
	return tooldef.Result{Content: out, Detail: detail, Output: out}, nil
}

func openFile(ctx context.Context, path string, skillPaths []string) (*os.File, error) {
	if skills.IsURL(path) {
		return skills.OpenURL(skills.LoadAll(skillPaths), path)
	}
	path, err := tooldef.ResolveToCwd(ctx, path)
	if err != nil {
		return nil, err
	}
	return os.Open(path)
}

func readFile(f *os.File) ([]byte, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() <= readMaxFileBytes {
		// The file may grow after Stat or report no size at all.
		raw, err := io.ReadAll(io.LimitReader(f, readMaxFileBytes+1))
		if err != nil || len(raw) <= readMaxFileBytes {
			return raw, err
		}
	}
	return nil, fmt.Errorf("file %s exceeds the %d-byte read limit", f.Name(), readMaxFileBytes)
}
