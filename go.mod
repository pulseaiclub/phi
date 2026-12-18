module github.com/pulseaiclub/phi

go 1.26.3

require (
	github.com/alecthomas/chroma/v2 v2.27.0
	github.com/pulseaiclub/phi/ext/go v0.26.0
	github.com/pulseaiclub/pli v0.1.0
	github.com/pulseaiclub/sev v0.2.0
	github.com/pulseaiclub/termaidgo v0.1.0
	github.com/pulseaiclub/xui v0.2.0
	github.com/stretchr/testify v1.12.1
	github.com/yuin/goldmark v1.8.7
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/itchyny/gojq v0.12.21 // indirect
	github.com/itchyny/timefmt-go v0.1.9 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/term v0.48.0 // indirect
	mvdan.cc/sh/v3 v3.15.0 // indirect
)

require (
	github.com/dlclark/regexp2/v2 v2.2.1 // indirect
	github.com/pulseaiclub/gr v0.3.0
	go.yaml.in/yaml/v3 v3.0.5 // indirect
)

replace github.com/pulseaiclub/phi/ext/go => ./ext/go
