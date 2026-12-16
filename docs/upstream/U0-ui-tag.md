# Desktop tests with the software GPU

## Resolution

Upstream closed [ui#285](https://github.com/gogpu/ui/issues/285) on
2026-12-14. [The fix](https://github.com/gogpu/ui/commit/a7ae6eb7a813df066977715c835b53ff460fa47f)
uses the device from `wgputest`. UI v0.1.56 requires wgpu v0.35.7.
Use the versions selected by the release when checking the fix.

Run in an empty directory.

```sh
GOWORK=off go mod init example.org/desktop-check
GOWORK=off go get github.com/gogpu/ui@v0.1.56
GOWORK=off CGO_ENABLED=0 go test -mod=mod -count=1 -run '^TestSoftwarePipeline_' github.com/gogpu/ui/desktop
```

All three software pipeline tests passed on Linux amd64 on 2026-12-16.
The same tests passed against the SDK's [UI fork](https://github.com/TrogonEngine/ui/blob/b0d950ae7dc91778c85d46d3e4723ea57a74baa3/desktop/software_e2e_test.go).
From the SDK root, check the pinned module with the following command.

```sh
GOWORK=off CGO_ENABLED=0 go test -mod=readonly -count=1 -run '^TestSoftwarePipeline_' github.com/trogonengine/ui/desktop
```

## Original report for v0.1.55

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
