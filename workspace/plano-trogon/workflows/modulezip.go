// Build a private Go module archive with the same file exclusions as Go.
// Run from the SDK's tools/lint module to use its pinned golang.org/x/mod.
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"golang.org/x/mod/module"
	"golang.org/x/mod/sumdb/dirhash"
	"golang.org/x/mod/zip"
)

func main() {
	if len(os.Args) != 5 {
		log.Fatal("usage: modulezip module version directory archive")
	}
	mod := module.Version{Path: os.Args[1], Version: os.Args[2]}
	src, name := os.Args[3], os.Args[4]
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		log.Fatal(err)
	}
	if err = zip.CreateFromDir(f, mod, src); err != nil {
		log.Fatal(err)
	}
	if err = f.Close(); err != nil {
		log.Fatal(err)
	}
	sum, err := dirhash.HashZip(name, dirhash.Hash1)
	if err != nil {
		log.Fatal(err)
	}
	modSum, err := dirhash.Hash1([]string{"go.mod"}, func(file string) (io.ReadCloser, error) {
		return os.Open(filepath.Join(src, file))
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(mod.Path, mod.Version, sum)
	fmt.Println(mod.Path, mod.Version+"/go.mod", modSum)
}
