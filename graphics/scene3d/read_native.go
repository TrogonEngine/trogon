//go:build !js

package scene3d

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/trogonengine/trogon/content/assets/bake"
)

func readRelative(ctx context.Context, base, name string, progress func(int, int64)) ([]byte, error) {
	if strings.HasPrefix(base, "https://") || strings.HasPrefix(base, "http://") {
		path, err := relativeURL(base, name)
		if err != nil {
			return nil, err
		}
		return readSource(ctx, path, progress, true)
	}
	f, err := os.OpenInRoot(filepath.Dir(base), filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("scene3d: glTF resource must be a regular file")
	}
	return readStream(ctx, f, info.Size(), progress)
}

func readAsset(ctx context.Context, path string, progress func(int, int64)) ([]byte, error) {
	return readSource(ctx, path, progress, false)
}

func readSource(ctx context.Context, path string, progress func(int, int64), relative bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var r io.ReadCloser
	total := int64(-1)
	if strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "http://") {
		client := http.Client{Timeout: 30 * time.Second}
		if relative {
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("scene3d: HTTP %s", resp.Status)
		}
		r = resp.Body
		total = resp.ContentLength
	} else {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		r = f
		if info, err := f.Stat(); err == nil {
			total = info.Size()
		}
	}
	defer r.Close()
	return readStream(ctx, r, total, progress)
}

func readStream(ctx context.Context, r io.Reader, total int64, progress func(int, int64)) ([]byte, error) {
	if total > maxFile {
		return nil, errors.New("scene3d: file exceeds 64 MiB")
	}
	progress(0, total)
	var data []byte
	buf := make([]byte, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := r.Read(buf)
		if n > maxFile-len(data) {
			return nil, errors.New("scene3d: file exceeds 64 MiB")
		}
		if data == nil && n > 0 && total > 0 {
			data = make([]byte, 0, total)
		}
		data = append(data, buf[:n]...)
		progress(n, total)
		if err == io.EOF {
			return data, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

func hasDecoder() bool { _, err := exec.LookPath("node"); return err == nil }

func assetDecoder() bake.Decoder { return nil }
