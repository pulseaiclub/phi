package commands

// AgentsCommands owns the /agents slash command. It opens the sub-agent
// board through the shared HostUI surface, like /diff and /code.
type AgentsCommands struct {
	ui HostUI
}

// Register wires /agents into r.
func (a *AgentsCommands) Register(r *CommandRegistry) {
	r.Register(Command{
		Name:        "agents",
		Description: "Sub-agent board — roles, live tool calls, results (/agents)",
		Slash:       true,
		Insert:      "/agents",
		Run: func(_ Context, _ []string) {
			if a.ui != nil {
				a.ui.OpenAgents()
			}
		},
	})
}
