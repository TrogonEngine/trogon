package clipreview

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/animation/entity"
)

const socketName = "review.sock"

type response struct {
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}

// Call exchanges one message with the specific review panel chosen by the
// operator. A client cannot select a project or a second target in a request.
func Call(dir string, args map[string]json.RawMessage) (json.RawMessage, error) {
	data, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	if _, err := parse(data); err != nil {
		return nil, err
	}
	conn, err := net.DialTimeout("unix", filepath.Join(dir, socketName), 2*time.Second)
	if err != nil {
		return nil, errors.New("open Share animation in Studio and connect to the current session")
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return nil, err
	}
	if _, err = conn.Write(append(data, '\n')); err != nil {
		return nil, err
	}
	var result response
	if err = json.NewDecoder(io.LimitReader(conn, entity.MaxBytes+4096)).Decode(&result); err != nil {
		return nil, err
	}
	if result.Error != "" {
		return nil, errors.New(result.Error)
	}
	if len(result.Data) == 0 {
		return nil, errors.New("missing animation reply")
	}
	return result.Data, nil
}
