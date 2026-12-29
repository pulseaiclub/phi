package specmode

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

const (
	SubmitToolName            = "submit_spec"
	ControlSpecReviewRequired = "spec_review_required"
)

func SubmitTool(workspaceRoot string, now func() time.Time) tooldef.Tool {
	return tooldef.NewTool(
		tooldef.WithDefinition(core.ToolDefinition{
			Name:        SubmitToolName,
			Description: "Save the completed implementation spec and stop for user review before implementation.",
			Params: &core.FunctionParameters{
				Type: "object",
				Properties: core.Object{
					"title": core.Object{"type": "string", "description": "Short 3-6 word title for the spec."},
					"plan":  core.Object{"type": "string", "description": "Complete Markdown implementation spec."},
				},
				Required: []string{"title", "plan"},
			},
		}),
		tooldef.WithDetail(func(args map[string]string) string { return strings.TrimSpace(args["title"]) }),
		tooldef.WithHandler(func(_ context.Context, args map[string]string) (tooldef.Result, error) {
			for key := range args {
				if key != "title" && key != "plan" {
					return tooldef.Result{}, fmt.Errorf(
						"submit_spec: unknown argument %q; expected title and plan",
						key,
					)
				}
			}
			saved, err := SaveDraft(SaveOptions{
				WorkspaceRoot: workspaceRoot,
				Title:         args["title"],
				Plan:          args["plan"],
				Now:           now,
			})
			if err != nil {
				return tooldef.Result{}, fmt.Errorf("submit_spec: %w", err)
			}
			output := "Spec saved for review: " + saved.RelativePath
			return tooldef.Result{
				Content: output,
				Output:  output,
				Detail:  saved.RelativePath,
				Control: &tooldef.Control{
					Kind: ControlSpecReviewRequired,
					Values: map[string]string{
						"spec_id":        saved.ID,
						"spec_title":     saved.Title,
						"spec_file_path": saved.Path,
						"relative_path":  saved.RelativePath,
					},
				},
			}, nil
		}),
	)
}
