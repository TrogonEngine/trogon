# UI and audio API snapshots

From the SDK root run the following commands with Trogon Go on PATH. The generator loads the public packages of the selected folder with workspace overrides disabled. It excludes internal helpers, tools, commands and examples.

```sh
go test ./tools/apigolden
for target in linux/amd64 windows/amd64 darwin/arm64; do
    os=${target%/*}
    arch=${target#*/}
    go run ./tools/apigolden -folder presentation/ui -goos "$os" -goarch "$arch" -out "tools/apigolden/testdata/ui/api_$os.txt"
    if [ "$os" != darwin ]; then
        go run ./tools/apigolden -folder audio/drivers -goos "$os" -goarch "$arch" -out "tools/apigolden/testdata/audio/api_$os.txt"
    fi
done
```

Review the signature changes in `git diff -- tools/apigolden/testdata`. The snapshots include the style and host audio packages. The generator combines the original [UI](../../presentation/ui/LICENSE) and [audio](../../audio/drivers/LICENSE) tools.
