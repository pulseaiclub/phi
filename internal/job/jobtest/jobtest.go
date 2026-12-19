// Package jobtest provides test doubles for [job.Runner]: adapters that turn
// plain functions into runners, for tests that should not implement the
// iterator protocol by hand.
package jobtest

import (
	"context"
	"iter"

	"github.com/pulseaiclub/phi/internal/job"
)

// Func adapts a function to [job.Runner].
type Func func(ctx context.Context, env job.RunEnv) iter.Seq2[job.Event, error]

// Run calls f with the given context and environment.
func (f Func) Run(ctx context.Context, env job.RunEnv) iter.Seq2[job.Event, error] {
	return f(ctx, env)
}

// Done is the single-yield sequence: one terminal [job.Event] carrying
// summary, plus err on failure. Use it as a Func's return value, or feed it
// the yield function inside a streaming body: Done("", err)(yield).
func Done(summary string, err error) iter.Seq2[job.Event, error] {
	return func(yield func(job.Event, error) bool) {
		yield(job.Event{Kind: job.EventDone, Summary: summary}, err)
	}
}

// Completed is a Func that does no work and reports the given outcome: one
// terminal event with summary (and err on failure). Satisfies [job.Runner]
// too, so it plugs in wherever a runner is expected.
func Completed(summary string, err error) Func {
	return func(context.Context, job.RunEnv) iter.Seq2[job.Event, error] {
		return Done(summary, err)
	}
}
