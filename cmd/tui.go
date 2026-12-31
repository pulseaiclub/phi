package main

import (
	"context"
	"fmt"
	"os"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/agent"
	"github.com/pulseaiclub/phi/internal/components/app"
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/debuglog"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/mcp"
	"github.com/pulseaiclub/phi/internal/project"
	"github.com/pulseaiclub/phi/internal/tui/controller"
	"github.com/pulseaiclub/phi/internal/tui/editor"
)

// runTUI starts the interactive terminal UI (default entrypoint).
func runTUI() error {
	proj := project.GetDefaultProject()
	if err := proj.LoadConfig(); err != nil {
		fmt.Fprintln(os.Stderr, "phi:", err)
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Configure a model first, then restart:")
		fmt.Fprintln(os.Stderr, "  phi config")
		fmt.Fprintln(os.Stderr, "or set PHI_MODEL and PHI_API_KEY.")
		return exitCode(ExitUsage)
	}
	loadPlugins(proj.Config())
	// Plugins register their models after the first resolve, so re-resolve to
	// merge their defaults (base_url, api, limits) into configured entries
	// that only carry an api_key override.
	if err := proj.LoadConfig(); err != nil {
		fmt.Fprintln(os.Stderr, "phi:", err)
		return exitCode(ExitError)
	}

	// Download fd/rg in the background so a cold install does not block the
	// first TUI frame. Failures stay non-fatal (tools fall back to PATH).
	go func() {
		if err := EnsureSearchTools(context.Background(), proj); err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not install search tools:", err)
		}
	}()

	// KittyPasteEvents: kitty paste-events mode (OSC 5522) — image pastes
	// land as xui.KittyPasteEvent; terminals without it fall back to
	// bracketed paste.
	vx, err := xui.New(xui.Options{Mouse: true, BracketedPaste: true, KittyPasteEvents: true})
	if err != nil {
		fmt.Fprintln(os.Stderr, "phi: terminal UI:", err)
		return exitCode(ExitError)
	}
	defer func(vx *xui.XUI) {
		err := vx.Close()
		if err != nil {
			panic(err)
		}
	}(vx)

	redraw := controller.NewRedrawRelay()
	bus := controller.NewBus(redraw.Fire)
	config := proj.Config()
	modelCfg := config.Model()
	roleModels := config.Agents.Models.RoleOverrides()
	jobModels := map[job.Role]core.ModelConfig{
		job.RoleExplore: modelCfg,
		job.RoleReview:  modelCfg,
		job.RoleWorker:  modelCfg,
	}
	for role, name := range roleModels {
		if model, ok := config.FindModel(name); ok {
			jobModels[role] = model
		} else {
			debuglog.Handle(fmt.Errorf("agents: unknown role model %q for %s; using parent", name, role))
		}
	}

	sess, err := agent.NewSession(
		agent.WithCwd(proj.Root()),
		agent.WithSessionDir(proj.SessionDir()),
		agent.WithPersist(true),
		agent.WithModel(modelCfg.Name),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "phi:", err)
		return exitCode(ExitError)
	}
	jobs, err := agent.NewJobManager(
		proj.JobsDir(),
		jobModels,
		job.WithMaxConcurrent(config.Agents.MaxConcurrent),
		job.WithOnTerminal(func(p job.Progress) {
			bus.Publish(controller.JobProgressMsg{Progress: p})
		}),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "phi:", err)
		return exitCode(ExitError)
	}
	mcpPool, loadErr := mcp.LoadPool(proj.MCPConfigFile())
	if loadErr != nil {
		debuglog.Handle(fmt.Errorf("mcp: load: %w", loadErr))
		mcpPool = nil
	}
	var runtimeJobs *job.Manager
	if config.Agents.Enabled {
		runtimeJobs = jobs
	}
	eng, err := agent.NewParentEngine(modelCfg, sess, mcpPool, runtimeJobs, nil)
	if err != nil {
		_ = jobs.Close(context.Background())
		if mcpPool != nil {
			_ = mcpPool.Close()
		}
		fmt.Fprintln(os.Stderr, "phi:", err)
		return exitCode(ExitError)
	}
	ctrl, err := controller.NewController(
		bus, proj, modelCfg, roleModels, config.Agents.Enabled, sess, jobs, mcpPool, eng,
	)
	if err != nil {
		_ = jobs.Close(context.Background())
		if mcpPool != nil {
			_ = mcpPool.Close()
		}
		fmt.Fprintln(os.Stderr, "phi:", err)
		return exitCode(ExitError)
	}
	defer ctrl.Close()

	models := proj.Config().AllModels()
	modelNames := make([]string, 0, len(models))
	for _, m := range models {
		modelNames = append(modelNames, m.Name)
	}

	model := proj.Config().Model()
	modelName := model.Name
	if think := model.Think.Mode; think != "off" && think != "" {
		modelName = fmt.Sprintf("%s::%s", model.Name, string(think))
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "phi: getwd:", err)
		return exitCode(ExitError)
	}

	application := app.NewApp(vx, app.WithAnim(true))
	ui := editor.NewEditor(
		application,
		bus,
		ctrl,
		vx,
		proj.Config().Theme(),
		cwd,
		modelName,
		proj.Config().SkillPaths,
		proj.Global().ShotsFile(),
		proj.ShotsFile(),
		modelNames,
	)
	redraw.Bind(ui.RequestRedraw)
	ui.StartUpdateCheck(proj.Global().Root())
	ui.StartBranchWatch()
	if err := application.Run(ui); err != nil {
		fmt.Fprintln(os.Stderr, "phi:", err)
		return exitCode(ExitError)
	}
	return nil
}
