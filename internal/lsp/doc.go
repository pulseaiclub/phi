// Package lsp is a lean Language Server Protocol client: on-demand language
// servers per file type, document sync, and code-intelligence queries
// (definition, references, hover, document symbols) plus published
// diagnostics.
//
// Everything is best-effort: if a server binary is missing, slow, or broken,
// queries fail with an error and the caller falls back to regex navigation,
// which is always available. Servers spawn lazily on the first query
// touching their file type and shut down with the Manager.
package lsp
