package diffreview

import (
	"errors"
	"fmt"
	"strings"
)

// DiffMode identifies the user-facing comparison source.
type DiffMode string

const (
	DiffLocal  DiffMode = "local"
	DiffStaged DiffMode = "staged"
	DiffLast   DiffMode = "last"
)

// DiffRequest is the complete, Git-independent request for a diff review.
type DiffRequest struct {
	Mode  DiffMode
	Paths []string
}

// ParseDiffArgs parses the small, user-facing /diff grammar. A nil request
// means the caller should open the changed-files picker.
func ParseDiffArgs(args []string) (*DiffRequest, error) {
	if len(args) == 0 {
		return nil, nil
	}
	request := &DiffRequest{Mode: DiffLocal}
	start := 0
	switch strings.ToLower(args[0]) {
	case string(DiffLocal), string(DiffStaged), string(DiffLast):
		request.Mode = DiffMode(strings.ToLower(args[0]))
		start = 1
	case "head":
		return nil, errors.New("/diff HEAD was replaced by /diff last")
	case "--staged", "--cached":
		return nil, fmt.Errorf("/diff %s was replaced by /diff staged", args[0])
	case "--":
		return nil, errors.New("custom Git commands are not supported by /diff; use !git ... instead")
	default:
		if !strings.HasPrefix(args[0], "@") {
			return nil, fmt.Errorf("unknown diff mode %q; use local, staged, or last", args[0])
		}
	}
	if start == len(args) {
		return request, nil
	}
	request.Paths = make([]string, 0, len(args)-start)
	for _, arg := range args[start:] {
		if !strings.HasPrefix(arg, "@") || len(arg) == 1 {
			return nil, errors.New("diff paths must use @path, for example: /diff local @internal/app.go")
		}
		request.Paths = append(request.Paths, arg[1:])
	}
	return request, nil
}

// LabelForRequest is the overlay title for a parsed /diff request.
func LabelForRequest(request DiffRequest) string {
	labels := map[DiffMode]string{
		DiffLocal:  "Local changes",
		DiffStaged: "Staged changes",
		DiffLast:   "Last commit",
	}
	label := labels[request.Mode]
	if len(request.Paths) == 0 {
		return label
	}
	return label + " - " + strings.Join(request.Paths, " ")
}
