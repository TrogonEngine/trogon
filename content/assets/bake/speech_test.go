package bake

import (
	"os/exec"
	"testing"
)

func TestSpeech(t *testing.T) {
	if _, err := exec.LookPath("espeak-ng"); err != nil {
		t.Skip("no eSpeak NG")
	}
	c, err := Speech(t.Context(), "Hello", "en", 170)
	if err != nil || len(c.PCM) < 100 || c.Rate < 8000 {
		t.Fatal(err)
	}
}
