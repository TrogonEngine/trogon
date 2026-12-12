module github.com/trogonengine/trogon/tools/lint

go 1.27

toolchain go1.27.1

require (
	golang.org/x/mod v0.43.0
	golang.org/x/tools v0.53.0
)

require (
	github.com/aclements/go-moremath v0.0.0-20210112150236-f10218a38794 // indirect
	golang.org/x/perf v0.0.0-20261208171149-96dec0409c4f // indirect
	golang.org/x/sync v0.25.0 // indirect
)

tool (
	github.com/trogonengine/trogon/tools/lint/cmd/benchgate
	github.com/trogonengine/trogon/tools/lint/cmd/god3lint
	golang.org/x/perf/cmd/benchstat
)
