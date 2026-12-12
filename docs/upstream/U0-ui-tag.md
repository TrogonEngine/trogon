On Linux amd64 with Go 1.27.1, the desktop tests from ui v0.1.55 fail to compile when the consuming module uses wgpu v0.35.6. I verified that commit 680fdff770e7 already resolves this. Could you include that fix in the next tag so downstream projects can test the desktop package with the newer GPU stack?

Run in an empty directory.

```sh
go mod init example.org/repro
go get github.com/gogpu/ui@v0.1.55 github.com/gogpu/gogpu@v0.56.0 github.com/gogpu/wgpu@v0.35.6 github.com/gogpu/gg@v0.52.9
CGO_ENABLED=0 go test -mod=mod -run '^$' github.com/gogpu/ui/desktop
```

I expected the test binary to compile. Instead, `desktop/software_e2e_test.go:13` imports `github.com/gogpu/wgpu/hal/software`. Go tries to resolve the missing package at wgpu v0.35.7 and fails there too.

Repeating these steps in a fresh module with `github.com/gogpu/ui@680fdff770e7` succeeds. This report concerns the desktop test build with the versions above. I did not change the dependencies in the ui repository.

Written with AI-assisted tools.
