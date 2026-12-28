package playtest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// redacted replaces every credential a bundle would otherwise carry.
const redacted = "[redacted]"

// privateKey has several lines, so it goes before what ends at a line's end.
var privateKey = regexp.MustCompile(`()-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`)

// Credentials that may appear anywhere: headers, bearer tokens, private
// keys, provider token formats and upper-case environment assignments.
// A replay input containing one of these is refused, not rewritten.
// Each match is replaced by its first group, if any, and [redacted].
var credentialPatterns = []*regexp.Regexp{
	privateKey,
	regexp.MustCompile(`(?i)\b((?:proxy-)?authorization\s*:\s*)[^\r\n]*`),
	regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/=-]{8,}`),
	regexp.MustCompile(`()\bsk-[A-Za-z0-9_-]{16,}`),
	regexp.MustCompile(`()\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`),
	regexp.MustCompile(`()\bglpat-[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`()\bxox[abprs]-[A-Za-z0-9-]{10,}`),
	regexp.MustCompile(`()\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
	regexp.MustCompile(`()\bAIza[0-9A-Za-z_-]{30,}`),
	regexp.MustCompile(`\b([A-Z][A-Z0-9_]*(?:API_?KEY|ACCESS_KEY|PRIVATE_KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIALS?)[A-Z0-9_]*\s*=\s*)\S+`),
}

// secretName finds the name of a secret and what stands before its value in
// key: value and key=value pairs in free text, such as a JSON field or an
// X-Api-Key header. The name may be in quotes, with backslashes before them
// in JSON that is a string itself. quotedName is for names whose value
// credentialPatterns finds where it is not in quotes.
var (
	secretName = regexp.MustCompile(`(?i)\b(?:(?:x-)?api[_-]?key|access[_-]?token|auth[_-]?token|refresh[_-]?token|client[_-]?secret|secret|password|passwd|token)\\*["']?\s*[:=]\s*`)
	quotedName = regexp.MustCompile(`\b(?:(?i:(?:proxy-)?authorization)\\*["']?\s*[:=]\s*|[A-Z][A-Z0-9_]*(?:API_?KEY|ACCESS_KEY|PRIVATE_KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIALS?)[A-Z0-9_]*\s*=\s*)`)
)

// bareValue is a value without quotes.
var bareValue = regexp.MustCompile(`^[^\s"',;&]+`)

// maskNamed replaces the values that follow name: those in quotes, up to the
// quote that closes them, or the others.
func maskNamed(s string, name *regexp.Regexp, quoted bool) string {
	var b strings.Builder
	done := 0
	for _, m := range name.FindAllStringIndex(s, -1) {
		from := m[1]
		if from < done {
			continue // a name inside a value
		}
		quote := from
		for quote < len(s) && s[quote] == '\\' {
			quote++
		}
		end := from
		if quote < len(s) && (s[quote] == '"' || s[quote] == '\'') {
			if quoted {
				end = quoteEnd(s, quote, quote-from)
				from = quote + 1
			}
		} else if !quoted {
			end += len(bareValue.FindString(s[from:]))
		}
		if end > from {
			b.WriteString(s[done:from] + redacted)
			done = end
		}
	}
	return b.String() + s[done:]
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

// secretEnv names environment variables whose values are credentials.
var secretEnv = regexp.MustCompile(`(?i)KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIAL`)

// Home directories of any user, on any system. JSON doubles a backslash,
// and JSON in a JSON string doubles it again.
var homePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?:/var)?/home/[^/\s"'\\]+`),
	regexp.MustCompile(`/Users/[^/\s"'\\]+`),
	regexp.MustCompile(`(?i)\b[A-Z]:\\+Users\\+[^\\\s"']+`),
}

// redactor rewrites text for a shared bundle. Paths inside the module
// root become relative to it, other home paths start with ~, and
// credentials become [redacted].
type redactor struct {
	roots   []string // spellings of the module root, longest first
	homes   []string // spellings of the home directory, longest first
	secrets []string // credential values from the environment, longest first
}

func newRedactor(root string) *redactor {
	r := &redactor{roots: quoted(spellings(root))}
	if home, err := os.UserHomeDir(); err == nil {
		r.homes = quoted(spellings(home))
	}
	for _, kv := range os.Environ() {
		name, value, ok := strings.Cut(kv, "=")
		if ok && len(value) >= 8 && secretEnv.MatchString(name) {
			r.secrets = append(r.secrets, value)
		}
	}
	slices.SortFunc(r.secrets, func(a, b string) int { return len(b) - len(a) })
	return r
}

// spellings returns the absolute forms of dir, with and without links
// resolved, longest first. The file system root is never a prefix.
func spellings(dir string) []string {
	if dir == "" {
		return nil
	}
	var out []string
	for _, d := range []string{dir, resolve(dir)} {
		if abs, err := filepath.Abs(d); err == nil && abs != filepath.Dir(abs) && !slices.Contains(out, abs) {
			out = append(out, abs)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return len(b) - len(a) })
	return out
}

// quoted puts the form that each directory has in a JSON string before it,
// where that differs.
func quoted(dirs []string) []string {
	var out []string
	for _, d := range dirs {
		if strings.Contains(d, `\`) {
			out = append(out, strings.ReplaceAll(d, `\`, `\\`))
		}
		out = append(out, d)
	}
	return out
}

func resolve(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return dir
}

// pathEnd matches what may follow a directory name without extending it.
const pathEnd = `(\.?(?:$|[^A-Za-z0-9._-]))`

// Text rewrites one free-text value.
func (r *redactor) Text(s string) string {
	for _, v := range r.secrets {
		s = strings.ReplaceAll(s, v, redacted)
	}
	s = privateKey.ReplaceAllString(s, redacted)
	// While the quotes are whole, before a pattern ends in the middle of one.
	s = maskNamed(maskNamed(s, quotedName, true), secretName, true)
	for _, p := range credentialPatterns {
		s = p.ReplaceAllString(s, "${1}"+redacted)
	}
	s = maskNamed(s, secretName, false)
	s = replaceDir(s, r.roots, "", ".")
	s = replaceDir(s, r.homes, "~/", "~")
	for _, p := range homePatterns {
		s = p.ReplaceAllString(s, "~")
	}
	return s
}

// replaceDir rewrites dir followed by a separator as prefix and dir on
// its own as bare.
func replaceDir(s string, dirs []string, prefix, bare string) string {
	for _, d := range dirs {
		s = strings.ReplaceAll(s, d+"/", prefix)
		s = strings.ReplaceAll(s, d+`\\`, prefix)
		s = strings.ReplaceAll(s, d+`\`, prefix)
		s = regexp.MustCompile(regexp.QuoteMeta(d)+pathEnd).ReplaceAllString(s, bare+"${1}")
	}
	return s
}

// Leaks reports what a replay input would leak: a credential or a home
// path. Such input cannot be rewritten without changing the replay.
func (r *redactor) Leaks(s string) string {
	for _, v := range r.secrets {
		if strings.Contains(s, v) {
			return "a credential from the environment"
		}
	}
	for _, p := range credentialPatterns {
		if p.MatchString(s) {
			return "a credential"
		}
	}
	for _, d := range slices.Concat(r.homes, r.roots) {
		if strings.Contains(s, d) {
			return "an absolute local path"
		}
	}
	for _, p := range homePatterns {
		if p.MatchString(s) {
			return "a home directory path"
		}
	}
	return ""
}
