package lsp

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseIncrementalSync(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{"absent", "", false},
		{"null", "null", false},
		{"none", "0", false},
		{"full", "1", false},
		{"incremental", "2", true},
		{"object incremental", `{"change":2}`, true},
		{"object full", `{"change":1}`, false},
		{"object open/close", `{"openClose":true,"change":2}`, true},
		{"garbage", `{"change":"2"}`, false},
		{"array", `[2]`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, parseIncrementalSync(json.RawMessage(tt.raw)))
		})
	}
}

func TestParseHoverShapes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			"markup content",
			`{"kind":"markdown","value":"**Foo**"}`,
			"**Foo**",
		},
		{
			"plain markup",
			`{"kind":"plaintext","value":"func Foo()"}`,
			"func Foo()",
		},
		{
			"marked string",
			`"func Foo()"`,
			"func Foo()",
		},
		{
			"typed marked string",
			`{"language":"go","value":"func Foo()"}`,
			"func Foo()",
		},
		{
			"array of strings",
			`["a","b"]`,
			"a\n\nb",
		},
		{
			"array of mixed",
			`[{"language":"go","value":"x"},"note"]`,
			"x\n\nnote",
		},
		{"empty array", `[]`, ""},
		{"empty markup", `{"kind":"markdown","value":""}`, ""},
		{"garbage", `42`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, parseHover(json.RawMessage(tt.raw)))
		})
	}
}

func TestLocationOrLink(t *testing.T) {
	t.Parallel()
	rangeJSON := func() wireRange {
		return wireRange{
			Start: wirePosition{Line: 1, Character: 2},
			End:   wirePosition{Line: 1, Character: 5},
		}
	}

	var loc wireLocationOrLink
	require.NoError(
		t,
		json.Unmarshal(
			[]byte(`{"uri":"file:///a.go","range":{"start":{"line":1,"character":2},"end":{"line":1,"character":5}}}`),
			&loc,
		),
	)
	got, ok := loc.toLocation()
	require.True(t, ok)
	assert.Equal(t, "file:///a.go", got.URI)
	assert.Equal(t, rangeJSON(), got.Range)

	// LocationLink: the selection range wins — it is the symbol itself, not
	// the whole enclosing declaration the target range spans.
	var link wireLocationOrLink
	require.NoError(
		t,
		json.Unmarshal(
			[]byte(
				`{"targetUri":"file:///b.go","targetRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":9}},"targetSelectionRange":{"start":{"line":0,"character":6},"end":{"line":0,"character":9}}}`,
			),
			&link,
		),
	)
	got, ok = link.toLocation()
	require.True(t, ok)
	assert.Equal(t, "file:///b.go", got.URI)
	assert.Equal(t, wirePosition{Line: 0, Character: 6}, got.Range.Start, "selection range beats target range")

	var bare wireLocationOrLink
	require.NoError(t, json.Unmarshal([]byte(`{"targetUri":"file:///c.go"}`), &bare))
	got, ok = bare.toLocation()
	require.True(t, ok, "a link without ranges still names its file")
	assert.Equal(t, wireRange{}, got.Range)

	var empty wireLocationOrLink
	got, ok = empty.toLocation()
	assert.False(t, ok, "an object with no uri at all is not a location")
}

func TestSymbolKindNames(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "function", symbolKindNames[12], "kind 12 is the function method")
	assert.Equal(t, "struct", symbolKindNames[23])
	_, ok := symbolKindNames[999]
	assert.False(t, ok, "unknown kinds render via the symbol fallback")
}

func TestWireDiagnostic(t *testing.T) {
	t.Parallel()
	var diag wireDiagRaw
	require.NoError(t, json.Unmarshal([]byte(
		`{"range":{"start":{"line":2,"character":0},"end":{"line":2,"character":3}},"severity":2,"source":"compiler","code":42,"message":"oops"}`,
	),
		&diag))
	got := diag.toDiagnostic()
	assert.Equal(t, 3, got.Range.Start.Line, "diagnostic lines shift to 1-based")
	assert.Equal(t, 1, got.Range.Start.Column)
	assert.Equal(t, SeverityWarning, got.Severity)
	assert.Equal(t, "42", got.Code, "numeric codes stringify")
	assert.Equal(t, "compiler", got.Source)

	var strCode wireDiagRaw
	require.NoError(
		t,
		json.Unmarshal(
			[]byte(
				`{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"code":"E5","message":"m"}`,
			),
			&strCode,
		),
	)
	assert.Equal(t, "E5", strCode.toDiagnostic().Code)

	var noSev wireDiagRaw
	require.NoError(
		t,
		json.Unmarshal(
			[]byte(`{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"message":"m"}`),
			&noSev,
		),
	)
	assert.Equal(t, SeverityError, noSev.toDiagnostic().Severity, "missing severity defaults to error")

	var noCode wireDiagRaw
	require.NoError(
		t,
		json.Unmarshal(
			[]byte(
				`{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"code":null,"message":"m"}`,
			),
			&noCode,
		),
	)
	assert.Empty(t, noCode.toDiagnostic().Code, "null codes stay empty")

	var wildSev wireDiagRaw
	require.NoError(
		t,
		json.Unmarshal(
			[]byte(
				`{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"severity":9,"message":"m"}`,
			),
			&wildSev,
		),
	)
	assert.Equal(t, SeverityError, wildSev.toDiagnostic().Severity, "out-of-range severity clamps to error")
}

func TestDiagnosticString(t *testing.T) {
	t.Parallel()
	d := Diagnostic{
		Range:    Range{Start: Position{Line: 3, Column: 5}},
		Severity: SeverityError,
		Message:  "undefined: Foo",
		Source:   "compiler",
		Code:     "U1000",
	}
	assert.Equal(t, "3:5: undefined: Foo [compiler] [U1000]", d.String())

	minimal := Diagnostic{Range: Range{Start: Position{Line: 1, Column: 1}}, Message: "boom"}
	assert.Equal(t, "1:1: boom", minimal.String(), "optional fields stay off the line")
}

func TestSeverityString(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "error", SeverityError.String())
	assert.Equal(t, "warning", SeverityWarning.String())
	assert.Equal(t, "info", SeverityInfo.String())
	assert.Equal(t, "hint", SeverityHint.String())
	assert.Equal(t, "severity", Severity(9).String(), "unknown severities do not panic")
}
