package main

import (
	"context"
	"os"
	"os/signal"

	cli "github.com/pulseaiclub/pli"

	"github.com/pulseaiclub/phi/internal/util/update"
	"github.com/pulseaiclub/phi/internal/version"
)

var updateCommand = cli.Command{
	Name: "update",
	Desc: "install the latest release",
	Long: `Environment:
  PHI_SKIP_VERSION_CHECK  skip startup version checks in the TUI
  GITHUB_TOKEN            optional; raises GitHub API rate limits`,
	Flags: []cli.Flag{
		cli.Bool("check", "", "query the latest release without installing"),
	},
}

func init() {
	// Assigned here: the guard refers back to updateCommand, which Go rejects
	// as an initialization cycle inside the literal.
	updateCommand.Run = func(args []string, f cli.Flags) error {
		if err := rejectArgs(&updateCommand, args); err != nil {
			return err
		}
		if f.Bool("check") {
			root, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			ctx, cancel := context.WithTimeout(root, update.DefaultCheckTimeout)
			defer cancel()
			return update.CheckOnly(ctx, version.Version)
		}
		root, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		ctx, cancel := context.WithTimeout(root, update.DefaultInstallTimeout)
		defer cancel()
		return update.Install(ctx, update.InstallOptions{
			Current: version.Version,
			Stdout:  os.Stdout,
		})
	}
}
