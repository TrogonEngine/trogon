//go:build js

package websocket

import (
	"encoding/hex"
	"os"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// TestBrowser plays against the server of TestBrowserClient.
func TestBrowser(t *testing.T) {
	address := os.Getenv("WEBSOCKET_TEST_URL")
	if address == "" {
		t.Skip("run by TestBrowserClient")
	}
	var key netcode.PublicKey
	if _, err := hex.Decode(key[:], []byte(os.Getenv("WEBSOCKET_TEST_KEY"))); err != nil {
		t.Fatal(err)
	}
	if _, err := Dial("http://localhost"); err == nil {
		t.Error("Dial took an http address")
	}
	c, err := Dial(address)
	if err != nil {
		t.Fatal(err)
	}
	if c.Send(0, ServerAddr(), []byte{1}) == nil {
		t.Error("sent before the connection is open")
	}
	end, err := netcode.NewEndpoint(c, netcode.Config{Key: netcode.GenerateKey(), Protocol: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	peer, err := end.Dial(0, ServerAddr(), key)
	if err != nil {
		t.Fatal(err)
	}
	start, sent, got := time.Now(), uint64(0), 0
	for got < 100 {
		now := time.Since(start)
		if now > 10*time.Second || c.Err() != nil {
			t.Fatalf("%d commands came back in %v, error %v", got, now, c.Err())
		}
		end.Poll(now)
		for _, b, ok := peer.RecvCommand(); ok; _, b, ok = peer.RecvCommand() {
			if len(b) != 1 || b[0] != byte(got) {
				t.Fatalf("command %d is %v", got, b)
			}
			got++
		}
		if sent < 100 && peer.SendCommand(sent, []byte{byte(sent)}) == nil {
			sent++
		}
		end.Flush(now)
		time.Sleep(time.Millisecond) // lets the browser work
	}
	end.Close()
	if err := c.Close(); err != nil || c.Err() == nil {
		t.Errorf("Close returns %v, and then the error is %v", err, c.Err())
	}
	time.Sleep(200 * time.Millisecond)

	none, err := Dial("ws://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); none.Err() == nil && time.Now().Before(end); time.Sleep(time.Millisecond) {
	}
	if none.Err() == nil {
		t.Error("no error, and nobody is there")
	}
}
