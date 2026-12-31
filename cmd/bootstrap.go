package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	domain "github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/plugin/discover"
	"github.com/pulseaiclub/phi/internal/plugin/loader"
	"github.com/pulseaiclub/phi/internal/project"
	"github.com/pulseaiclub/phi/internal/project/model"
	"github.com/pulseaiclub/phi/internal/toolmanager"
	"github.com/pulseaiclub/phi/internal/tools"
)

const bootstrapDownloadTimeout = 5 * time.Minute

// runBootstrap is the shared startup state for headless entrypoints:
// Discover → config → search tools → gate → session dir.
type runBootstrap struct {
	Proj       *project.Project
	Config     *project.Config
	Cwd        string
	SessionDir string
}

// loadRunBootstrap wires the shared startup path used by `phi run` (and any
// future headless subcommand). Search-tool install failures are non-fatal warnings.
func loadRunBootstrap(ctx context.Context, sessionDirOverride string) (*runBootstrap, error) {
	proj := project.GetDefaultProject()
	if err := proj.LoadConfig(); err != nil {
		return nil, err
	}
	loadPlugins(proj.Config())
	// Same as the TUI path: re-resolve after plugins registered their models,
	// so their defaults merge into configured api_key-only entries.
	if err := proj.LoadConfig(); err != nil {
		return nil, err
	}
	if err := EnsureSearchTools(ctx, proj); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not install search tools:", err)
	}

	cwd, _ := os.Getwd()
	sessionDir := sessionDirOverride
	if sessionDir == "" {
		sessionDir = proj.SessionDir()
	}
	return &runBootstrap{
		Proj:       proj,
		Config:     proj.Config(),
		Cwd:        cwd,
		SessionDir: sessionDir,
	}, nil
}

// loadPlugins loads every configured plugin root and registers what they
// declare: endpoint model providers (streaming through the normal client
// path), plugin-served chat models (their Lua stream function produces the
// events), and tools (appended to every parent engine). Plugin failures warn
// and continue: a broken plugin must not take down the session. Runtimes live
// for the process lifetime.
func loadPlugins(cfg *project.Config) {
	for _, root := range cfg.Plugins {
		packages, err := discover.Discover(root)
		if err != nil {
			fmt.Fprintln(os.Stderr, "warning:", err)
			continue
		}
		if len(packages) == 0 {
			continue
		}
		snapshot, err := loader.NewPluginManager(root).Load(context.Background(), packages)
		if err != nil {
			fmt.Fprintln(os.Stderr, "warning: plugins:", err)
			continue
		}
		for _, diagnostic := range snapshot.Diagnostics {
			fmt.Fprintf(os.Stderr, "warning: plugin %s %s: %v\n", diagnostic.PluginID, diagnostic.Phase, diagnostic.Err)
		}
		for _, provider := range snapshot.Models() {
			if err := model.RegisterModels(provider.Configs()); err != nil {
				fmt.Fprintf(os.Stderr, "warning: plugin model provider %s: %v\n", provider.ID, err)
			}
		}
		for _, chat := range snapshot.ChatModels() {
			if err := model.RegisterModels([]domain.ModelConfig{chat.Config}); err != nil {
				fmt.Fprintf(os.Stderr, "warning: plugin chat model %s: %v\n", chat.Config.Name, err)
				continue
			}
			if err := model.RegisterChatClient(chat.Config.Name, chat.Client); err != nil {
				fmt.Fprintf(os.Stderr, "warning: plugin chat model %s: %v\n", chat.Config.Name, err)
			}
		}
		if err := tools.RegisterExtraTools(snapshot.Tools()); err != nil {
			fmt.Fprintf(os.Stderr, "warning: plugin tools: %v\n", err)
		}
	}
}

// EnsureSearchTools installs fd and ripgrep into the phi bin dir
// (~/.phi/bin) when they are missing from both the bin dir and PATH.
// Failures are non-fatal: the search tools fall back to PATH at runtime
// and report a clear error if truly unavailable.
func EnsureSearchTools(ctx context.Context, proj *project.Project) error {
	return ensureSearchTools(ctx, proj, toolmanager.DownloadTool)
}

type searchToolDownloader func(context.Context, string) (string, error)

func ensureSearchTools(ctx context.Context, proj *project.Project, download searchToolDownloader) error {
	type downloadResult struct {
		index int
		err   error
	}

	tools := []string{"fd", "rg"}
	results := make(chan downloadResult, len(tools))
	scheduled := 0
	installErrors := make([]error, len(tools))
	for index, tool := range tools {
		if !shouldBootstrap(proj, tool) {
			continue
		}
		scheduled++
		go func(index int, tool string) {
			dlCtx, cancel := context.WithTimeout(ctx, bootstrapDownloadTimeout)
			defer cancel()
			_, err := download(dlCtx, tool)
			if err != nil {
				err = fmt.Errorf("%s: %w", tool, err)
			}
			results <- downloadResult{index: index, err: err}
		}(index, tool)
	}

	for range scheduled {
		result := <-results
		installErrors[result.index] = result.err
	}

	joinedErrors := installErrors[:0]
	for _, err := range installErrors {
		if err != nil {
			joinedErrors = append(joinedErrors, err)
		}
	}
	return errors.Join(joinedErrors...)
}

// shouldBootstrap is true when the tool binary is missing from the phi bin
// dir and from PATH, i.e. it needs a download.
func shouldBootstrap(proj *project.Project, name string) bool {
	_, err := proj.Global().LookBin(name)
	return err != nil
}
