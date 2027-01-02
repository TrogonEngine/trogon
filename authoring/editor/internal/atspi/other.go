//go:build !linux

package atspi

import (
	"fmt"
	"os"

	"github.com/trogonengine/trogon/authoring/editor/studio"
)

func Start(_ *studio.Config) func() {
	fmt.Fprintln(os.Stderr, "Studio accessibility: -atspi is available on Linux only")
	return func() {}
}
