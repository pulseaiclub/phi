# Security Policy

## Supported versions

Security fixes land on the latest release of [phi](https://github.com/pulseaiclub/phi).
Please upgrade before reporting issues that are already fixed on `main`.

## Reporting a vulnerability

Please **do not** open a public issue with exploit detail.

Prefer one of:

1. [GitHub private security advisories](https://github.com/pulseaiclub/phi/security/advisories/new)
2. A minimal private report to the PulseAI Club maintainers via GitHub

Include: phi version / commit, OS, steps to reproduce, and impact.

We aim to acknowledge reports quickly and coordinate disclosure after a fix
is available.

## AI-assisted reports

Automated scanning and AI assistance are welcome, but the report must say so
plainly. If an AI / large language model produced or drafted any part of the
finding, state in the report:

- **Model**: which AI system and version was used (e.g. `claude-sonnet-4-5`,
  `gpt-5`, `gemini-2.5-pro`). Write `n/a` if no AI was involved.
- **Human review**: whether a human reviewed the claim, and who.
- **Reproduced**: whether a human reproduced the issue on a real phi build
  (`phi --version` / commit), or if it is unverified model output.

Unreviewed, unreproduced model output is still accepted, but it is triaged as a
hypothesis, not a confirmed vulnerability, and it may be closed without a fix.
Do not paste raw model transcripts; give the minimal steps that a maintainer can
run.

## Scope

In scope examples:

- Permission gate bypasses that allow unexpected destructive tool use
- Path traversal or workspace escape around `workspace_only_writes`
- Supply-chain issues in release artifacts or install scripts

Out of scope examples:

- Issues that require a malicious model provider already trusted by the user
- Vulnerabilities only present in third-party MCP servers or extensions you installed
- Social engineering of API keys stored in the user’s own config
