// Package specialist defines sub-agent manifests: markdown files with YAML
// frontmatter plus an instructions body, resolved through a three-tier
// registry (built-in, user ~/.phi/specialists, project <root>/.phi/specialists).
//
// The layering mirrors a capability profile: a manifest names its description,
// an optional model override, and the tool categories or tool ids the child
// engine may use. Child engines run in-process; manifests can never grant the
// agent_* tools, so sub-agents cannot spawn further sub-agents.
package specialist
