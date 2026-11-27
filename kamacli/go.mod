module github.com/ngicks/kama/kamacli

go 1.27.0

require (
	github.com/ngicks/go-common/atomicsignal v0.0.2
	github.com/ngicks/go-common/contextkey v0.3.0
	github.com/ngicks/kama/kamalib v0.0.0
	github.com/ngicks/opiter v0.0.0-20261125032700-03a99644b6ce
	github.com/ngicks/option v0.0.5
	github.com/spf13/cobra v1.10.2
	gotest.tools/v3 v3.5.2
)

require (
	github.com/google/go-cmp v0.7.0 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	github.com/spf13/pflag v1.0.10 // indirect
	go.yaml.in/yaml/v4 v4.0.0-rc.5 // indirect
)

// The library modules live next to this one and are not released.
replace (
	github.com/ngicks/kama/kamalib => ../kamalib
	github.com/ngicks/kama/kamaruntime => ../kamaruntime
)
