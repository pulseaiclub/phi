// Package loop implements the /loop command's domain: re-running a prompt or
// /command while the session is idle, in a fixed-interval or self-paced mode,
// under guard rails that stop runaway loops. It knows nothing about the TUI;
// the host wires it into the composer through the Host interface (manager.go).
//
// Loop decisions this package bakes in (see plan discussion):
//   - a run the user cancelled stops its loop outright — an interrupt is a
//     "stop it" signal, not a failed iteration;
//   - self-paced loops read a LOOP: control line from the model's final answer;
//   - a /command target needs an explicit interval, because a command template
//     never carries the control line a self-paced loop relies on.
package loop

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Mode selects how a loop picks its next wake.
type Mode int

const (
	// Fixed re-fires every Interval on a wall-clock cadence.
	Fixed Mode = iota
	// SelfPaced lets the model choose the next wake each iteration via a
	// LOOP: control line, falling back to an adaptive cadence.
	SelfPaced
)

// Safety bounds. A loop is foreground and session-scoped, but these keep a
// runaway or forgotten loop from burning tokens forever.
const (
	minInterval = 30 * time.Second
	maxInterval = 24 * time.Hour
	// maxIterations is a hard ceiling; the loop auto-stops after this many.
	maxIterations = 500
	// maxAge auto-expires a loop this long after creation, so a forgotten loop
	// stops on its own even if it never reaches the iteration cap.
	maxAge = 24 * time.Hour

	selfPaceFloor   = 1 * time.Minute
	selfPaceCeiling = 1 * time.Hour

	// doomThreshold ends a loop after this many consecutive identical final
	// answers — a loop stuck repeating the same no-progress result should stop
	// rather than churn.
	doomThreshold = 5

	// maxFailures ends a loop after this many consecutive failed iterations. A
	// failed turn has no final answer, so the doom guard cannot see it.
	maxFailures = 3
)

// Loop is one repeating task owned by the session that created it.
type Loop struct {
	ID        string
	Mode      Mode
	Prompt    string // the prompt or "/command" re-run each iteration
	Interval  time.Duration
	Iteration int
	CreatedAt time.Time
	// NextRunAt is when the loop next fires. Zero marks a run in flight — the
	// due guard below keys off that instead of a separate flag.
	NextRunAt time.Time

	// lastResult and repeatRun drive doom detection: consecutive identical
	// final answers past doomThreshold end the loop.
	lastResult string
	repeatRun  int
	// failRun counts consecutive failed iterations; past maxFailures the loop
	// stops (a failed turn has no final answer for the doom guard to compare).
	failRun int
}

func (l *Loop) due(now time.Time) bool {
	return !l.NextRunAt.IsZero() && !now.Before(l.NextRunAt)
}

// cadence renders the loop's cadence for status lines.
func (l *Loop) cadence() string {
	if l.Mode == SelfPaced {
		return "self-paced"
	}
	return "every " + formatDuration(l.Interval)
}

// Outcome is the verdict on a finished iteration.
type Outcome int

const (
	// Continue schedules the next wake.
	Continue Outcome = iota
	// Finished — the model reported the goal done (self-paced control line).
	Finished
	// Failed — too many consecutive failed iterations.
	Failed
	// Capped — hit the hard iteration ceiling.
	Capped
	// Expired — lived past maxAge.
	Expired
	// Doom — repeated the same final answer past doomThreshold.
	Doom
)

// Observe folds one finished iteration into the guard counters and returns the
// verdict plus, for self-paced loops, the model-requested next wake (0 = none).
// A control-line DONE wins over every guard: the loop trusts that signal.
func (l *Loop) Observe(now time.Time, finalAnswer string, failed bool) (Outcome, time.Duration) {
	l.Iteration++
	if failed {
		l.failRun++
	} else {
		l.failRun = 0
	}
	res := strings.TrimSpace(finalAnswer)
	if res != "" && res == l.lastResult {
		l.repeatRun++
	} else {
		l.repeatRun = 0
	}
	l.lastResult = res

	var wake time.Duration
	if l.Mode == SelfPaced && !failed {
		done, w := parseControl(finalAnswer)
		if done {
			return Finished, 0
		}
		wake = w
	}

	switch {
	case l.failRun >= maxFailures:
		return Failed, 0
	case l.Iteration >= maxIterations:
		return Capped, 0
	case !l.CreatedAt.IsZero() && now.Sub(l.CreatedAt) >= maxAge:
		return Expired, 0
	case l.repeatRun >= doomThreshold:
		return Doom, 0
	}
	return Continue, wake
}

// stopReason renders why a loop stopped, for the user-facing notice.
func (l *Loop) stopReason(o Outcome) string {
	switch o {
	case Finished:
		return fmt.Sprintf("the goal reported done after %d iteration(s)", l.Iteration)
	case Failed:
		return fmt.Sprintf("%d consecutive failed iterations", l.failRun)
	case Capped:
		return fmt.Sprintf("it hit its %d-iteration cap", maxIterations)
	case Expired:
		return "it expired after " + formatDuration(maxAge)
	case Doom:
		return fmt.Sprintf("%d identical results in a row (no progress)", l.repeatRun)
	}
	return "it was stopped"
}

// nextRun computes the wake after a Continue verdict. A model-chosen wake wins
// over the adaptive cadence; both are clamped to the self-pace band.
func (l *Loop) nextRun(now time.Time, wake time.Duration) time.Time {
	if l.Mode == Fixed {
		return now.Add(l.Interval)
	}
	if wake <= 0 {
		wake = adaptiveSelfPace(l.Iteration)
	}
	return now.Add(clampSelfPace(wake))
}

// firePrompt is the text sent for one iteration. Self-paced goals are wrapped
// in the maintenance playbook so the model knows to end with a control line;
// anything else (a fixed prompt, a /command) is sent verbatim.
func (l *Loop) firePrompt() string {
	if l.Mode == SelfPaced {
		return selfPacedPlaybook(l)
	}
	return l.Prompt
}

// Action discriminates a parsed /loop invocation.
type Action int

const (
	ActionUsage Action = iota // bare /loop — show usage, or the list when loops run
	ActionStart
	ActionStop // stop one loop by id, or the only one when id is empty
	ActionStopAll
	ActionList
)

// Command is the parsed form of a /loop invocation (the text after the name).
type Command struct {
	Action   Action
	TargetID string
	Mode     Mode
	Prompt   string
	Interval time.Duration
	// Note carries a non-fatal advisory (e.g. a clamped interval) surfaced
	// with the start notice.
	Note string
}

var intervalRe = regexp.MustCompile(`^(\d+)([smhd])$`)

// controlRe matches a self-paced control line at the start of a line, tolerant
// of a leading markdown bullet/quote marker and any trailing note: "LOOP: DONE",
// "- loop: continue", "LOOP: CONTINUE 10m — still scanning". The ^ anchor keeps
// a mid-sentence mention ("I'll emit LOOP: DONE when…") from matching; parse
// normalizes CRLF first so the anchors can reach the line ends.
var controlRe = regexp.MustCompile(
	`(?im)^[^\S\r\n]*(?:[-*>•][^\S\r\n]*)?loop:[^\S\r\n]*(done|continue)\b(?:[^\S\r\n]+(\d+[smhd])\b)?.*$`,
)

// ParseArgs interprets the arguments to /loop. Forms:
//
//	(empty)                 -> usage (or the list when loops are active)
//	list | status | ls      -> list active loops
//	stop | stop all | stop <id>
//	<interval> <prompt>     -> fixed-interval loop (e.g. "5m check the CI")
//	<prompt> every <interval>
//	<prompt>                -> self-paced loop (no interval)
func ParseArgs(args string) Command {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" {
		return Command{Action: ActionUsage}
	}

	first := strings.ToLower(strings.Fields(trimmed)[0])
	switch first {
	case "list", "status", "ls":
		return Command{Action: ActionList}
	case "stop", "cancel", "kill":
		rest := strings.TrimSpace(trimmed[len(strings.Fields(trimmed)[0]):])
		if strings.EqualFold(rest, "all") {
			return Command{Action: ActionStopAll}
		}
		return Command{Action: ActionStop, TargetID: rest}
	}

	// Leading interval token: "5m <prompt>".
	if fields := strings.Fields(trimmed); len(fields) >= 2 {
		if d, ok := parseInterval(fields[0]); ok {
			cmd := Command{
				Action: ActionStart,
				Mode:   Fixed,
				Prompt: strings.TrimSpace(trimmed[len(fields[0]):]),
			}
			cmd.Interval, cmd.Note = clampInterval(d)
			return cmd
		}
	}

	// Trailing "every <interval>".
	if prompt, d, ok := splitTrailingEvery(trimmed); ok {
		cmd := Command{Action: ActionStart, Mode: Fixed, Prompt: prompt}
		cmd.Interval, cmd.Note = clampInterval(d)
		return cmd
	}

	// No interval anywhere -> self-paced.
	return Command{Action: ActionStart, Mode: SelfPaced, Prompt: trimmed}
}

// splitTrailingEvery matches "<prompt> every <interval>". The interval must be
// a real duration token so "review every draft" is not read as a cadence.
func splitTrailingEvery(input string) (string, time.Duration, bool) {
	fields := strings.Fields(input)
	if len(fields) < 3 {
		return "", 0, false
	}
	if !strings.EqualFold(fields[len(fields)-2], "every") {
		return "", 0, false
	}
	d, ok := parseInterval(fields[len(fields)-1])
	if !ok {
		return "", 0, false
	}
	prompt := strings.TrimSpace(strings.Join(fields[:len(fields)-2], " "))
	if prompt == "" {
		return "", 0, false
	}
	return prompt, d, true
}

// parseInterval parses a bare "<N><unit>" token (s/m/h/d) into a duration.
func parseInterval(token string) (time.Duration, bool) {
	m := intervalRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(token)))
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0, false
	}
	unit := map[string]time.Duration{
		"s": time.Second,
		"m": time.Minute,
		"h": time.Hour,
		"d": 24 * time.Hour,
	}[m[2]]
	return time.Duration(n) * unit, true
}

// clampInterval bounds an interval to [minInterval, maxInterval] and returns an
// advisory note when it was adjusted.
func clampInterval(d time.Duration) (time.Duration, string) {
	switch {
	case d < minInterval:
		return minInterval, fmt.Sprintf("interval raised to the %s minimum", formatDuration(minInterval))
	case d > maxInterval:
		return maxInterval, fmt.Sprintf("interval lowered to the %s maximum", formatDuration(maxInterval))
	default:
		return d, ""
	}
}

// parseControl reads a self-paced loop's control signal from the model's final
// answer. The last control line wins (the model may reference the protocol
// before emitting it). done stops the loop; wake is a next-wake hint (0 = none).
func parseControl(answer string) (done bool, wake time.Duration) {
	// Normalize CRLF/CR so the line-end anchor can reach `$` (Go's (?m)$ sits
	// right before `\n`, and the horizontal-whitespace class cannot consume a
	// stray `\r`).
	norm := strings.ReplaceAll(answer, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	matches := controlRe.FindAllStringSubmatch(norm, -1)
	if len(matches) == 0 {
		return false, 0
	}
	last := matches[len(matches)-1]
	if strings.EqualFold(last[1], "done") {
		return true, 0
	}
	if last[2] != "" {
		if d, ok := parseInterval(last[2]); ok {
			return false, d
		}
	}
	return false, 0
}

// selfPacedPlaybook wraps a self-paced goal in the instructions the model
// follows each iteration: do one real increment of work, then emit a single
// control line so the harness knows whether to stop or when to wake next.
func selfPacedPlaybook(l *Loop) string {
	var b strings.Builder
	b.WriteString("You are running in a self-paced maintenance loop (iteration ")
	b.WriteString(strconv.Itoa(l.Iteration + 1))
	b.WriteString(
		"). Do one concrete increment of work toward the goal below — actual work, not just a plan — then stop and report.\n\n",
	)
	b.WriteString("Goal: ")
	b.WriteString(strings.TrimSpace(l.Prompt))
	b.WriteString("\n\nEnd your reply with a control line — on its own line, starting with \"LOOP:\":\n")
	b.WriteString("  LOOP: DONE          — the goal is fully met; the loop stops.\n")
	b.WriteString("  LOOP: CONTINUE      — more to do; the loop wakes again automatically.\n")
	b.WriteString("  LOOP: CONTINUE 10m  — more to do; wake after the delay you name (e.g. 5m, 1h).\n")
	b.WriteString(
		"A short note after the keyword is fine. Report DONE only when the goal is genuinely complete — the loop trusts that signal to stop.",
	)
	return b.String()
}

// adaptiveSelfPace picks a self-paced wake by iteration: frequent early (work
// is actively progressing), slowing to a heartbeat as iterations accrue.
func adaptiveSelfPace(iteration int) time.Duration {
	switch {
	case iteration < 2:
		return 2 * time.Minute
	case iteration < 5:
		return 5 * time.Minute
	case iteration < 10:
		return 15 * time.Minute
	default:
		return 30 * time.Minute
	}
}

// clampSelfPace bounds a positive model-chosen delay to the self-pace band.
// nextRun routes unset values to the adaptive cadence before this runs.
func clampSelfPace(d time.Duration) time.Duration {
	switch {
	case d < selfPaceFloor:
		return selfPaceFloor
	case d > selfPaceCeiling:
		return selfPaceCeiling
	default:
		return d
	}
}

func usageText() string {
	return "Repeat a prompt or command:\n" +
		"  /loop 5m check the CI       — run a prompt every 5 minutes\n" +
		"  /loop scan alerts every 2m  — trailing interval form\n" +
		"  /loop keep the go docs tidy — self-paced (the model picks its own cadence and stops when done)\n" +
		"  /loop list                  — show active loops\n" +
		"  /loop stop [id|all]         — stop a loop\n" +
		"Loops run while this session is idle and stop when you close it."
}

// truncatePrompt keeps list lines short.
func truncatePrompt(prompt string) string {
	const max = 48
	p := strings.TrimSpace(strings.ReplaceAll(prompt, "\n", " "))
	runes := []rune(p)
	if len(runes) <= max {
		return p
	}
	return strings.TrimSpace(string(runes[:max])) + "…"
}

// formatDuration renders a duration compactly (90s, 5m, 2h, 1d), preferring
// the largest whole unit.
func formatDuration(d time.Duration) string {
	switch {
	case d%(24*time.Hour) == 0 && d >= 24*time.Hour:
		return strconv.Itoa(int(d/(24*time.Hour))) + "d"
	case d%time.Hour == 0 && d >= time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	case d%time.Minute == 0 && d >= time.Minute:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	default:
		return strconv.Itoa(int(d/time.Second)) + "s"
	}
}
