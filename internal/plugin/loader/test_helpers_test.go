package loader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// runtimeContextKey namespaces context values set by the runtime tests.
type runtimeContextKey string

func writePlugin(t *testing.T, root, name, entry string) {
	t.Helper()
	dir := filepath.Join(root, name, "src", name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "init.lua"), []byte(entry), 0o644))
}

func pluginWithTool(pluginID, toolName string) string {
	entry := `local M = { id = "PLUGIN", api = 1 }
M.setup = function(plugin)
  plugin.tool({name = "NAME", description = "tool", input = plugin.schema.object({}), run = function() return "ok" end})
end
return M
`
	entry = strings.ReplaceAll(entry, "PLUGIN", strings.TrimSpace(pluginID))
	return strings.ReplaceAll(entry, "NAME", toolName)
}
