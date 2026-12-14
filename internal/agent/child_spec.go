package agent

import (
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// ChildSpec is the resolved capability profile a child engine runs with:
// concrete tools plus closing instructions appended to its prompt. The
// manifest resolution happened at spawn; see specialist.SpecTools.
type ChildSpec struct {
	Name  string
	Tools []tooldef.Tool
	Hint  string
}
