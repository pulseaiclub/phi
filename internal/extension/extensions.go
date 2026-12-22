package extension

import (
	"context"
	"iter"

	ext "github.com/pulseaiclub/phi/internal/extension/api"
	"github.com/pulseaiclub/phi/internal/extension/core"
)

// Extensions is the model-only runner surface consumed by the agent.
type Extensions interface {
	LookupModel(name string) (core.ModelRoute, bool)
	ModelStream(
		ctx context.Context,
		route core.ModelRoute,
		req ext.ModelInvoke,
	) (iter.Seq2[ext.ModelStreamEvent, error], error)
}

func DisabledExtensions() Extensions { return (*core.Runner)(nil) }
