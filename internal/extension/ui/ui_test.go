package ui

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	ext "github.com/pulseaiclub/phi/ext/go"
)

// recorder is a sink that remembers every effect it receives.
type recorder struct {
	toasts      []string
	status      []string
	confirms    []ext.ConfirmRequest
	selects     []ext.SelectRequest
	inputs      []ext.InputRequest
	progress    []ext.ProgressRequest
	reply       ext.ConfirmReply
	selectReply ext.SelectReply
	inputReply  ext.InputReply
}

func (r *recorder) Notify(message, kind string) { r.toasts = append(r.toasts, kind+":"+message) }
func (r *recorder) SetStatus(key, text string)  { r.status = append(r.status, key+"="+text) }
func (r *recorder) Confirm(title, message string) bool {
	return r.ConfirmOpts(ext.ConfirmRequest{Title: title, Message: message}).OK
}

func (r *recorder) ConfirmOpts(req ext.ConfirmRequest) ext.ConfirmReply {
	r.confirms = append(r.confirms, req)
	return r.reply
}

func (r *recorder) Select(req ext.SelectRequest) ext.SelectReply {
	r.selects = append(r.selects, req)
	return r.selectReply
}

func (r *recorder) Input(req ext.InputRequest) ext.InputReply {
	r.inputs = append(r.inputs, req)
	return r.inputReply
}
func (r *recorder) Progress(req ext.ProgressRequest) { r.progress = append(r.progress, req) }

func TestFuncsNilCallbacksDegrade(t *testing.T) {
	var u Funcs

	assert.NotPanics(t, func() { u.Notify("hello", "info") })
	assert.NotPanics(t, func() { u.SetStatus("build", "running") })
	assert.False(t, u.Confirm("Continue?", "Proceed with the run"))
	assert.False(t, u.Select(ext.SelectRequest{Options: []string{"a"}}).OK)
	assert.False(t, u.Input(ext.InputRequest{}).OK)
	assert.NotPanics(t, func() { u.Progress(ext.ProgressRequest{Key: "job"}) })
	assert.Equal(t, ext.ConfirmReply{}, u.ConfirmOpts(ext.ConfirmRequest{Title: "t", Message: "m"}))
}

func TestFuncsForwardsNotify(t *testing.T) {
	var gotMessage, gotKind string
	u := Funcs{NotifyFn: func(message, kind string) {
		gotMessage, gotKind = message, kind
	}}

	u.Notify("extension loaded", "warning")

	assert.Equal(t, "extension loaded", gotMessage)
	assert.Equal(t, "warning", gotKind)
}

func TestFuncsForwardsConfirm(t *testing.T) {
	var got ext.ConfirmRequest
	u := Funcs{ConfirmFn: func(req ext.ConfirmRequest) ext.ConfirmReply {
		got = req
		return ext.ConfirmReply{OK: true}
	}}

	assert.True(t, u.Confirm("Delete file?", "This cannot be undone"))
	assert.Equal(t, ext.ConfirmRequest{Title: "Delete file?", Message: "This cannot be undone"}, got)
}

func TestFuncsForwardsConfirmOpts(t *testing.T) {
	var got ext.ConfirmRequest
	u := Funcs{ConfirmFn: func(req ext.ConfirmRequest) ext.ConfirmReply {
		got = req
		return ext.ConfirmReply{OK: false}
	}}
	req := ext.ConfirmRequest{
		Title:   "Overwrite?",
		Message: "Replace the file",
		Yes:     "Replace",
		No:      "Keep",
		Danger:  true,
	}

	assert.False(t, u.ConfirmOpts(req).OK)
	assert.Equal(t, req, got, "every field reaches the host callback unchanged")
}

func TestFuncsForwardsSetStatus(t *testing.T) {
	var gotKey, gotText string
	u := Funcs{SetStatusFn: func(key, text string) {
		gotKey, gotText = key, text
	}}

	u.SetStatus("job", "3 of 5")

	assert.Equal(t, "job", gotKey)
	assert.Equal(t, "3 of 5", gotText)
}

func TestChainSelectAndInputHooksCanRewriteOrShortCircuit(t *testing.T) {
	sink := &recorder{
		selectReply: ext.SelectReply{Index: 0, Value: "original", OK: true},
		inputReply:  ext.InputReply{Value: "original", OK: true},
	}
	chain := Chain(sink,
		Interceptor{
			Select: func(req ext.SelectRequest, next func(ext.SelectRequest) ext.SelectReply) ext.SelectReply {
				req.Title = "Extension: " + req.Title
				return next(req)
			},
			Input: func(ext.InputRequest, func(ext.InputRequest) ext.InputReply) ext.InputReply {
				return ext.InputReply{Value: "cached", OK: true}
			},
			Progress: func(req ext.ProgressRequest, next func(ext.ProgressRequest)) {
				if !req.Done {
					req.Label = "[ext] " + req.Label
				}
				next(req)
			},
		},
	)

	assert.Equal(
		t,
		ext.SelectReply{Index: 0, Value: "original", OK: true},
		chain.Select(ext.SelectRequest{Title: "Model", Options: []string{"original"}}),
	)
	assert.Equal(t, "Extension: Model", sink.selects[0].Title)
	assert.Equal(t, ext.InputReply{Value: "cached", OK: true}, chain.Input(ext.InputRequest{Title: "Secret"}))
	assert.Empty(t, sink.inputs, "short-circuiting input does not call the sink")
	progressReq := ext.ProgressRequest{Key: "build", Label: "Building", Current: 1, Total: 2}
	chain.Progress(progressReq)
	assert.Equal(t, []ext.ProgressRequest{{Key: "build", Label: "[ext] Building", Current: 1, Total: 2}}, sink.progress)
}

func TestFuncsForwardsSelectInputAndProgress(t *testing.T) {
	selectReq := ext.SelectRequest{Title: "Model", Options: []string{"small", "large"}, Default: 1}
	inputReq := ext.InputRequest{Title: "API key", Placeholder: "sk-…", Password: true}
	progressReq := ext.ProgressRequest{Key: "download", Label: "Downloading", Current: 3, Total: 10}
	var gotSelect ext.SelectRequest
	var gotInput ext.InputRequest
	var gotProgress ext.ProgressRequest
	u := Funcs{
		SelectFn: func(req ext.SelectRequest) ext.SelectReply {
			gotSelect = req
			return ext.SelectReply{Index: 1, Value: "large", OK: true}
		},
		InputFn: func(req ext.InputRequest) ext.InputReply {
			gotInput = req
			return ext.InputReply{Value: "secret", OK: true}
		},
		ProgressFn: func(req ext.ProgressRequest) { gotProgress = req },
	}

	assert.Equal(t, ext.SelectReply{Index: 1, Value: "large", OK: true}, u.Select(selectReq))
	assert.Equal(t, selectReq, gotSelect)
	assert.Equal(t, ext.InputReply{Value: "secret", OK: true}, u.Input(inputReq))
	assert.Equal(t, inputReq, gotInput)
	u.Progress(progressReq)
	assert.Equal(t, progressReq, gotProgress)
}

func TestParseKind(t *testing.T) {
	cases := []struct {
		level string
		want  Kind
	}{
		{"", Info},
		{"info", Info},
		{"INFO", Info},
		{"success", Info},
		{"nonsense", Info},
		{"warn", Warning},
		{"warning", Warning},
		{" Warning ", Warning},
		{"err", Error},
		{"error", Error},
		{"FATAL", Error},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, ParseKind(tc.level), "level %q", tc.level)
	}
}

func TestKindStringRoundTripsThroughParseKind(t *testing.T) {
	for _, k := range []Kind{Info, Warning, Error} {
		assert.Equal(t, k, ParseKind(k.String()))
	}
	assert.Equal(t, "info", Info.String())
	assert.Equal(t, "warning", Warning.String())
	assert.Equal(t, "error", Error.String())
	assert.True(t, Error > Warning && Warning > Info, "severities order low to high")
}

func TestChainFirstInterceptorIsOutermost(t *testing.T) {
	sink := &recorder{}
	var order []string
	layer := func(name string) Interceptor {
		return Interceptor{Notify: func(message, kind string, next func(string, string)) {
			order = append(order, name)
			next("["+name+"] "+message, kind)
		}}
	}

	Chain(sink, layer("outer"), layer("inner")).Notify("hi", "info")

	assert.Equal(t, []string{"outer", "inner"}, order)
	assert.Equal(
		t,
		[]string{"info:[inner] [outer] hi"},
		sink.toasts,
		"outer rewrites first; inner sees the rewritten text",
	)
}

func TestChainHooksWithoutMatchingEffectStayTransparent(t *testing.T) {
	sink := &recorder{reply: ext.ConfirmReply{OK: true}}
	onlyNotify := Interceptor{Notify: func(_, _ string, _ func(string, string)) {}}
	chain := Chain(sink, onlyNotify)

	req := ext.ConfirmRequest{Title: "t", Message: "m"}
	assert.True(t, chain.ConfirmOpts(req).OK)
	assert.Equal(t, []ext.ConfirmRequest{req}, sink.confirms)
	chain.SetStatus("job", "running")
	assert.Equal(t, []string{"job=running"}, sink.status)
	selectReq := ext.SelectRequest{Title: "Pick", Options: []string{"one"}}
	assert.False(t, chain.Select(selectReq).OK)
	assert.Equal(t, []ext.SelectRequest{selectReq}, sink.selects)
	inputReq := ext.InputRequest{Title: "Type"}
	assert.False(t, chain.Input(inputReq).OK)
	assert.Equal(t, []ext.InputRequest{inputReq}, sink.inputs)
	progressReq := ext.ProgressRequest{Key: "job", Label: "Build", Current: 1, Total: 2}
	chain.Progress(progressReq)
	assert.Equal(t, []ext.ProgressRequest{progressReq}, sink.progress)
	chain.Notify("dropped", "info")
	assert.Empty(t, sink.toasts, "a Notify hook that never calls next drops the toast")
}

func TestChainProgressCanBeDropped(t *testing.T) {
	sink := &recorder{}
	chain := Chain(sink, Interceptor{Progress: func(ext.ProgressRequest, func(ext.ProgressRequest)) {}})

	chain.Progress(ext.ProgressRequest{Key: "build", Label: "Building", Current: 1, Total: 2})

	assert.Empty(t, sink.progress)
}

func TestChainConfirmHookCanShortCircuit(t *testing.T) {
	sink := &recorder{reply: ext.ConfirmReply{OK: false}}
	chain := Chain(
		sink,
		Interceptor{Confirm: func(ext.ConfirmRequest, func(ext.ConfirmRequest) ext.ConfirmReply) ext.ConfirmReply {
			return ext.ConfirmReply{OK: true}
		}},
	)

	assert.True(t, chain.Confirm("Delete?", "Sure?"), "the hook's answer wins")
	assert.Empty(t, sink.confirms, "the sink is never consulted")
}

func TestChainStatusHookCanRewriteAndDrop(t *testing.T) {
	sink := &recorder{}
	chain := Chain(sink, Interceptor{Status: func(key, text string, next func(string, string)) {
		if text == "" {
			return // swallow clears
		}
		next("ext:"+key, text)
	}})

	chain.SetStatus("lint", "running")
	chain.SetStatus("lint", "")

	assert.Equal(t, []string{"ext:lint=running"}, sink.status)
}

func TestChainNilSinkNeverPanics(t *testing.T) {
	chain := Chain(nil)

	assert.NotPanics(t, func() { chain.Notify("hello", "info") })
	assert.NotPanics(t, func() { chain.SetStatus("k", "v") })
	assert.False(t, chain.ConfirmOpts(ext.ConfirmRequest{}).OK)
}

func TestChainEmptyIsTheSinkItself(t *testing.T) {
	sink := &recorder{}
	assert.Same(t, sink, Chain(sink), "no interceptors means no wrapper")
}

func TestMultiFansOutToEverySink(t *testing.T) {
	a, b := &recorder{}, &recorder{}
	c, d := Multi(a, nil, b), Multi()

	c.Notify("hello", "warning")
	c.SetStatus("job", "1 of 2")
	progressReq := ext.ProgressRequest{Key: "build", Label: "Build", Current: 1, Total: 2}
	c.Progress(progressReq)

	assert.Equal(t, []string{"warning:hello"}, a.toasts)
	assert.Equal(t, []string{"warning:hello"}, b.toasts)
	assert.Equal(t, []string{"job=1 of 2"}, a.status)
	assert.Equal(t, []string{"job=1 of 2"}, b.status)
	assert.Equal(t, []ext.ProgressRequest{progressReq}, a.progress)
	assert.Equal(t, []ext.ProgressRequest{progressReq}, b.progress)

	d.Notify("ignored", "info")
	d.SetStatus("ignored", "x")
	d.Progress(ext.ProgressRequest{Key: "ignored"})
	assert.False(t, d.ConfirmOpts(ext.ConfirmRequest{}).OK, "no sinks means nobody can approve")
	assert.False(t, d.Select(ext.SelectRequest{Options: []string{"a"}}).OK)
	assert.False(t, d.Input(ext.InputRequest{}).OK)
}

func TestMultiConfirmStopsAtFirstApproval(t *testing.T) {
	req := ext.ConfirmRequest{Title: "Ship?", Message: "Push to main"}
	approver, bystander := &recorder{reply: ext.ConfirmReply{OK: true}}, &recorder{}

	assert.True(t, Multi(approver, bystander).ConfirmOpts(req).OK)
	assert.Equal(t, []ext.ConfirmRequest{req}, approver.confirms)
	assert.Empty(t, bystander.confirms, "once a sink approves, later sinks are not asked")
}

func TestMultiDeclinesWhenEverySinkDeclines(t *testing.T) {
	a, b := &recorder{}, &recorder{}

	assert.False(t, Multi(a, b).Confirm("Ship?", "Push to main"))
	assert.Len(t, a.confirms, 1)
	assert.Len(t, b.confirms, 1)
}

func TestMinLevelDropsQuieterToasts(t *testing.T) {
	sink := &recorder{}
	chain := Chain(sink, MinLevel(Warning))

	chain.Notify("all good", "info")
	chain.Notify("heads up", "warn")
	chain.Notify("broken", "error")
	chain.Notify("odd", "???")
	chain.SetStatus("job", "running")
	assert.False(t, chain.ConfirmOpts(ext.ConfirmRequest{}).OK, "confirms pass through untouched")

	assert.Equal(t, []string{"warn:heads up", "error:broken"}, sink.toasts, "kind strings reach the sink unre-written")
	assert.Equal(t, []string{"job=running"}, sink.status)
}

func TestAutoConfirm(t *testing.T) {
	req := ext.ConfirmRequest{Title: "t", Message: "m"}
	t.Run("ask is transparent", func(t *testing.T) {
		sink := &recorder{reply: ext.ConfirmReply{OK: true}}
		assert.True(t, Chain(sink, AutoConfirm(PolicyAsk)).ConfirmOpts(req).OK)
		assert.Equal(t, []ext.ConfirmRequest{req}, sink.confirms)
	})
	t.Run("deny refuses without asking", func(t *testing.T) {
		sink := &recorder{reply: ext.ConfirmReply{OK: true}}
		assert.False(t, Chain(sink, AutoConfirm(PolicyDeny)).Confirm("t", "m"))
		assert.Empty(t, sink.confirms)
	})
	t.Run("allow approves without asking", func(t *testing.T) {
		sink := &recorder{}
		assert.True(t, Chain(sink, AutoConfirm(PolicyAllow)).Confirm("t", "m"))
		assert.Empty(t, sink.confirms)
	})
	t.Run("unknown policy asks", func(t *testing.T) {
		sink := &recorder{reply: ext.ConfirmReply{OK: true}}
		assert.True(t, Chain(sink, AutoConfirm(ConfirmPolicy(42))).ConfirmOpts(req).OK)
	})
	t.Run("toasts and status are untouched", func(t *testing.T) {
		sink := &recorder{}
		chain := Chain(sink, AutoConfirm(PolicyDeny))
		chain.Notify("hello", "info")
		chain.SetStatus("job", "running")
		assert.Equal(t, []string{"info:hello"}, sink.toasts)
		assert.Equal(t, []string{"job=running"}, sink.status)
	})
}

func TestLogWritesToastsAndPassesEverythingThrough(t *testing.T) {
	var buf bytes.Buffer
	sink := &recorder{reply: ext.ConfirmReply{OK: true}}
	chain := Chain(sink, Log(&buf))

	chain.Notify("lint failed", "ERROR")
	chain.Notify("hello", "")
	chain.SetStatus("job", "running")
	assert.True(t, chain.Confirm("Ship?", "Now"), "confirms pass through untouched")

	assert.Equal(t, "ext error: lint failed\next info: hello\n", buf.String())
	assert.Equal(t, []string{"ERROR:lint failed", ":hello"}, sink.toasts, "the sink sees the original kind strings")
	assert.Equal(t, []string{"job=running"}, sink.status)
	assert.Len(t, sink.confirms, 1)
}
