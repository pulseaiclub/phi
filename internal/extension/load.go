package extension

import (
	"context"
	"fmt"

	"github.com/pulseaiclub/phi/internal/debuglog"
	"github.com/pulseaiclub/phi/internal/extension/core"
	"github.com/pulseaiclub/phi/internal/extension/loader"
	"github.com/pulseaiclub/phi/internal/extension/lua"
)

// Load discovers and evaluates Lua model extensions.
func Load(userDir, projectDir string) (*core.Runner, []loader.Warning, error) {
	return LoadWithHost(context.Background(), userDir, projectDir, nil)
}

// LoadWithHost loads model extensions. onChange runs after explicit topology
// changes; the initial topology is delivered by the returned runner.
func LoadWithHost(
	ctx context.Context,
	userDir, projectDir string,
	onChange func(),
) (*core.Runner, []loader.Warning, error) {
	found, warns, err := loader.Discover(userDir, projectDir)
	if err != nil {
		return nil, warns, err
	}
	r := core.NewRunnerWithHost(onChange)
	for _, discovered := range found {
		runtime, err := lua.Start(ctx, discovered)
		if err != nil {
			warns = append(warns, loader.Warning{Path: discovered.Path, Message: err.Error()})
			r.AddFailed(discovered, err)
			debuglog.Handle(fmt.Errorf("extension: load %s: %w", discovered.Path, err))
			continue
		}
		r.AddInitial(discovered, runtime)
	}
	return r, warns, nil
}
