package kinds

import (
	"strings"
	"testing"

	"github.com/pulseaiclub/lug"
	"github.com/stretchr/testify/require"
)

func BenchmarkStreamAccumulator(b *testing.B) {
	const delta = "a streamed text delta"
	content := lug.NewTable()
	content.Set(lug.String("content"), lug.String(delta))
	reasoning := lug.NewTable()
	reasoning.Set(lug.String("reasoning"), lug.String(delta))

	b.ReportAllocs()
	var text, thought string
	for b.Loop() {
		var acc streamAccumulator
		for range 4096 {
			if _, err := acc.event(lug.TableVal(content)); err != nil {
				require.NoError(b, err)
			}
			if _, err := acc.event(lug.TableVal(reasoning)); err != nil {
				require.NoError(b, err)
			}
		}
		msg := acc.finalEvent().Final
		text, thought = msg.Content, msg.ReasoningContent
	}
	want := strings.Repeat(delta, 4096)
	require.Equal(b, want, text)
	require.Equal(b, want, thought)
}
