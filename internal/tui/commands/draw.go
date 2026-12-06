package commands

// DrawCommands owns the /draw slash command: it opens a diagram file in the
// full-screen viewer, and with no path lets the user pick one.
type DrawCommands struct {
	ui HostUI
}

// Register wires /draw into r.
func (d *DrawCommands) Register(r *CommandRegistry) {
	r.Register(Command{
		Name:        "draw",
		Description: "Open a diagram — /draw [path]",
		Slash:       true,
		Insert:      "/draw ",
		Run: func(_ Context, args []string) {
			if d.ui != nil {
				d.ui.OpenDiagram(args)
			}
		},
	})
}
