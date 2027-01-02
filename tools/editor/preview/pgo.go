package preview

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
)

// stageProfile keeps unfinished recordings out of *.pprof. Old and new
// previews may overlap while Studio checks the first frame of a replacement.
func stageProfile(dir string) (func(bool) error, error) {
	f, err := os.CreateTemp(dir, ".play-*")
	if err != nil {
		return nil, err
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		return nil, errors.Join(err, f.Close(), os.Remove(f.Name()))
	}
	return func(commit bool) error {
		pprof.StopCPUProfile()
		err := errors.Join(f.Sync(), f.Close())
		if commit && err == nil {
			path := filepath.Join(dir, strings.TrimPrefix(filepath.Base(f.Name()), ".")+".pprof")
			if err = os.Rename(f.Name(), path); err == nil {
				fmt.Fprintln(os.Stderr, "Gameplay CPU profile saved to", path)
				return nil
			}
		}
		return errors.Join(err, os.Remove(f.Name()))
	}, nil
}
