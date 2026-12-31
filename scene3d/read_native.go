//go:build !js

package scene3d

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func readFile(path string) ([]byte, error) {
	var r io.ReadCloser
	if strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "http://") {
		client := http.Client{Timeout: 30 * time.Second}
		resp, err := client.Get(path)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("scene3d: HTTP %s", resp.Status)
		}
		r = resp.Body
	} else {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		r = f
	}
	defer r.Close()
	buf, err := io.ReadAll(io.LimitReader(r, maxFile+1))
	if len(buf) > maxFile {
		return nil, errors.New("scene3d: file exceeds 64 MiB")
	}
	return buf, err
}
