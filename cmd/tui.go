package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"slices"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components/app"
	"github.com/pulseaiclub/phi/internal/project"
	"github.com/pulseaiclub/phi/internal/tui/controller"
	"github.com/pulseaiclub/phi/internal/tui/editor"
)

// runTUI starts the interactive terminal UI (default entrypoint).
func runTUI() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	proj := project.GetDefaultProject()
	if err := proj.LoadConfig(); err != nil {
		fmt.Fprintln(os.Stderr, "phi:", err)
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Configure a model first, then restart:")
		fmt.Fprintln(os.Stderr, "  phi config")
		fmt.Fprintln(os.Stderr, "or set PHI_MODEL and PHI_API_KEY.")
		return exitCode(ExitUsage)
	}

	// Download fd/rg in the background so a cold install does not block the
	// first TUI frame. Failures stay non-fatal (tools fall back to PATH).
	go func() {
		if err := EnsureSearchTools(ctx, proj); err != nil {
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
	ctrl, err := controller.NewControllerWithContext(ctx, bus, proj)
	if err != nil {
		fmt.Fprintln(os.Stderr, "phi:", err)
		return exitCode(ExitError)
	}
	defer ctrl.Close()

	models := proj.Config().AllModels()
	modelNames := make([]string, 0, len(models))
	for _, m := range models {
		modelNames = append(modelNames, m.Name)
	}

	for _, route := range ctrl.Extensions().ExtensionModels() {
		if !slices.Contains(modelNames, route.Reg.Name) {
			modelNames = append(modelNames, route.Reg.Name)
		}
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
	ui := editor.NewEditorWithContext(
		ctx,
		application,
		bus,
		ctrl,
		vx,
		proj.Config().Theme(),
		cwd,
		modelName,
		proj.Config().SkillPaths,
		modelNames,
	)
	redraw.Bind(ui.RequestRedraw)
	ui.StartUpdateCheck(proj.Global().Root())
	ui.StartBranchWatch()
	runErr := application.RunContext(ctx, ui)
	if runErr != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "phi:", runErr)
		return exitCode(ExitError)
	}
	return nil
}
