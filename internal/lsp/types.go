package lsp

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Location is one navigation answer: an absolute file path and the range of
// the hit inside it.
type Location struct {
	Path  string `json:"path"`
	Range Range  `json:"range"`
}

// Severity ranks a diagnostic, mirroring the protocol's numbers.
type Severity int

const (
	SeverityError   Severity = 1
	SeverityWarning Severity = 2
	SeverityInfo    Severity = 3
	SeverityHint    Severity = 4
)

// String renders the severity for logs and transcripts.
func (s Severity) String() string {
	switch s {
	case SeverityError:
		return "error"
	case SeverityWarning:
		return "warning"
	case SeverityInfo:
		return "info"
	case SeverityHint:
		return "hint"
	default:
		return "severity"
	}
}

// Diagnostic is one compiler or linter finding a server published for a file.
// Range uses phi's 1-based positions. Columns arrive without line text, so
// they are exact for UTF-8 servers and approximate for UTF-16/32 servers on
// non-ASCII lines; the line number is always exact.
type Diagnostic struct {
	Range    Range    `json:"range"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	Source   string   `json:"source,omitempty"`
	Code     string   `json:"code,omitempty"`
}

// String renders one transcript-ready line: "line:col: message [source] [code]".
// Severity stays off the line; callers rank and color by the field.
func (d Diagnostic) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d:%d: %s", d.Range.Start.Line, d.Range.Start.Column, d.Message)
	for _, part := range []string{d.Source, d.Code} {
		if part != "" {
			fmt.Fprintf(&b, " [%s]", part)
		}
	}
	return b.String()
}

// wireDiagRaw is the protocol diagnostic with the fields phi reads. Severity
// defaults to error when a server omits it, and code arrives as number or
// string depending on the server.
type wireDiagRaw struct {
	Range    wireRange       `json:"range"`
	Severity int             `json:"severity"`
	Code     json.RawMessage `json:"code,omitempty"`
	Source   string          `json:"source,omitempty"`
	Message  string          `json:"message"`
}

// toDiagnostic converts into phi's 1-based shape.
func (w wireDiagRaw) toDiagnostic() Diagnostic {
	sev := Severity(w.Severity)
	if sev < SeverityError || sev > SeverityHint {
		sev = SeverityError
	}
	return Diagnostic{
		Range: Range{
			Start: fromWireUnresolved(w.Range.Start),
			End:   fromWireUnresolved(w.Range.End),
		},
		Severity: sev,
		Message:  w.Message,
		Source:   w.Source,
		Code:     w.codeString(),
	}
}

// codeString normalizes the diagnostic code: servers send numbers or strings,
// and null means none.
func (w wireDiagRaw) codeString() string {
	s := strings.Trim(string(w.Code), `" `)
	if s == "" || s == "null" {
		return ""
	}
	return s
}

// Hover is a server's answer for the symbol at a position. A nil Hover or an
// empty Value means the server has nothing to show.
type Hover struct {
	// Value is the hover body: markdown when the server offers it, plain
	// text otherwise.
	Value string
}

// Symbol is one entry of a document outline, flattened from the server's
// tree. Depth mirrors the nesting the server reported, so callers can
// re-indent.
type Symbol struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Line  int    `json:"line"`  // 1-based selection line
	Depth int    `json:"depth"` // nesting level, 0-based
}
