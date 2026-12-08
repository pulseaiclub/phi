package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"text/tabwriter"

	cli "github.com/pulseaiclub/pli"

	"github.com/pulseaiclub/phi/internal/mcp"
	"github.com/pulseaiclub/phi/internal/project"
)

var (
	mcpCommand = cli.Command{
		Name: "mcp",
		Desc: "manage MCP servers (list, add, remove, call, doctor)",
		Long: `Set PHI_MCP=off to disable MCP in the agent (mcp:// URLs on ls/read/write).
See doc/mcp.md.`,
	}

	mcpListCommand = cli.Command{
		Name: "list",
		Desc: "list configured servers",
	}

	mcpAddCommand = cli.Command{
		Name:    "add",
		ArgsUse: "<name> -- <cmd> [args...]",
		Desc:    "add a stdio server to ~/.phi/mcp.json",
	}

	mcpRemoveCommand = cli.Command{
		Name:    "remove",
		Aliases: []string{"rm"},
		ArgsUse: "<name>",
		Desc:    "remove a server from user config",
	}

	mcpCallCommand = cli.Command{
		Name:    "call",
		ArgsUse: "<server> <tool> [json]",
		Desc:    "call a tool (optional JSON args object)",
	}

	mcpDoctorCommand = cli.Command{
		Name: "doctor",
		Desc: "check config + connectivity",
	}
)

func init() {
	mcpListCommand.Run = func(args []string, _ cli.Flags) error {
		if err := rejectArgs(&mcpListCommand, args); err != nil {
			return err
		}
		return mcpList()
	}
	mcpAddCommand.Run = func(args []string, _ cli.Flags) error { return mcpAdd(args) }
	mcpRemoveCommand.Run = func(args []string, _ cli.Flags) error { return mcpRemove(args) }
	mcpCallCommand.Run = func(args []string, _ cli.Flags) error { return mcpCall(args) }
	mcpDoctorCommand.Run = func(args []string, _ cli.Flags) error {
		if err := rejectArgs(&mcpDoctorCommand, args); err != nil {
			return err
		}
		return mcpDoctor()
	}

	mcpCommand.Add(
		&mcpListCommand,
		&mcpAddCommand,
		&mcpRemoveCommand,
		&mcpCallCommand,
		&mcpDoctorCommand,
	)
}

// mcpNoServersHint is printed by both `phi mcp list` and `phi mcp doctor` when
// no server is configured. Nothing is broken in that case, so neither command
// treats it as a failure.
const mcpNoServersHint = "(no servers — try: phi mcp add fetch -- npx -y @modelcontextprotocol/server-fetch)"

func mcpList() error {
	servers, err := mcp.Load(project.GetDefaultProject().MCPConfigFile())
	if err != nil {
		return err
	}
	writeMCPList(os.Stdout, servers)
	return nil
}

func writeMCPList(w io.Writer, servers map[string]mcp.ServerConfig) {
	if len(servers) == 0 {
		fmt.Fprintln(w, mcpNoServersHint)
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tTRANSPORT\tADDRESS")
	for _, name := range sortedKeys(servers) {
		cfg := servers[name]
		address := cfg.URL
		if !cfg.IsHTTP() {
			cmd, _ := cfg.CmdLine()
			address = strings.Join(cmd, " ")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", name, transportLabel(cfg), address)
	}
	_ = tw.Flush()
}

// transportLabel names how a server is reached. The HTTP family
// (http, streamable-http, sse) prints as "http": those are wire details of one
// transport, and a single label keeps the column readable. An empty Transport
// is stdio, as in the config. An unrecognized value is shown as-is instead of
// being folded into stdio, so a typo in the config stays visible.
func transportLabel(cfg mcp.ServerConfig) string {
	if cfg.IsHTTP() {
		return "http"
	}
	if cfg.IsStdio() {
		return "stdio"
	}
	return strings.TrimSpace(cfg.Transport)
}

func sortedKeys(m map[string]mcp.ServerConfig) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func mcpAdd(args []string) error {
	if len(args) == 0 {
		return mcpAddCommand.Usagef("missing <name> -- <command> [args…]")
	}
	name := args[0]
	rest := args[1:]
	// allow optional "--" (Parse already strips a lone "--")
	if len(rest) > 0 && rest[0] == "--" {
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return mcpAddCommand.Usagef("missing command after --")
	}
	cfg := mcp.ServerConfig{
		Transport: "stdio",
		Command:   rest[:1],
		Args:      rest[1:],
	}
	if err := mcp.AddServer(name, cfg); err != nil {
		return err
	}
	fmt.Printf("added %s\n", name)
	return nil
}

func mcpRemove(args []string) error {
	if len(args) != 1 {
		return mcpRemoveCommand.Usagef("expected <name>")
	}
	ok, err := mcp.RemoveServer(args[0])
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%q not in user config", args[0])
	}
	fmt.Printf("removed %s\n", args[0])
	return nil
}

func mcpCall(args []string) error {
	if len(args) < 2 {
		return mcpCallCommand.Usagef("expected <server> <tool> [json-args]")
	}
	server, tool := args[0], args[1]
	argMap := map[string]any{}
	if len(args) >= 3 {
		raw := strings.Join(args[2:], " ")
		if err := json.Unmarshal([]byte(raw), &argMap); err != nil {
			return mcpCallCommand.Usagef("args must be a JSON object: %v", err)
		}
	}
	root, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	pool, err := mcp.LoadPoolWithContext(root, project.GetDefaultProject().MCPConfigFile())
	if err != nil {
		return err
	}
	if pool == nil {
		return errors.New("MCP disabled (PHI_MCP=off)")
	}
	defer func() { _ = pool.Close() }()

	ctx, cancel := context.WithTimeout(root, remoteCommandTimeout)
	defer cancel()
	out, err := pool.Call(ctx, server, tool, argMap)
	if err != nil {
		return err
	}
	fmt.Println(out)
	return nil
}

func mcpDoctor() error {
	if mcp.Disabled() {
		fmt.Println("PHI_MCP=off — MCP disabled")
		return nil
	}
	root, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	pool, err := mcp.LoadPoolWithContext(root, project.GetDefaultProject().MCPConfigFile())
	if err != nil {
		return err
	}
	defer func() { _ = pool.Close() }()

	// LoadPool only returns a nil pool when MCP is off, which was handled
	// above, and HasServers is nil-safe.
	hasServers := pool.HasServers()
	var results []mcp.DoctorResult
	if hasServers {
		ctx, cancel := context.WithTimeout(root, remoteCommandTimeout)
		defer cancel()
		results = pool.Doctor(ctx)
	}
	return writeMCPDoctor(os.Stdout, hasServers, results)
}

// writeMCPDoctor prints the doctor report. Nothing configured (hasServers
// false) is a hint and a zero exit, exactly like `phi mcp list`; with servers
// configured, one line is printed per server and the command fails only when a
// server did not answer.
func writeMCPDoctor(w io.Writer, hasServers bool, results []mcp.DoctorResult) error {
	if !hasServers {
		fmt.Fprintln(w, mcpNoServersHint)
		return nil
	}
	fail := 0
	for _, r := range results {
		status := "ok"
		if !r.OK {
			status = "FAIL"
			fail++
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", status, r.Name, r.Detail)
	}
	if fail > 0 {
		return exitCode(ExitError)
	}
	return nil
}
