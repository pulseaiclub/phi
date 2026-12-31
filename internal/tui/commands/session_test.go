package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/agent"
	"github.com/pulseaiclub/phi/internal/agent/prompt"
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/job"
	llmclient "github.com/pulseaiclub/phi/internal/llm/client"
	"github.com/pulseaiclub/phi/internal/mcp"
	"github.com/pulseaiclub/phi/internal/project"
	modelcfg "github.com/pulseaiclub/phi/internal/project/model"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tools"
	"github.com/pulseaiclub/phi/internal/tools/agenttool"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

func TestSessionCommands_ShowOpensPicker(t *testing.T) {
	ctrl := newSessionCommandController(t)
	dir := ctrl.SessionDir()
	m, err := session.NewSessionManager(dir, session.WithSessionDir(dir), session.WithShouldFlush(true))
	require.NoError(t, err)
	_, err = m.Append(core.Message{Role: core.RoleUser, Content: "hello world"})
	require.NoError(t, err)
	_, err = m.Append(core.Message{Role: core.RoleAssistant, Content: "ok"})
	require.NoError(t, err)

	bus := controller.NewBus(nil)
	comp := &stubBuiltinComposer{}
	s := &SessionCommands{Ctrl: ctrl, Bus: bus, composer: comp}
	s.Show()
	require.Len(t, comp.sessionItems, 1)
	assert.Equal(t, m.ID(), comp.sessionItems[0].ID)
	require.NotNil(t, comp.sessionAccept, "accept must reach the command handlers")
	assert.Equal(t, "hello world", comp.sessionItems[0].Preview)
}

func TestSessionCommands_ShowEmptyToasts(t *testing.T) {
	ctrl := newSessionCommandController(t)
	bus := controller.NewBus(nil)
	comp := &stubBuiltinComposer{}
	s := &SessionCommands{Ctrl: ctrl, Bus: bus, composer: comp}
	s.Show()
	assert.Contains(t, drainToast(t, bus), "No sessions")
	assert.Nil(t, comp.sessionAccept, "empty listing must not arm an accept path")
}

func TestSessionCommands_AcceptBlocksWhenBusy(t *testing.T) {
	bus := controller.NewBus(nil)
	s := &SessionCommands{Bus: bus, ui: &stubHost{stream: true}}
	s.Accept("abc")
	assert.Contains(t, drainToast(t, bus), "Cannot resume")
}

func TestSessionCommands_NewSessionBlocksWhenBusy(t *testing.T) {
	bus := controller.NewBus(nil)
	s := &SessionCommands{Bus: bus, ui: &stubHost{stream: true}}
	s.NewSession()
	assert.Contains(t, drainToast(t, bus), "Cannot start a new session")
}

func TestSessionCommands_ForkBlocksWhenBusy(t *testing.T) {
	bus := controller.NewBus(nil)
	s := &SessionCommands{Bus: bus, ui: &stubHost{stream: true}}
	s.Fork(nil)
	assert.Contains(t, drainToast(t, bus), "Cannot fork while a reply or command is running")
}

func TestSessionCommands_ForkRejectsArguments(t *testing.T) {
	bus := controller.NewBus(nil)
	s := &SessionCommands{Bus: bus, ui: &stubHost{}}
	s.Fork([]string{"later"})
	assert.Contains(t, drainToast(t, bus), "Usage: /fork")

	reg := NewCommandRegistry()
	s.Register(reg)
	assert.True(t, reg.DispatchSlash("/fork now", NewContext(bus)))
	assert.Contains(t, drainToast(t, bus), "Usage: /fork", "arguments must not fall through to a prompt")
}

func TestSessionCommands_DeleteRemovesAndRefreshes(t *testing.T) {
	ctrl := newSessionCommandController(t)
	dir := ctrl.SessionDir()
	// Managers only persist once an assistant message exists (hasAssistantMsg
	// gates flushing), so each fixture needs both roles to hit the disk.
	current, err := session.NewSessionManager(dir, session.WithSessionDir(dir), session.WithShouldFlush(true))
	require.NoError(t, err)
	_, err = current.Append(core.Message{Role: core.RoleUser, Content: "keep me"})
	require.NoError(t, err)
	_, err = current.Append(core.Message{Role: core.RoleAssistant, Content: "ok"})
	require.NoError(t, err)
	other, err := session.NewSessionManager(dir, session.WithSessionDir(dir), session.WithShouldFlush(true))
	require.NoError(t, err)
	_, err = other.Append(core.Message{Role: core.RoleUser, Content: "delete me"})
	require.NoError(t, err)
	_, err = other.Append(core.Message{Role: core.RoleAssistant, Content: "ok"})
	require.NoError(t, err)

	bus := controller.NewBus(nil)
	comp := &stubBuiltinComposer{}
	s := &SessionCommands{Ctrl: ctrl, Bus: bus, composer: comp}
	s.Delete(other.ID())

	assert.Contains(t, drainToast(t, bus), "Deleted")
	require.Len(t, comp.refreshedSessions, 1)
	assert.Equal(t, current.ID(), comp.refreshedSessions[0].ID, "deleted session is gone from the refreshed list")
	list, err := session.ListSessions(dir)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, current.ID(), list[0].ID)
}

func TestSessionCommands_DeleteBlocksWhenBusy(t *testing.T) {
	bus := controller.NewBus(nil)
	s := &SessionCommands{Bus: bus, ui: &stubHost{stream: true}}
	s.Delete("abc")
	assert.Contains(t, drainToast(t, bus), "Cannot delete")
}

func TestSessionCommands_DeleteUnknownIdToastsAndKeepsList(t *testing.T) {
	ctrl := newSessionCommandController(t)
	dir := ctrl.SessionDir()
	m, err := session.NewSessionManager(dir, session.WithSessionDir(dir), session.WithShouldFlush(true))
	require.NoError(t, err)
	_, err = m.Append(core.Message{Role: core.RoleUser, Content: "hi"})
	require.NoError(t, err)
	_, err = m.Append(core.Message{Role: core.RoleAssistant, Content: "ok"})
	require.NoError(t, err)

	bus := controller.NewBus(nil)
	comp := &stubBuiltinComposer{}
	s := &SessionCommands{Ctrl: ctrl, Bus: bus, composer: comp}
	s.Delete("nosuchsession")
	assert.Contains(t, drainToast(t, bus), "not found")
	assert.Nil(t, comp.refreshedSessions, "failed delete must not touch the picker")
}

func TestSessionCommands_CompactRejectsArguments(t *testing.T) {
	bus := controller.NewBus(nil)
	s := &SessionCommands{Bus: bus, ui: &stubHost{}}
	s.Compact([]string{"now"})
	assert.Contains(t, drainToast(t, bus), "Usage: /compact")
}

func TestSessionCommands_CompactBlocksWhenBusy(t *testing.T) {
	bus := controller.NewBus(nil)
	s := &SessionCommands{Bus: bus, ui: &stubHost{stream: true}}
	s.Compact(nil)
	assert.Contains(t, drainToast(t, bus), "Cannot compact")
}

func newSessionCommandController(t *testing.T) *controller.EngineController {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PHI_MODEL", "primary")
	t.Setenv("PHI_API_KEY", "test-key")
	t.Setenv("PHI_BASE_URL", "http://127.0.0.1:9")
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".phi"), 0o700))
	configText := fmt.Sprintf(
		"models:\n  - name: primary\n    api: OpenAI\n    api_key: test-key\n    base_url: %q\n",
		"http://127.0.0.1:9",
	)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".phi", "config.yaml"), []byte(configText), 0o600))
	proj, err := project.Discover(t.TempDir())
	require.NoError(t, err)
	bus := controller.NewBus(nil)
	require.NoError(t, proj.LoadConfig())
	config := proj.Config()
	modelCfg := config.Model()
	roleModels := config.Agents.Models.RoleOverrides()
	sess, err := agent.NewSession(
		agent.WithCwd(proj.Root()),
		agent.WithSessionDir(proj.SessionDir()),
		agent.WithPersist(true),
		agent.WithModel(modelCfg.Name),
	)
	require.NoError(t, err)
	jobs, err := agent.NewJobManager(
		proj.JobsDir(),
		map[job.Role]core.ModelConfig{job.RoleExplore: modelCfg, job.RoleReview: modelCfg, job.RoleWorker: modelCfg},
		job.WithMaxConcurrent(config.Agents.MaxConcurrent),
	)
	require.NoError(t, err)
	mcpPool, err := mcp.LoadPool(proj.MCPConfigFile())
	require.NoError(t, err)
	runtimeJobs := jobs
	if !config.Agents.Enabled {
		runtimeJobs = nil
	}
	base := tools.DefaultTools(mcpPool, modelCfg.SkillPaths...)
	base = append(base, tools.ExtraTools()...)
	if runtimeJobs != nil {
		base = append(
			base,
			agenttool.AgentTools(
				agenttool.WithManager(runtimeJobs),
				agenttool.WithParentID(sess.ID),
				agenttool.WithCatalog(agent.RoleCatalog(config.AgentPaths)),
			)...)
	}
	defs := tooldef.Definitions(base)
	system := prompt.Build(
		sess.Cwd(),
		modelCfg.SkillPaths,
		runtimeJobs != nil,
		agent.AgentsCatalogLine(config.AgentPaths),
		0,
		nil,
	)
	eng, err := agent.NewEngine(
		modelCfg,
		sess,
		llmclient.NewClient(modelCfg, modelcfg.HooksForConfig(modelCfg), defs, system),
		agent.NewExecutor(tooldef.NewRegistry(base), sess.Cwd()),
	)
	require.NoError(t, err)
	ctrl, err := controller.NewController(
		bus,
		proj,
		modelCfg,
		roleModels,
		config.Agents.Enabled,
		sess,
		jobs,
		mcpPool,
		eng,
	)
	require.NoError(t, err)
	t.Cleanup(ctrl.Close)
	return ctrl
}
