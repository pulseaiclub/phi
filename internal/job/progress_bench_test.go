package job

// Benchmarks for the progress fan-out hot path: every tool update from every
// live job funnels through emitProgress into subscriber channels.

import (
	"context"
	"iter"
	"sync"
	"testing"
)

func benchManager(b *testing.B) *Manager {
	b.Helper()
	m, err := New(b.TempDir(), benchRunner{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = m.Close(b.Context()) })
	return m
}

// benchRunner does nothing and reports success; New requires a Runner. Declared
// locally because the in-package test cannot import jobtest (import cycle).
type benchRunner struct{}

func (benchRunner) Run(context.Context, RunEnv) iter.Seq2[Event, error] {
	return func(yield func(Event, error) bool) {
		yield(Event{Kind: EventDone, Summary: "ok"}, nil)
	}
}

// BenchmarkEmitProgressSingle measures one producer feeding one subscriber:
// the mutex-protected slice walk plus the buffered channel send.
func BenchmarkEmitProgressSingle(b *testing.B) {
	m := benchManager(b)
	sub := m.Subscribe()
	defer sub.Cancel()
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-sub.Updates:
			case <-sub.Done:
				return
			case <-stop:
				return
			}
		}
	}()
	p := Progress{JobID: "j", ToolUseID: "t", Name: "read", Status: "in-progress", Detail: "x"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.emitProgress(p)
	}
	b.StopTimer()
	close(stop)
}

// BenchmarkEmitProgressContended emulates four live jobs emitting progress
// concurrently while one subscriber drains, exposing lock contention on the
// shared manager mutex.
func BenchmarkEmitProgressContended(b *testing.B) {
	m := benchManager(b)
	sub := m.Subscribe()
	defer sub.Cancel()
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-sub.Updates:
			case <-sub.Done:
				return
			case <-stop:
				return
			}
		}
	}()
	p := Progress{JobID: "j", ToolUseID: "t", Name: "read", Status: "in-progress", Detail: "x"}
	const producers = 4
	var wg sync.WaitGroup
	perProducer := b.N / producers
	b.ResetTimer()
	for range producers {
		wg.Go(func() {
			for range perProducer {
				m.emitProgress(p)
			}
		})
	}
	wg.Wait()
	b.StopTimer()
	close(stop)
}
