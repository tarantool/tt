module github.com/tarantool/tt/modules/perf

go 1.27.0

require (
	github.com/spf13/cobra v1.10.2
	github.com/stretchr/testify v1.11.1
	github.com/tarantool/go-config/v2 v2.0.2-0.20261116202956-580e0b6621b4
	github.com/tarantool/go-tarantool/v3 v3.0.2
	github.com/tarantool/tt/sdk v0.0.0-0
	github.com/tarantool/tt/sdk/connect v0.0.0-0
	github.com/tarantool/tt/sdk/dial v0.0.0-0
)

require (
	filippo.io/bigmod v0.1.0 // indirect
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/go-json-experiment/json v0.0.0-20260820222146-c27c302e5fc3 // indirect
	github.com/goccy/go-yaml v1.19.2 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/kaptinlin/jsonpointer v0.4.28 // indirect
	github.com/kaptinlin/jsonschema v0.9.8 // indirect
	github.com/mattn/go-pointer v0.0.1 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	github.com/spacemonkeygo/spacelog v0.0.0-20180420211403-2296661a0572 // indirect
	github.com/spf13/pflag v1.0.10 // indirect
	github.com/tarantool/go-gostcrypto v0.1.0 // indirect
	github.com/tarantool/go-gostls v0.1.1 // indirect
	github.com/tarantool/go-iproto v1.1.0 // indirect
	github.com/tarantool/go-openssl v1.4.1 // indirect
	github.com/tarantool/go-option v1.1.0 // indirect
	github.com/tarantool/go-storage/v2 v2.0.1-0.20261030080914-3d28af2e7c8c // indirect
	github.com/tarantool/go-tlsdialer/v2 v2.1.0 // indirect
	github.com/tarantool/tt/sdk/build v0.0.0-0 // indirect
	github.com/vmihailenco/msgpack/v5 v5.4.1 // indirect
	github.com/vmihailenco/tagparser/v2 v2.0.0 // indirect
	go.yaml.in/yaml/v3 v3.0.4 // indirect
	golang.org/x/crypto v0.57.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/term v0.46.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace (
	github.com/tarantool/tt/sdk => ../../sdk
	github.com/tarantool/tt/sdk/build => ../../sdk/build
	github.com/tarantool/tt/sdk/connect => ../../sdk/connect
	github.com/tarantool/tt/sdk/dial => ../../sdk/dial
)
