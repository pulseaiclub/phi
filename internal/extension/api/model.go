// Package ext defines the model-only extension contract shared by the host,
// agent and Lua runtime.
package ext

// Connection methods for Model.Conn.
const (
	ConnDirect = ""    // the host connects to BaseURL.
	ConnExt    = "ext" // the Lua stream handler serves requests.
)

// Model registers a model the host can select.
type Model struct {
	Name          string
	Conn          string
	API           string
	BaseURL       string
	APIKey        string
	Preset        string
	ContextWindow int
	ImageEnabled  bool
	ThinkEnabled  bool
	ThinkLevel    string
}

// ModelInvoke is one chat completion served by an extension model. Messages
// and Tools contain the stable JSON shapes used at the extension boundary.
type ModelInvoke struct {
	Model        string
	MessagesJSON []byte
	ToolsJSON    []byte
	SystemPrompt string
	Think        string
}

// ModelStreamEvent is one extension model stream event. Extensions emit deltas;
// the host assembles the final assistant message and emits the done event.
type ModelStreamEvent struct {
	Type      string
	Content   string
	Reasoning string
	ToolCalls []byte
	UsageJSON []byte
	Error     string
}
