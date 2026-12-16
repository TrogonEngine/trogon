package main

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/cmd/internal/netcode"
)

// A guest learns from its invitation what it needs, and a damaged one is
// refused.
func TestInvitation(t *testing.T) {
	game := seat{seed: 1 << 63, key: netcode.GenerateKey(), secret: netcode.GenerateSecret()}
	one, two := netcode.GenerateKey(), netcode.GenerateKey()
	game.keys = []netcode.PublicKey{game.key.Public(), one.Public(), two.Public()}
	text := invitation("127.0.0.1:7777", game, 2, two)
	got, err := parseInvitation(" " + text + "\n")
	if err != nil {
		t.Fatal(err)
	}
	if got.player != 2 || got.seed != game.seed || got.host != netip.MustParseAddrPort("127.0.0.1:7777") ||
		got.key.Public() != two.Public() || !got.secret.Equal(game.secret) || !slices.Equal(got.keys, game.keys) {
		t.Errorf("got %+v", got)
	}

	address, code, _ := strings.Cut(text, "/")
	for name, bad := range map[string]string{
		"empty":           "",
		"no code":         address,
		"cut short":       text[:len(text)-5],
		"one player":      address + "/" + code[:len(code)/2],
		"not base64":      text + "!",
		"no port":         "127.0.0.1/" + code,
		"no address":      "/" + code,
		"another's key":   invitation(address, game, 1, two),
		"the host itself": invitation(address, game, 0, game.key),
		"no such player":  invitation(address, game, 3, two),
	} {
		if got, err := parseInvitation(bad); err == nil {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}
