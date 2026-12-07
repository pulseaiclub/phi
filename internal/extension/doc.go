// Package extension is the host side of the PXB extension mechanism: it
// discovers extension directories, spawns each binary, and exposes what the
// extensions registered (tools, slash commands, event intercepts) to the rest
// of phi.
//
// # Layers
//
// The package is split into semantic subpackages with a one-way dependency
// graph, so an extension feature lands in exactly one place (Cordis-style):
//
//	extension/            bootstrap: Load (discover + start)          — agent/tui/cmd entry point
//	├── core/             kernel: Fiber lifecycle + Runner aggregation
//	├── transport/        carrier contracts and factories
//	│   └── stdio/        PXB over a subprocess's stdin/stdout
//	├── ui/               composable host UI: Funcs / Interceptor / Chain / Multi
//	├── loader/           config: phi.yaml manifest + discovery       — which extensions exist
//	├── install/          distribution: install, update, remove, list — cmd is the only consumer
//	└── create/           scaffolding: Materialize (dev/test helper)
//
// Load (load.go) bootstraps: it discovers directories through the loader,
// installs the default stdio factory and starts every extension through core.
// Dependencies point down only: this package → core/transport/loader,
// core → transport → loader and install → loader; create stands alone. Nothing
// imports upward, and loader knows nothing about the processes above it.
//
// See doc/extensions.md for the protocol and the author-facing SDK.
package extension
