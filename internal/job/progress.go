package job

import "time"

// Progress is a structured live update from a running job (UI overlay, not LLM context).
type Progress struct {
	JobID           string
	ParentToolUseID string // parent agent tool_use id when known
	ToolUseID       string
	Name            string
	Status          string // session.ToolStatus.String(); decode with session.ParseToolStatus
	Detail          string
	JobStatus       Status // terminal job lifecycle update; empty for tool progress
	Result          string
	Error           string
	Role            Role // job role, so the UI can group agents without reading meta
	Time            time.Time
}
