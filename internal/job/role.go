package job

import (
	"fmt"
	"regexp"
	"strings"
)

// Role selects a sub-agent capability profile: a built-in role (explore,
// worker, review) or a custom role defined by an agent spec markdown file
// (see internal/agent/agents and the .phi/agents directories).
type Role string

const (
	// RoleExplore is codebase recon without write/edit (default); bash allowed.
	RoleExplore Role = "explore"
	// RoleWorker may read and write; for scoped, self-contained change blocks.
	RoleWorker Role = "worker"
	// RoleReview is diffs / checks without edits; same tools as explore.
	RoleReview Role = "review"
)

// rolePattern limits custom role names to filesystem- and log-friendly slugs.
var rolePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// ValidRoleName reports whether s is a well-formed role name: the slug shape
// agent spec files must use, so parse-time validation and spawn-time
// normalization agree on what a custom role can be called.
func ValidRoleName(s string) bool {
	return rolePattern.MatchString(s)
}

// ParseRole normalizes a role string: trim and lowercase; empty → explore.
// Built-in roles pass through, and any slug (see rolePattern) is accepted so
// agent spec files can define new roles; spec resolution decides later
// whether that slug actually has a definition.
func ParseRole(s string) (Role, error) {
	role := Role(strings.ToLower(strings.TrimSpace(s)))
	if role == "" {
		return RoleExplore, nil
	}
	if rolePattern.MatchString(string(role)) {
		return role, nil
	}
	return "", fmt.Errorf(
		"%w: invalid role %q (want explore|worker|review or a custom slug like code-reviewer)",
		ErrInvalid,
		s,
	)
}

// NormalizeRole returns explore for empty or malformed roles (legacy meta);
// valid custom slugs pass through so spec files can define new roles.
func NormalizeRole(s string) Role {
	r, err := ParseRole(s)
	if err != nil {
		return RoleExplore
	}
	return r
}
