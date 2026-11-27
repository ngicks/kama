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
	github.com/dave/dst v0.27.3 // indirect
	github.com/google/go-cmp v0.7.0 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/ncruces/go-sqlite3 v0.35.3 // indirect
	github.com/ncruces/go-sqlite3-wasm/v3 v3.2.35304 // indirect
	github.com/ncruces/julianday v1.0.0 // indirect
	github.com/ngicks/go-common/exver v1.2.0 // indirect
	github.com/ngicks/go-fsys-helper/fsutil v0.0.0-20260816154526-c6c8f4c0c36f // indirect
	github.com/ngicks/go-fsys-helper/vroot v0.0.2 // indirect
	github.com/ngicks/go-fsys-helper/vroot-adapter/overlayfs v0.0.0-20261115192526-4e496cb4e8cc // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	github.com/rivo/uniseg v0.4.7 // indirect
	github.com/spf13/pflag v1.0.10 // indirect
	go.starlark.net v0.0.0-20261021141710-4f4267fb140d // indirect
	go.yaml.in/yaml/v4 v4.0.0-rc.5 // indirect
	golang.org/x/mod v0.42.0 // indirect
	golang.org/x/sync v0.24.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/tools v0.52.0 // indirect
)

// The library modules live next to this one and are not released.
replace (
	github.com/ngicks/kama/kamalib => ../kamalib
	github.com/ngicks/kama/kamaruntime => ../kamaruntime
)
