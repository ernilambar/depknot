module example.com/fixture

go 1.24

require (
	github.com/example/needsgo v1.0.0
	github.com/example/pseudo v0.0.0-20240101000000-abcdefabcdef
	github.com/example/replaced v1.0.0
	github.com/example/retracted v1.0.0
	github.com/spf13/cobra v1.8.0
	gopkg.in/yaml.v2 v2.4.0
)

require github.com/spf13/pflag v1.0.5 // indirect

replace github.com/example/replaced => ../replaced
