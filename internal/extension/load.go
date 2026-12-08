package extension

import (
	"context"
	"os"
	"path/filepath"

	"github.com/pulseaiclub/phi/internal/debuglog"
	"github.com/pulseaiclub/phi/internal/extension/core"
	"github.com/pulseaiclub/phi/internal/extension/loader"
	"github.com/pulseaiclub/phi/internal/extension/transport"
	"github.com/pulseaiclub/phi/internal/extension/transport/stdio"
)

// Load discovers PXB extensions and spawns each subprocess.
func Load(userDir, projectDir string) (*core.Runner, []loader.Warning, error) {
	return LoadWithHost(context.Background(), userDir, projectDir, core.HostConfig{})
}

// LoadWithHost discovers PXB extensions and starts them with the host state
// already installed. Initial topology changes are intentionally silent.
func LoadWithHost(
	ctx context.Context,
	userDir, projectDir string,
	cfg core.HostConfig,
) (*core.Runner, []loader.Warning, error) {
	if cfg.Context == nil {
		cfg.Context = ctx
	}
	found, warns, err := loader.Discover(userDir, projectDir)
	if err != nil {
		return nil, warns, err
	}

	if cfg.Transports == nil {
		cfg.Transports = make(transport.Set)
	}
	if _, ok := cfg.Transports[transport.PXB]; !ok {
		cfg.Transports[transport.PXB] = transport.FactoryFn(
			func(ctx context.Context, d loader.Extension, env core.StartEnv) (transport.Transport, error) {
				return stdio.Start(ctx, d.Manifest, d.Path, env.LogDir, env.Cwd, env.SessionID)
			},
		)
	}

	logDir := extensionLogDir(userDir)
	cwd, _ := os.Getwd()
	if cfg.Host.Cwd == "" {
		cfg.Host.Cwd = cwd
	}

	r := core.NewRunnerWithHost(logDir, cfg)

	if len(found) == 0 {
		return r, warns, nil
	}

	// Naming is already de-duplicated by the loader, so a plain insert is safe.
	env := core.StartEnv{
		LogDir:     logDir,
		Cwd:        cfg.Host.Cwd,
		SessionID:  cfg.Host.SessionID,
		Transports: cfg.Transports,
	}
	for _, d := range found {
		f := core.NewFiber(d.Manifest.Name, d)
		// A failed extension must not prevent the remaining extensions from loading.
		if err := f.Load(ctx, env); err != nil {
			warns = append(warns, loader.Warning{Path: d.Path, Message: err.Error()})
			debuglog.Logf("extension: load %s: %v", d.Path, err)
			continue
		}
		r.AddFiberInitial(f)
	}
	return r, warns, nil
}

func extensionLogDir(userDir string) string {
	if userDir == "" {
		return filepath.Join(os.TempDir(), "phi-ext-logs")
	}
	// ~/.phi/extensions → ~/.phi/logs
	return filepath.Join(filepath.Dir(userDir), "logs")
}
