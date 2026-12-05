package lsp

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// ServerDef describes one language server phi knows how to drive: how to run
// it and which files it owns. Nothing here is required for phi to work; a
// server is used only when its binary is found on PATH or in one of the
// folders installers commonly use.
type ServerDef struct {
	// Name is the stable identifier ("gopls"), used for status reporting.
	Name string
	// Cmd is the argv. Cmd[0] may be a bare binary name; the Manager resolves
	// it against PATH and common install dirs before spawning.
	Cmd []string
	// Exts are the file extensions this server claims, lowercase with a dot
	// (".go").
	Exts []string
	// LangIDs maps extensions to the LSP languageId for didOpen when it
	// differs from DefaultLang (".tsx" -> "typescriptreact").
	LangIDs map[string]string
	// DefaultLang is the languageId fallback for didOpen.
	DefaultLang string
	// InitOptions is sent verbatim as initializationOptions.
	InitOptions map[string]any
}

// LanguageID picks the languageId for a file path.
func (d ServerDef) LanguageID(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if id, ok := d.LangIDs[ext]; ok && id != "" {
		return id
	}
	return d.DefaultLang
}

// claims reports whether the definition handles a file extension.
func (d ServerDef) claims(ext string) bool { return slices.Contains(d.Exts, ext) }

// resolve returns a copy of def with Cmd[0] resolved to an executable path,
// searching PATH first and then the dirs installers use that are often
// missing from it. ok=false when nothing executable is found.
func (d ServerDef) resolve() (ServerDef, bool) {
	bin, ok := lookPathIn(d.Cmd[0], binDirs())
	if !ok {
		return ServerDef{}, false
	}
	out := d
	out.Cmd = append([]string{bin}, d.Cmd[1:]...)
	return out, true
}

// DefaultServers is the ordered registry. The first entry whose binary exists
// wins for a given extension, so a more capable server listed earlier takes
// precedence.
var DefaultServers = []ServerDef{
	{
		Name: "gopls", Cmd: []string{"gopls"},
		Exts: []string{".go"}, DefaultLang: "go",
	},
	{
		Name: "rust-analyzer", Cmd: []string{"rust-analyzer"},
		Exts: []string{".rs"}, DefaultLang: "rust",
	},
	{
		Name: "pyright", Cmd: []string{"pyright-langserver", "--stdio"},
		Exts: []string{".py", ".pyi"}, DefaultLang: "python",
	},
	{
		Name: "pylsp", Cmd: []string{"pylsp"},
		Exts: []string{".py", ".pyi"}, DefaultLang: "python",
	},
	{
		Name: "typescript-language-server", Cmd: []string{"typescript-language-server", "--stdio"},
		Exts:        []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"},
		LangIDs:     map[string]string{".ts": "typescript", ".tsx": "typescriptreact", ".jsx": "javascriptreact"},
		DefaultLang: "javascript",
	},
	{
		Name: "clangd", Cmd: []string{"clangd", "--background-index"},
		Exts:        []string{".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".m", ".mm"},
		LangIDs:     map[string]string{".c": "c", ".h": "c"},
		DefaultLang: "cpp",
	},
	{
		Name: "zls", Cmd: []string{"zls"},
		Exts: []string{".zig"}, DefaultLang: "zig",
	},
	{
		Name: "lua-language-server", Cmd: []string{"lua-language-server"},
		Exts: []string{".lua"}, DefaultLang: "lua",
	},
	{
		Name: "solargraph", Cmd: []string{"solargraph", "stdio"},
		Exts: []string{".rb"}, DefaultLang: "ruby",
	},
	{
		Name: "jdtls", Cmd: []string{"jdtls"},
		Exts: []string{".java"}, DefaultLang: "java",
	},
}

// binDirs lists folders installers put language-server binaries in that are
// often missing from PATH, so a server installed by hand after phi started is
// still found.
func binDirs() []string {
	var dirs []string
	add := func(elem ...string) { dirs = append(dirs, filepath.Join(elem...)) }
	if v := os.Getenv("GOBIN"); v != "" {
		add(v)
	}
	for _, p := range filepath.SplitList(os.Getenv("GOPATH")) {
		if p != "" {
			add(p, "bin")
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		add(home, "go", "bin")     // go install, default GOPATH
		add(home, ".cargo", "bin") // rustup, cargo install
		add(home, ".local", "bin") // pipx
	}
	// npm puts global packages beside its own executable unless the prefix
	// was moved.
	if npm, err := exec.LookPath("npm"); err == nil {
		add(filepath.Dir(npm))
	}
	switch runtime.GOOS {
	case "darwin":
		add("/opt/homebrew/bin")
		add("/usr/local/bin")
		// Homebrew's llvm is keg-only: clangd is installed but never linked.
		add("/opt/homebrew/opt/llvm/bin")
		add("/usr/local/opt/llvm/bin")
	case "windows":
		if v := os.Getenv("APPDATA"); v != "" {
			add(v, "npm")
		}
		if v := os.Getenv("ProgramFiles"); v != "" {
			add(v, "LLVM", "bin")
		}
	}
	return dirs
}

// lookPathIn resolves name against PATH and then each extra dir. Absolute
// names skip the search: they are already resolved.
func lookPathIn(name string, dirs []string) (string, bool) {
	if filepath.IsAbs(name) {
		//nolint:gosec // G703: the path comes from the local registry or config, like the argv spawn below
		if _, err := os.Stat(name); err == nil {
			return name, true
		}
		return "", false
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	for _, d := range dirs {
		if p, err := exec.LookPath(filepath.Join(d, name)); err == nil {
			return p, true
		}
	}
	return "", false
}

// extOf returns the lowercase extension used for registry lookups.
func extOf(path string) string { return strings.ToLower(filepath.Ext(path)) }
