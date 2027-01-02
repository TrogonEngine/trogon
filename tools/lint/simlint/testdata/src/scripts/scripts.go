package scripts

import "github.com/trogonengine/trogon/foundation/core/script"

func door(c *script.Ctx) {
	defer func() { _ = recover() }() // want "bare recover can swallow script cancellation"
}

var lever = func(*script.Ctx) {
	defer func() { _ = recover() }() // want "bare recover can swallow script cancellation"
}

func ordinary() { defer func() { _ = recover() }() }
