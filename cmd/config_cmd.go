package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/pulseaiclub/xui"

	cli "github.com/pulseaiclub/pli"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/app"
	"github.com/pulseaiclub/phi/internal/project"
	"github.com/pulseaiclub/phi/internal/tui/configui"
)

var configCommand = cli.Command{
	Name: "config",
	Desc: "edit the meta config in a terminal UI",
	Long: `Edit the meta config in a full-screen terminal UI (models, skills,
sub-agents, theme). Changes are written only on save; the previous file
is kept next to it as config.yaml.bak.`,
}

func init() {
	// Assigned here: the guard refers back to configCommand, which Go rejects
	// as an initialization cycle inside the literal.
	configCommand.Run = func(args []string, _ cli.Flags) error {
		if err := rejectArgs(&configCommand, args); err != nil {
			return err
		}
		return runConfigEditor()
	}
}

// runConfigEditor opens ~/.phi/config.yaml in the config form.
func runConfigEditor() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	proj := project.GetDefaultProject()
	path := proj.Global().ConfigFile()

	doc, err := project.ReadConfigDoc(path)
	if err != nil {
		return err
	}

	// The form opens in the theme the file selects; its Appearance row re-colors
	// the form live while cycling.
	theme := components.DefaultTheme()
	if th, ok := components.ThemeByName(doc.Theme); ok {
		theme = th
	}

	vx, err := xui.New(xui.Options{Mouse: true, BracketedPaste: true})
	if err != nil {
		fmt.Fprintln(os.Stderr, "phi: terminal UI:", err)
		return exitCode(ExitError)
	}
	defer func(vx *xui.XUI) {
		if err := vx.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "phi: close terminal:", err)
		}
	}(vx)

	application := app.NewApp(vx)
	ui := configui.NewWithContext(
		ctx,
		doc,
		path,
		proj.Global().SkillsDir(),
		theme,
		fetchModels,
		application.RequestRedraw,
	)
	if err := application.RunContext(ctx, ui); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "phi:", err)
		return exitCode(ExitError)
	}
	return nil
}
