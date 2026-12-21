package loop

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseArgs(t *testing.T) {
	tests := []struct {
		name string
		args string
		want Command
	}{
		{"empty shows usage", "", Command{Action: ActionUsage}},
		{"list", "list", Command{Action: ActionList}},
		{"ls alias", "ls", Command{Action: ActionList}},
		{"bare stop", "stop", Command{Action: ActionStop}},
		{"stop all", "stop all", Command{Action: ActionStopAll}},
		{"stop by id", "stop L2", Command{Action: ActionStop, TargetID: "L2"}},
		{"cancel all alias", "cancel ALL", Command{Action: ActionStopAll}},
		{
			"leading interval",
			"5m fix the CI",
			Command{Action: ActionStart, Mode: Fixed, Prompt: "fix the CI", Interval: 5 * time.Minute},
		},
		{
			"trailing every",
			"scan alerts every 2m",
			Command{Action: ActionStart, Mode: Fixed, Prompt: "scan alerts", Interval: 2 * time.Minute},
		},
		{
			"day unit",
			"1d walk the dog",
			Command{Action: ActionStart, Mode: Fixed, Prompt: "walk the dog", Interval: 24 * time.Hour},
		},
		{
			"every without a duration is a goal",
			"review every draft",
			Command{Action: ActionStart, Mode: SelfPaced, Prompt: "review every draft"},
		},
		{
			"no interval is self-paced",
			"keep the docs tidy",
			Command{Action: ActionStart, Mode: SelfPaced, Prompt: "keep the docs tidy"},
		},
		{"bare interval is a self-paced goal", "5m", Command{Action: ActionStart, Mode: SelfPaced, Prompt: "5m"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ParseArgs(tt.args))
		})
	}
}

func TestParseArgsClampsInterval(t *testing.T) {
	cmd := ParseArgs("10s tidy")
	require.Equal(t, ActionStart, cmd.Action)
	assert.Equal(t, minInterval, cmd.Interval)
	assert.NotEmpty(t, cmd.Note)

	cmd = ParseArgs("25h tidy")
	assert.Equal(t, maxInterval, cmd.Interval)
	assert.NotEmpty(t, cmd.Note)

	cmd = ParseArgs("30m tidy")
	assert.Equal(t, 30*time.Minute, cmd.Interval)
	assert.Empty(t, cmd.Note)
}

func TestParseInterval(t *testing.T) {
	valid := []struct {
		in   string
		want time.Duration
	}{
		{"30s", 30 * time.Second},
		{"5m", 5 * time.Minute},
		{"12h", 12 * time.Hour},
		{"2d", 48 * time.Hour},
		{" 5M", 5 * time.Minute}, // case and space tolerant
	}
	for _, tt := range valid {
		got, ok := parseInterval(tt.in)
		require.True(t, ok, "parseInterval(%q)", tt.in)
		assert.Equal(t, tt.want, got, "parseInterval(%q)", tt.in)
	}
	for _, in := range []string{"", "5", "5x", "0m", "-5m", "m5", "1.5h"} {
		_, ok := parseInterval(in)
		assert.False(t, ok, "parseInterval(%q) should reject", in)
	}
}

func TestParseControl(t *testing.T) {
	tests := []struct {
		name   string
		answer string
		done   bool
		wake   time.Duration
	}{
		{"done", "all tidy.\nLOOP: DONE", true, 0},
		{"continue without wake", "progress\nLOOP: CONTINUE", false, 0},
		{"continue with wake", "still going\nLOOP: CONTINUE 10m", false, 10 * time.Minute},
		{"bullet tolerant", "- loop: continue 5m", false, 5 * time.Minute},
		{"crlf tolerant", "half done\r\nLOOP: DONE\r\n", true, 0},
		{"lowercase", "loop: done", true, 0},
		{"trailing note", "LOOP: CONTINUE 1h — reviewing", false, time.Hour},
		{"mid-sentence mention does not match", "I'll emit LOOP: DONE when finished.", false, 0},
		{"last line wins", "LOOP: CONTINUE\nall over\nLOOP: DONE", true, 0},
		{"no control line", "just a normal reply", false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			done, wake := parseControl(tt.answer)
			assert.Equal(t, tt.done, done)
			assert.Equal(t, tt.wake, wake)
		})
	}
}

func TestObserveGuards(t *testing.T) {
	now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)

	t.Run("fixed loop ignores control lines", func(t *testing.T) {
		l := &Loop{Mode: Fixed, CreatedAt: now}
		l.Observe(now, "LOOP: DONE", false)
		out, _ := l.Observe(now, "LOOP: DONE", false)
		assert.Equal(t, Continue, out, "only self-paced loops read the control line")
	})

	t.Run("consecutive failures stop the loop", func(t *testing.T) {
		l := &Loop{Mode: Fixed, CreatedAt: now}
		for range maxFailures - 1 {
			out, _ := l.Observe(now, "", true)
			require.Equal(t, Continue, out)
		}
		out, _ := l.Observe(now, "", true)
		assert.Equal(t, Failed, out)
	})

	t.Run("success resets the failure streak", func(t *testing.T) {
		l := &Loop{Mode: Fixed, CreatedAt: now}
		l.Observe(now, "", true)
		l.Observe(now, "", true)
		l.Observe(now, "recovered", false)
		out, _ := l.Observe(now, "", true)
		assert.Equal(t, Continue, out)
	})

	t.Run("identical results stop the loop", func(t *testing.T) {
		l := &Loop{Mode: Fixed, CreatedAt: now}
		for range doomThreshold { // the first identical result seeds the streak
			out, _ := l.Observe(now, "nothing to do", false)
			require.Equal(t, Continue, out)
		}
		out, _ := l.Observe(now, "nothing to do", false)
		assert.Equal(t, Doom, out)
	})

	t.Run("a different result resets the doom streak", func(t *testing.T) {
		l := &Loop{Mode: Fixed, CreatedAt: now}
		for range doomThreshold - 1 {
			l.Observe(now, "nothing to do", false)
		}
		l.Observe(now, "something changed", false)
		out, _ := l.Observe(now, "nothing to do", false)
		assert.Equal(t, Continue, out)
	})

	t.Run("iteration cap stops the loop", func(t *testing.T) {
		l := &Loop{Mode: Fixed, CreatedAt: now}
		l.Iteration = maxIterations - 1
		out, _ := l.Observe(now, "ok", false)
		assert.Equal(t, Capped, out)
	})

	t.Run("age expires the loop", func(t *testing.T) {
		l := &Loop{Mode: Fixed, CreatedAt: now.Add(-maxAge)}
		out, _ := l.Observe(now.Add(maxAge), "ok", false)
		assert.Equal(t, Expired, out)
	})
}

func TestObserveSelfPacedControlLine(t *testing.T) {
	now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)

	l := &Loop{Mode: SelfPaced, CreatedAt: now}
	out, _ := l.Observe(now, "did the thing\nLOOP: DONE", false)
	assert.Equal(t, Finished, out)

	l = &Loop{Mode: SelfPaced, CreatedAt: now}
	out, wake := l.Observe(now, "still going\nLOOP: CONTINUE 10m", false)
	assert.Equal(t, Continue, out)
	assert.Equal(t, 10*time.Minute, wake)

	// A failed turn has no trustworthy final answer to read a control line from.
	l = &Loop{Mode: SelfPaced, CreatedAt: now}
	out, _ = l.Observe(now, "LOOP: DONE", true)
	assert.Equal(t, Continue, out, "failed turns must not read the control line")
}

func TestNextRun(t *testing.T) {
	now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)

	fixed := &Loop{Mode: Fixed, Interval: 5 * time.Minute}
	assert.Equal(t, now.Add(5*time.Minute), fixed.nextRun(now, 0))
	assert.Equal(t, now.Add(5*time.Minute), fixed.nextRun(now, time.Hour), "fixed mode ignores the model wake")

	tests := []struct {
		name      string
		iteration int
		wake      time.Duration
		want      time.Duration
	}{
		{"model wake honored", 0, 10 * time.Minute, 10 * time.Minute},
		{"model wake raised to the floor", 0, 30 * time.Second, selfPaceFloor},
		{"model wake lowered to the ceiling", 0, 2 * time.Hour, selfPaceCeiling},
		{"no wake defaults early in the loop", 1, 0, 2 * time.Minute},
		{"no wake defaults mid loop", 6, 0, 15 * time.Minute},
		{"no wake defaults late in the loop", 20, 0, 30 * time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := &Loop{Mode: SelfPaced, Iteration: tt.iteration}
			assert.Equal(t, now.Add(tt.want), l.nextRun(now, tt.wake))
		})
	}
}

func TestFirePrompt(t *testing.T) {
	goal := &Loop{Mode: SelfPaced, Prompt: "keep docs tidy", Iteration: 2}
	playbook := goal.firePrompt()
	assert.Contains(t, playbook, "keep docs tidy")
	assert.Contains(t, playbook, "LOOP: DONE")
	assert.Contains(t, playbook, "iteration 3", "one past the completed iterations")

	fixed := &Loop{Mode: Fixed, Prompt: "fix the CI"}
	assert.Equal(t, "fix the CI", fixed.firePrompt())
}

func TestStopReason(t *testing.T) {
	now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
	l := &Loop{Mode: Fixed, CreatedAt: now, Iteration: 7}
	l.failRun = 3
	assert.Contains(t, l.stopReason(Failed), "3 consecutive failed iterations")
	assert.Contains(t, l.stopReason(Finished), "7 iteration(s)")
	assert.Contains(t, l.stopReason(Doom), "no progress")
	assert.Contains(t, l.stopReason(Expired), "1d")
	assert.Contains(t, l.stopReason(Capped), "500")
}

func TestFormatDuration(t *testing.T) {
	assert.Equal(t, "45s", formatDuration(45*time.Second))
	assert.Equal(t, "90s", formatDuration(90*time.Second))
	assert.Equal(t, "5m", formatDuration(5*time.Minute))
	assert.Equal(t, "2h", formatDuration(2*time.Hour))
	assert.Equal(t, "1d", formatDuration(24*time.Hour))
}

func TestTruncatePrompt(t *testing.T) {
	assert.Equal(t, "tidy docs", truncatePrompt(" tidy docs\n"))
	long := strings.Repeat("x", 80)
	got := truncatePrompt(long)
	runes := []rune(got)
	assert.Len(t, runes, 49, "48 runes plus the ellipsis")
	assert.True(t, strings.HasSuffix(got, "…"))
}

func TestUsageTextMentionsEveryForm(t *testing.T) {
	for _, want := range []string{"/loop 5m", "every 2m", "self-paced", "/loop list", "/loop stop"} {
		assert.Contains(t, usageText(), want)
	}
}
