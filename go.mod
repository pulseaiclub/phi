module github.com/pulseaiclub/phi

go 1.26.3

require (
	github.com/alecthomas/chroma/v2 v2.27.0
	github.com/pulseaiclub/phi/ext/go v0.26.0
	github.com/pulseaiclub/pli v0.1.0
	github.com/pulseaiclub/sev v0.2.0
	github.com/pulseaiclub/termaidgo v0.1.0
	github.com/pulseaiclub/xui v0.1.10
	github.com/stretchr/testify v1.12.1
	github.com/yuin/goldmark v1.8.7
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/dlclark/regexp2/v2 v2.2.1 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
)

replace github.com/pulseaiclub/phi/ext/go => ./ext/go

// TEMP: kitty paste-events (OSC 5522) live in the local xui checkout until a
// release tag lands; remove this and bump the xui version.
replace github.com/pulseaiclub/xui => ../xuix/xui
