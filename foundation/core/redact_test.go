package core_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// Secrets of the shapes the redactor knows, made up for the test.
const (
	hexKey   = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	b64Key   = "q8Zr1Vb0Xk3Lw9Pm2Nd7Fh4Tj6Gc5Ys0Ua8Rb1Qe2W"
	b64Std   = "mQ3+v9Zk/2Lp8Rw4Tz7Xb1Nc6Yd0Fh5Gj3Ks9Lm2Pq=="
	jwt      = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4ifQ.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
	agentTok = "token-aaaaaaaaaaaaaaaa" // agentapi accepts any string of 16 or more
	base32   = "TJ4ZQ7XK2M5WBR3HN6YVCDP2EA"
)

func TestRedact(t *testing.T) {
	cases := []struct{ in, want string }{
		{"auth with Bearer " + b64Key + " failed", "auth with Bearer [REDACTED] failed"},
		{"basic Zm9vOmJhcjEyMw==", "basic [REDACTED]"},
		{"token=" + agentTok + "&x=1", "token=[REDACTED]&x=1"},
		{`{"agent_id":"a","token":"` + agentTok + `"}`, `{"agent_id":"a","token":"[REDACTED]"}`},
		{`"api_key": "hunter2hunter2"`, `"api_key": "[REDACTED]"`},
		{"Authorization: Bearer " + b64Key, "Authorization: [REDACTED]"},
		{"Authorization: Bearer " + b64Key + " failed", "Authorization: [REDACTED] failed"},
		{"Authorization: Token hunter2 failed", "Authorization: [REDACTED] failed"},
		{"Proxy-Authorization: Negotiate YIIhunter2==\nHost: a", "Proxy-Authorization: [REDACTED]\nHost: a"},
		{`Authorization: Digest username="al", realm="a b", response="hunter2" sent`, "Authorization: [REDACTED] sent"},
		{"Authorization: AWS4-HMAC-SHA256 Credential=AK/s3, SignedHeaders=host;date, Signature=hunter2", "Authorization: [REDACTED]"},
		{`{"Authorization":"ApiKey \"hunter2\" x","n":1}`, `{"Authorization":"[REDACTED]","n":1}`},
		{"map[Accept:[*/*] Authorization:[Bearer hunter2] Cookie:[a=1; b=hunter2]]", "map[Accept:[*/*] Authorization:[[REDACTED]] Cookie:[[REDACTED]]]"},
		{`{"Cookie":["a=1; b=hunter2"],"Host":["h"]}`, `{"Cookie":["[REDACTED]"],"Host":["h"]}`},
		{"curl -H 'Authorization: Token hunter2' -H 'Cookie: a=1; b=hunter2' host", "curl -H 'Authorization: [REDACTED]' -H 'Cookie: [REDACTED]' host"},
		{"Cookie: a=1; b=hunter2; c=swordfish failed", "Cookie: [REDACTED] failed"},
		{`Cookie: a="x y"; b=hunter2`, "Cookie: [REDACTED]"},
		{"Set-Cookie: sid=hunter2; Path=/; HttpOnly, user=swordfish; Secure", "Set-Cookie: [REDACTED]"},
		{"authorization=hunter2 path=/v1", "authorization=[REDACTED] path=/v1"},
		{"X-Session-Token: abc123, next", "X-Session-Token: [REDACTED], next"},
		{"password = 'swordfish' ok", "password = '[REDACTED]' ok"},
		{`{"user":"al","password":"correct horse battery staple"}`, `{"user":"al","password":"[REDACTED]"}`},
		{`password: "hunter2, swordfish" ok`, `password: "[REDACTED]" ok`},
		{`{"password":"abc\"defghij","n":1}`, `{"password":"[REDACTED]","n":1}`},
		{`{"password":"abc\\","n":"x"}`, `{"password":"[REDACTED]","n":"x"}`},
		{`{"password":"","n":"x"}`, ""},
		{`"password":"hunter2 sword`, `"password":"[REDACTED]`},
		{`body "{\"token\":\"hunter2 sword\",\"n\":\"x\"}"`, `body "{\"token\":\"[REDACTED]\",\"n\":\"x\"}"`},
		{`body "{\"token\":\"a\\\"b c\\\\\",\"n\":1}"`, `body "{\"token\":\"[REDACTED]\",\"n\":1}"`},
		{`body "{\"token\":\"hunter2 sw" n=1`, `body "{\"token\":\"[REDACTED]" n=1`},
		{`"{\\\"token\\\": \\\"a b\\\", \\\"n\\\": 1}"`, `"{\\\"token\\\": \\\"[REDACTED]\\\", \\\"n\\\": 1}"`},
		{`"{\"Authorization\":\"Token hunter2\",\"Cookie\":[\"a=1; b=hunter2\"]}"`, `"{\"Authorization\":\"[REDACTED]\",\"Cookie\":[\"[REDACTED]\"]}"`},
		{`{"tokens":["hunter2-a","hunter2-b"],"n":1}`, `{"tokens":[REDACTED],"n":1}`},
		{`{"tokens": [ "a]b", ["c"] ] , "n":1}`, `{"tokens": [REDACTED] , "n":1}`},
		{`{"password":{"value":"hunter2 } x"},"n":1}`, `{"password":[REDACTED],"n":1}`},
		{"{\"tokens\":[\n  \"hunter2\",\n  \"b\"\n],\n\"n\":1}", "{\"tokens\":[REDACTED],\n\"n\":1}"},
		{`body "{\"tokens\":[\"hunter2 ]\",\"b\"],\"n\":1}"`, `body "{\"tokens\":[REDACTED],\"n\":1}"`},
		{`body "{\"tokens\":[\"hunter2 b" n=1`, `body "{\"tokens\":[REDACTED]" n=1`},
		{"{Name:x Tokens:[hunter2 don't b] N:1}", "{Name:x Tokens:[REDACTED] N:1}"},
		{"{Secrets:map[a:hunter2 b:sword] Credentials:&{User:al Pass:hunter2} N:1}", "{Secrets:[REDACTED] Credentials:[REDACTED] N:1}"},
		{`Tokens:[]string{"hunter2", "sword"}, N:1`, `Tokens:[REDACTED], N:1`},
		{"tokens=('hunter2', 'sword') n=1", "tokens=[REDACTED] n=1"},
		{"tokens=[hunter2 sword\nnext line", "tokens=[REDACTED]\nnext line"},
		{`{"Set-Cookie":["a=hunter2","b=sword"],"n":1}`, `{"Set-Cookie":["[REDACTED]"],"n":1}`},
		{`"{\"Cookie\":[\"a=hunter2\",\"b=sword\"]}"`, `"{\"Cookie\":[\"[REDACTED]\"]}"`},
		{`{"Cookie":[ "a=hunter2", "b=sword" ],"n":1}`, `{"Cookie":[[REDACTED]],"n":1}`},
		{`{"Cookie":["a=hunter2", "b=sword" ],"n":1}`, `{"Cookie":["[REDACTED]" ],"n":1}`},
		{`{"Cookie":["a=hunter2", "b=sword`, `{"Cookie":["[REDACTED]`},
		{`{"Cookie":[""],"n":1}`, ""},
		{`{"tokens":[],"n":1}`, ""},
		{"key " + hexKey + ".", "key [REDACTED]."},
		{"key " + b64Key, "key [REDACTED]"},
		{"key " + b64Std + " end", "key [REDACTED] end"},
		{"jwt " + jwt, "jwt [REDACTED].[REDACTED].[REDACTED]"},
		{"a/token=" + agentTok, "a/token=[REDACTED]"},

		// Not secrets.
		{"agentapi: token file /run/god3/tokens.json has mode 0644", ""},
		{"entity 123e4567-e89b-12d3-a456-426614174000 asset 0193a3c4-7d1e-7c3b-9f2a-1b2c3d4e5f60", ""},
		{"state hash 9f86d081884c7d65 at tick 1200", ""},
		{"assets/Textures/Brick2048/AlbedoRoughnessMetallic2", ""},
		{"TestGoldenShadowsMovingCameraSoftwareBackend", ""},
		{"author=alice label=room1", ""},
		{"tokens left: 3", ""},
	}
	for _, c := range cases {
		want := c.want
		if want == "" {
			want = c.in
		}
		if got := core.Redact(c.in); got != want {
			t.Errorf("Redact(%q)\n got %q\nwant %q", c.in, got, want)
		}
	}
	// Masked text stays as it is, so two handlers do no harm.
	for _, c := range cases {
		once := core.Redact(c.in)
		if twice := core.Redact(once); twice != once {
			t.Errorf("Redact(%q)\n got %q\nwant it unchanged", once, twice)
		}
	}
	// A header keeps nothing behind a named secret that was masked first.
	if got := core.Redact("Cookie: a="+base32+"; b=hunter2", base32); got != "Cookie: [REDACTED]" {
		t.Errorf("a named secret in a cookie: %q", got)
	}
	// A secret of no known shape is masked when it is named.
	if got := core.Redact("session "+base32+" opened", base32); got != "session [REDACTED] opened" {
		t.Errorf("named secret: %q", got)
	}
	if got := core.Redact("short " + base32); got != "short "+base32 {
		t.Errorf("a 26-character base32 string is not long enough to look like a secret: %q", got)
	}
	if got := core.Redact("pin 1234", "1234"); got != "pin 1234" {
		t.Errorf("a named secret under 8 bytes is ignored: %q", got)
	}
}

// tokenRecord is a struct with a secret field, as agentapi.Token is.
type tokenRecord struct {
	AgentID string
	Token   string
}

type secretValuer struct{}

func (secretValuer) LogValue() slog.Value { return slog.StringValue("Bearer " + b64Key) }

func TestRedactHandler(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(core.NewRedactHandler(slog.NewJSONHandler(&buf, nil), agentTok, base32))

	log.Info("session.open token="+agentTok, "agent", "a")
	log.Info("attrs",
		"token", "anything at all",
		"session_token", base32,
		"tokens", 5, // a count, not a secret
		"note", "sent Bearer "+b64Key,
		"err", fmt.Errorf("dial: %w", errors.New("bad token "+agentTok)),
		"tok", tokenRecord{AgentID: "a", Token: agentTok},
		"raw", []byte("key "+hexKey),
		"valuer", secretValuer{},
		slog.Group("req",
			slog.String("path", "/v1/session"),
			slog.Group("headers", slog.String("Authorization", "Basic Zm9vOmJhcjEyMw=="), slog.String("Accept", "*/*")),
			slog.Group("credentials", slog.String("user", "alice"), slog.Int("uid", 1000)),
			slog.String("body", `{"token":"`+agentTok+`"}`)),
	)
	log.With("api_key", "k-1234567890", "build", "dev").WithGroup("secret").Info("grouped", "value", "plain words")
	log.WithGroup("outer").With(slog.Group("inner", slog.String("password", "swordfish"))).Info("nested with",
		"id", "123e4567-e89b-12d3-a456-426614174000")

	out := buf.String()
	for _, s := range []string{agentTok, base32, b64Key, hexKey, "anything at all", "Zm9vOmJhcjEyMw", "k-1234567890",
		"plain words", "swordfish", "alice"} {
		if strings.Contains(out, s) {
			t.Errorf("%q reached the log:\n%s", s, out)
		}
	}
	for _, s := range []string{`"tokens":5`, `"path":"/v1/session"`, `"Accept":"*/*"`, `"uid":1000`, `"build":"dev"`,
		`"agent":"a"`, `"id":"123e4567-e89b-12d3-a456-426614174000"`, `"msg":"session.open token=[REDACTED]"`,
		`"note":"sent Bearer [REDACTED]"`, `"err":"dial: bad token [REDACTED]"`, `"valuer":"Bearer [REDACTED]"`,
		`"tok":"{AgentID:a Token:[REDACTED]}"`, `"raw":"key [REDACTED]"`} {
		if !strings.Contains(out, s) {
			t.Errorf("the log lacks %s:\n%s", s, out)
		}
	}

	// Enabled is the wrapped handler's.
	h := core.NewRedactHandler(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if h.Enabled(context.Background(), slog.LevelInfo) || !h.Enabled(context.Background(), slog.LevelError) {
		t.Error("Enabled does not follow the wrapped handler")
	}
}

type ptrErr struct{ msg string }

func (e *ptrErr) Error() string { return e.msg }

type badStringer struct{}

func (badStringer) String() string { panic("lost token=" + agentTok) }

// TestRedactHandlerPanics: a value whose own method panics is logged as the
// handlers of slog do it, and does not end the program.
func TestRedactHandlerPanics(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(core.NewRedactHandler(slog.NewTextHandler(&buf, nil)))
	log.With("url", (*url.URL)(nil)).Info("m", "err", (*ptrErr)(nil), "bad", badStringer{})
	out := buf.String()
	for _, want := range []string{"url=<nil>", "err=<nil>", `bad="!PANIC: lost token=[REDACTED]"`} {
		if !strings.Contains(out, want) {
			t.Errorf("the log lacks %s:\n%s", want, out)
		}
	}
}

// FuzzRedact: Redact never panics, and a named secret of letters and
// digits never survives it.
func FuzzRedact(f *testing.F) {
	for _, s := range []string{"token=" + agentTok, "Authorization: Bearer " + b64Key, jwt, hexKey, b64Std, "a=b", "", "=", "token:", "Bearer "} {
		f.Add(s, "s3cr3tv4lue")
	}
	f.Fuzz(func(t *testing.T, s, secret string) {
		out := core.Redact(s+secret+s, secret)
		alnum := len(secret) >= 8
		for _, c := range secret {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
				alnum = false
			}
		}
		if alnum && strings.Contains(out, secret) {
			t.Fatalf("Redact(%q, %q) = %q keeps the secret", s+secret+s, secret, out)
		}
	})
}
