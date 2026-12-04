package ui

import "strings"

// Kind is the severity of a toast, ordered so that a minimum level is a plain
// comparison (see MinLevel).
type Kind uint8

const (
	// Info is the default for any level a host does not recognize: an
	// unparseable toast is still a toast.
	Info Kind = iota
	Warning
	Error
)

// ParseKind normalises a wire level ("warn", "Error", "", …) to a Kind.
func ParseKind(level string) Kind {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "warn", "warning":
		return Warning
	case "err", "error", "fatal":
		return Error
	default:
		return Info
	}
}

// String returns the canonical wire spelling of the kind.
func (k Kind) String() string {
	switch k {
	case Warning:
		return "warning"
	case Error:
		return "error"
	default:
		return "info"
	}
}
