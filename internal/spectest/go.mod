module github.com/sparklecomputer/sparkle-go/internal/spectest

go 1.24.0

require (
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
	github.com/sparklecomputer/sparkle-go v0.0.0
	go.yaml.in/yaml/v3 v3.0.6
)

require golang.org/x/text v0.14.0 // indirect

replace github.com/sparklecomputer/sparkle-go => ../..
