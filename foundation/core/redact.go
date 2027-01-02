package core

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
)

// Redacted replaces a secret in a log record.
const Redacted = "[REDACTED]"

// minSecretRun is the shortest run of base64 or hex characters that
// [Redact] takes for a secret by its shape alone: 128 bits in hex.
const minSecretRun = 32

// NewRedactHandler returns a [slog.Handler] that masks secrets in every
// record before passing it to next (blueprint §10 and §15.9: tokens are
// never logged). It masks:
//
//   - the exact strings in secrets, such as the tokens a server accepts
//     (strings shorter than 8 bytes are ignored);
//   - the values of attributes whose key names a secret ("token",
//     "secret", "password", "api_key", "authorization", "cookie",
//     "credential", "private_key", and keys containing them, such as
//     "session_token"), unless the value is a number, a bool, a time or a
//     duration; inside a group whose name names a secret every such value
//     is masked;
//   - in the message and in every string value, wherever they are nested,
//     whatever [Redact] masks.
//
// Values of kind Any (errors, Stringers, structs) are formatted and
// replaced by their redacted text if it differs; LogValuers are resolved
// first. Groups opened with WithGroup and attributes added with WithAttrs
// are handled the same way.
//
// Install it at the root of a logger, before any other handler sees a
// record: slog.New(core.NewRedactHandler(slog.NewTextHandler(w, nil))).
func NewRedactHandler(next slog.Handler, secrets ...string) slog.Handler {
	h := &redactHandler{next: next}
	for _, s := range secrets {
		if len(s) >= 8 {
			h.secrets = append(h.secrets, s)
		}
	}
	return h
}

type redactHandler struct {
	next    slog.Handler
	secrets []string // never modified after construction
	// inSecret is set once a group named after a secret was opened.
	inSecret bool
}

func (h *redactHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.next.Enabled(ctx, l)
}

func (h *redactHandler) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, r.Level, Redact(r.Message, h.secrets...), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(h.attr(a, h.inSecret))
		return true
	})
	return h.next.Handle(ctx, out)
}

func (h *redactHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	red := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		red[i] = h.attr(a, h.inSecret)
	}
	return &redactHandler{next: h.next.WithAttrs(red), secrets: h.secrets, inSecret: h.inSecret}
}

func (h *redactHandler) WithGroup(name string) slog.Handler {
	return &redactHandler{next: h.next.WithGroup(name), secrets: h.secrets, inSecret: h.inSecret || secretKey(name)}
}

// attr returns a with its secrets masked; secret is set inside a group
// named after a secret.
func (h *redactHandler) attr(a slog.Attr, secret bool) slog.Attr {
	v := a.Value.Resolve()
	secret = secret || secretKey(a.Key)
	switch v.Kind() {
	case slog.KindGroup:
		g := v.Group()
		red := make([]slog.Attr, len(g))
		for i, ga := range g {
			red[i] = h.attr(ga, secret)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(red...)}
	case slog.KindInt64, slog.KindUint64, slog.KindFloat64, slog.KindBool, slog.KindDuration, slog.KindTime:
		return slog.Attr{Key: a.Key, Value: v}
	}
	if secret {
		return slog.String(a.Key, Redacted)
	}
	if v.Kind() == slog.KindString {
		return slog.String(a.Key, Redact(v.String(), h.secrets...))
	}
	// KindAny: errors, Stringers, structs, byte slices.
	if v.Any() == nil {
		return slog.Attr{Key: a.Key, Value: v}
	}
	s, ok := anyText(v.Any())
	if !ok {
		return slog.String(a.Key, Redact(s, h.secrets...))
	}
	if red := Redact(s, h.secrets...); red != s {
		return slog.String(a.Key, red)
	}
	return slog.Attr{Key: a.Key, Value: v}
}

// anyText formats x for a log. If its own method panics, as many do on a nil
// pointer, ok is false and the text says so, as the handlers of slog do.
func anyText(x any) (s string, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			s, ok = fmt.Sprintf("!PANIC: %v", r), false
			if v := reflect.ValueOf(x); v.Kind() == reflect.Pointer && v.IsNil() {
				s = "<nil>"
			}
		}
	}()
	switch x := x.(type) {
	case error:
		return x.Error(), true
	case fmt.Stringer:
		return x.String(), true
	case []byte:
		return string(x), true
	}
	return fmt.Sprintf("%+v", x), true
}

// Redact returns s with its secrets replaced by [Redacted]: the exact
// strings in secrets (those of 8 bytes or more), then by their shape:
//
//   - the credential after "Bearer " or "Basic ";
//   - the value after a key that names a secret and a ":" or "=", as in
//     token=..., "api_key": "...", Authorization: ... or
//     X-Session-Token: ... (see NewRedactHandler for the key names); a value
//     in quotes up to the quote that closes it, also where the quotes are
//     escaped, as in JSON inside a string; a list or an object up to the
//     bracket that closes it, or to the end of the line if none does; of an
//     Authorization or a Cookie header all of it, whatever its scheme and
//     however many cookies;
//   - a run of 32 or more hex digits (a 128-bit key; this also masks
//     SHA-256 digests, so log short prefixes of those), though not UUIDs,
//     whose groups are shorter;
//   - a run of 32 or more base64 or base64url characters, with padding,
//     whose character classes (upper case, lower case, digit, symbol)
//     change often, as they do in random text and not in words or
//     identifiers; a run with a "/" and no padding is taken for a path.
//
// Detection by shape is a backstop: it cannot know a short or
// low-entropy secret. Pass the secrets a component holds to
// NewRedactHandler, so they are masked whatever their shape.
func Redact(s string, secrets ...string) string {
	for _, sec := range secrets {
		if len(sec) >= 8 {
			s = strings.ReplaceAll(s, sec, Redacted)
		}
	}
	var b strings.Builder
	changed := false
	for i := 0; i < len(s); {
		c := s[i]
		if !isRunByte(c) && c != '.' {
			b.WriteByte(c)
			i++
			continue
		}
		if i == 0 || !isIdentByte(s[i-1]) {
			if keep, end, ok := secretAfterKey(s, i); ok {
				b.WriteString(s[i:keep])
				b.WriteString(Redacted)
				i, changed = end, true
				continue
			}
		}
		if isRunByte(c) && (i == 0 || !isRunByte(s[i-1])) {
			end := runEnd(s, i)
			if secretRun(s[i:end]) {
				b.WriteString(Redacted)
				i, changed = end, true
				continue
			}
		}
		b.WriteByte(c)
		i++
	}
	if !changed {
		return s
	}
	return b.String()
}

// secretAfterKey reports whether s at i starts with a key naming a secret
// and its value ("token=v", "\"token\": \"v\"", "Authorization: Bearer
// v") or with an auth scheme and its credential ("Bearer v"). keep is
// where the masked part starts and end where it ends.
func secretAfterKey(s string, i int) (keep, end int, ok bool) {
	j := i
	for j < len(s) && isIdentByte(s[j]) {
		j++
	}
	if j == i {
		return 0, 0, false
	}
	key := s[i:j]
	if authScheme(key) {
		k := skipSpace(s, j)
		if k == j {
			return 0, 0, false
		}
		e := credentialEnd(s, k)
		if e-k < 6 {
			return 0, 0, false
		}
		return k, e, true
	}
	if !secretKey(key) {
		return 0, 0, false
	}
	k := j
	if at, ok := openQuote(s, k); ok {
		k = at + 1
	}
	k = skipSpace(s, k)
	if k >= len(s) || (s[k] != ':' && s[k] != '=') {
		return 0, 0, false
	}
	sep := s[k]
	k = skipSpace(s, k+1)
	if n := normalKey(key); strings.Contains(n, "authorization") || strings.Contains(n, "cookie") {
		return headerValue(s, k, sep, strings.Contains(n, "cookie"))
	}
	if at, ok := openQuote(s, k); ok {
		e := quoteEnd(s, at, at-k)
		return at + 1, e, e > at+1
	}
	if strings.HasPrefix(s[k:], Redacted) { // a named secret, masked already
		return k, k + len(Redacted), true
	}
	e := k
	if e+1 < len(s) && s[e] == '&' && openBracket(s[e+1]) { // a printed pointer
		e++
	}
	for e < len(s) && !valueStop(s[e]) {
		if openBracket(s[e]) {
			e, _ = bracketEnd(s, e)
		} else {
			e++
		}
	}
	if e == k || s[k:e] == "[]" || s[k:e] == "{}" {
		return 0, 0, false
	}
	// "token: Bearer v": the credential follows the scheme.
	if authScheme(s[k:e]) {
		if c := skipSpace(s, e); c > e {
			e = credentialEnd(s, c)
		}
	}
	return k, e, true
}

// headerValue finds the value of an Authorization or Cookie header, which has
// spaces, commas and semicolons in it: "Token v", "Digest username=\"u\",
// response=\"v\"" or "a=v; b=w". In quotes or in the brackets of a printed
// http.Header it ends with them, and bare where its grammar does. sep is what
// stands before it, ':' or '='.
func headerValue(s string, k int, sep byte, cookie bool) (keep, end int, ok bool) {
	if k < len(s) && s[k] == '[' && !strings.HasPrefix(s[k:], Redacted) {
		list, closed := bracketEnd(s, k)
		k++
		if at, ok := openQuote(s, k); ok {
			// Of strings in quotes, all from the first quote to the last.
			if !closed {
				return at + 1, list, list > at+1
			}
			last := len(strings.TrimRight(s[:list-1], " \t\r\n")) - 1 - (at - k)
			if last > at && s[last+at-k] == s[at] {
				return at + 1, last, last > at+1
			}
			return k, list - 1, true
		}
		e := k
		for e < len(s) && s[e] != ']' && s[e] != '\n' {
			if strings.HasPrefix(s[e:], Redacted) {
				e += len(Redacted)
			} else {
				e++
			}
		}
		return k, e, e > k
	}
	if at, ok := openQuote(s, k); ok {
		e := quoteEnd(s, at, at-k)
		return at + 1, e, e > at+1
	}
	e := headerWord(s, k)
	if e == k {
		return 0, 0, false
	}
	if !cookie && s[k:e] != Redacted {
		// The credential follows its scheme. After "authorization=v" the
		// next key=value is a field of its own.
		if c := skipSpace(s, e); c > e && (sep == ':' || !startsPair(s, c)) {
			e = headerWord(s, c)
		}
	}
	for e < len(s) && (s[e] == ',' || s[e] == ';') {
		c := skipSpace(s, e+1)
		if !startsPair(s, c) && !(cookie && s[e] == ';') {
			break
		}
		next := headerWord(s, c)
		if next == c {
			break
		}
		e = next
	}
	return k, e, true
}

// headerWord returns the end of the part of a header's value at i. It may
// have a string in quotes after a '=', and a ';' that no space follows, as in
// SignedHeaders=host;date.
func headerWord(s string, i int) int {
	start := i
	for i < len(s) {
		switch c := s[i]; {
		case strings.HasPrefix(s[i:], Redacted):
			i += len(Redacted)
		case c == '\\' && i+1 < len(s) && s[i+1] != '\n':
			i += 2
		case c == '"' && i > start && s[i-1] == '=':
			i = quoteEnd(s, i, 0)
			if i < len(s) && s[i] == '"' {
				i++
			}
		case c == ';' && i+1 < len(s) && !valueStop(s[i+1]):
			i++
		case valueStop(c):
			return i
		default:
			i++
		}
	}
	return i
}

// openQuote finds the quote that starts a string at i. Backslashes stand
// before it when the string is inside another one, as in JSON printed with %q.
func openQuote(s string, i int) (at int, ok bool) {
	for i < len(s) && s[i] == '\\' {
		i++
	}
	return i, i < len(s) && (s[i] == '"' || s[i] == '\'')
}

// openBracket reports whether c opens a list, an object or a tuple.
func openBracket(c byte) bool { return c == '[' || c == '{' || c == '(' }

// bracketEnd returns the place behind the bracket that closes the one at i, and
// whether there is one. Without it the end is that of the line, or of the
// string around the bracket.
func bracketEnd(s string, i int) (end int, closed bool) {
	line := len(s)
	if n := strings.IndexByte(s[i:], '\n'); n >= 0 {
		line = i + n
	}
	depth := 0
	for j := i; j < len(s); j++ {
		switch c := s[j]; {
		case openBracket(c):
			depth++
		case c == ']' || c == '}' || c == ')':
			if depth--; depth == 0 {
				return j + 1, true
			}
		case (c == '\\' || c == '"' || c == '\'') && !isIdentByte(s[j-1]): // not as in don't
			at, ok := openQuote(s, j)
			if !ok {
				continue
			}
			e := quoteEnd(s, at, at-j)
			last, ok := openQuote(s, e)
			if !ok || last-e != at-j {
				return min(e, line), false
			}
			j = last
		}
	}
	return line, false
}

// quoteEnd returns where the string that the quote at i opens ends: at the
// quote that closes it, with the backslashes that belong to that, or at the
// end of the line. escapes is how many backslashes stand before the quote at i.
func quoteEnd(s string, i, escapes int) int {
	quote := s[i]
	run := 0 // backslashes before s[i]
	for i++; i < len(s) && s[i] != '\n'; i++ {
		switch {
		case s[i] == '\\':
			run++
			continue
		case s[i] == quote && run < escapes: // the end of the string around it
			return i - run
		case s[i] == quote && run%(2*(escapes+1)) == escapes:
			return i - escapes
		}
		run = 0
	}
	return i
}

// startsPair reports whether s at i starts with a name, a '=' and a value.
func startsPair(s string, i int) bool {
	j := i
	for j < len(s) && isIdentByte(s[j]) {
		j++
	}
	return j > i && j+1 < len(s) && s[j] == '=' && s[j+1] != '=' && s[j+1] != ' '
}

// secretKey reports whether an attribute or field name names a secret:
// it contains token, secret, password, passwd, apikey, authorization,
// cookie, credential or privatekey once case and the characters other
// than letters and digits are dropped, or it is auth, pwd or bearer.
func secretKey(key string) bool {
	k := normalKey(key)
	switch k {
	case "auth", "pwd", "bearer":
		return true
	}
	for _, w := range [...]string{"token", "secret", "password", "passwd", "apikey", "authorization", "cookie", "credential", "privatekey"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// normalKey drops the case of key and all but its letters and digits.
func normalKey(key string) string {
	var b strings.Builder
	for i := 0; i < len(key); i++ {
		c := key[i]
		switch {
		case c >= 'A' && c <= 'Z':
			b.WriteByte(c + 'a' - 'A')
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b.WriteByte(c)
		}
	}
	return b.String()
}

func authScheme(w string) bool {
	return strings.EqualFold(w, "bearer") || strings.EqualFold(w, "basic")
}

// secretRun reports whether a maximal run of base64 characters (with its
// padding) looks like a secret.
func secretRun(r string) bool {
	body := strings.TrimRight(r, "=")
	if len(body) < minSecretRun {
		return false
	}
	// Hex digits, perhaps in groups joined by '-' or '_' (UUIDs, lists
	// of them): a secret if one group is long enough on its own.
	hex, group, longest := true, 0, 0
	for i := 0; i < len(body); i++ {
		switch c := body[i]; {
		case isHexByte(c):
			group++
			longest = max(longest, group)
		case c == '-' || c == '_':
			group = 0
		default:
			hex = false
		}
	}
	if hex {
		return longest >= minSecretRun
	}
	if strings.IndexByte(body, '/') >= 0 && len(body) == len(r) {
		return false // a path
	}
	// Random base64 changes character class at about two transitions in
	// three; words and identifiers about one in four.
	changes := 0
	for i := 1; i < len(body); i++ {
		if byteClass(body[i]) != byteClass(body[i-1]) {
			changes++
		}
	}
	return changes*5 >= (len(body)-1)*2
}

func byteClass(c byte) int {
	switch {
	case c >= 'A' && c <= 'Z':
		return 0
	case c >= 'a' && c <= 'z':
		return 1
	case c >= '0' && c <= '9':
		return 2
	}
	return 3
}

// runEnd returns the end of the run of base64 characters at i, with up to
// two '=' of padding.
func runEnd(s string, i int) int {
	for i < len(s) && isRunByte(s[i]) {
		i++
	}
	for n := 0; n < 2 && i < len(s) && s[i] == '='; n++ {
		i++
	}
	return i
}

func credentialEnd(s string, i int) int {
	for i < len(s) && (isRunByte(s[i]) || s[i] == '.' || s[i] == '~' || s[i] == '=') {
		i++
	}
	return i
}

func skipSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

func valueStop(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '"', '\'', '&', ',', ';', '}', ']', ')', '>':
		return true
	}
	return false
}

func isAlnum(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

// isRunByte: the base64 and base64url alphabets.
func isRunByte(c byte) bool { return isAlnum(c) || c == '+' || c == '/' || c == '_' || c == '-' }

// isIdentByte: the characters of a key.
func isIdentByte(c byte) bool { return isAlnum(c) || c == '_' || c == '-' || c == '.' }

func isHexByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
