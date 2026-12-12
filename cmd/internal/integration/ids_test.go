package integration_test

import (
	"encoding/json"
	"fmt"
	"uuid"
)

// id returns the n-th test UUID.
func id(n int) uuid.UUID { return uuid.MustParse(fmt.Sprintf("00000000-0000-7000-8000-%012x", n)) }

// raw encodes v as JSON.
func raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
