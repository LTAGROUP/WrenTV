package logbuf

import (
	"net/url"
	"regexp"
	"strings"
)

const hidden = "[redacted]"

var (
	// Attribute names whose value is a secret whatever it looks like.
	secretName = regexp.MustCompile(`(?i)(token|secret|passw|authorization|cookie|claim|api_?key|^key$|_key$)`)

	anyURL = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"'<>]+`)
	// name=value pairs outside a whole address, as in "?apikey=..." or "password: ...".
	pair      = regexp.MustCompile(`(?i)\b((?:api_?key|access_token|refresh_token|token|secret|password|passwd|pwd|claim_code|client_secret)["']?\s*[=:]\s*["']?)[^\s&"',;}]+`)
	authLine  = regexp.MustCompile(`(?i)\b(authorization\s*[:=]\s*)(?:(?:bearer|basic|token)\s+)?[^\s,;"']+`)
	bearer    = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
	ownKey    = regexp.MustCompile(`\bwtv(?:k)?_[A-Za-z0-9_-]{8,}`)
	jwtToken  = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)
	capPath   = regexp.MustCompile(`(/(?:internal/stream|stream|live|download)/)[^/\s"'?]{6,}`)
	longToken = regexp.MustCompile(`^[A-Za-z0-9_=-]{20,}$`)
	hasDigit  = regexp.MustCompile(`[0-9]`)
)

// Redact removes keys, passwords, tokens and session ids from a line of text.
func Redact(s string) string {
	if s == "" {
		return s
	}
	s = anyURL.ReplaceAllStringFunc(s, redactURL)
	s = authLine.ReplaceAllString(s, "${1}"+hidden)
	s = bearer.ReplaceAllString(s, "${1} "+hidden)
	s = pair.ReplaceAllString(s, "${1}"+hidden)
	s = ownKey.ReplaceAllString(s, hidden)
	s = jwtToken.ReplaceAllString(s, hidden)
	return capPath.ReplaceAllString(s, "${1}"+hidden)
}

// redactURL keeps an address recognisable (host and short path words) and
// drops what could let someone in: the user, every query value and any path
// segment that looks like a key.
func redactURL(raw string) string {
	trail := raw[len(strings.TrimRight(raw, ".,:;)]}")):]
	u, err := url.Parse(strings.TrimRight(raw, ".,:;)]}"))
	if err != nil {
		scheme, _, _ := strings.Cut(raw, "://")
		return scheme + "://" + hidden
	}
	out := u.Scheme + "://"
	if u.User != nil {
		out += hidden + "@"
	}
	out += u.Host
	segs := strings.Split(u.EscapedPath(), "/")
	for i := range segs {
		switch {
		// Xtream addresses carry the username and password as path words.
		case i >= 1 && (segs[i] == "live" || segs[i] == "movie" || segs[i] == "series") && len(segs) > i+3:
			segs[i+1], segs[i+2] = hidden, hidden
		// Telegram puts its bot token in the path.
		case strings.HasPrefix(segs[i], "bot") && strings.Contains(segs[i], ":"):
			segs[i] = "bot" + hidden
		case i >= 1 && (segs[i-1] == "webhooks" || segs[i-1] == "stream" || segs[i-1] == "live" || segs[i-1] == "download") && len(segs[i]) >= 6:
			if segs[i-1] == "webhooks" && i+1 < len(segs) {
				segs[i+1] = hidden
			}
			segs[i] = hidden
		case longToken.MatchString(segs[i]) && hasDigit.MatchString(segs[i]):
			segs[i] = hidden
		}
	}
	out += strings.Join(segs, "/")
	if u.RawQuery != "" {
		parts := strings.Split(u.RawQuery, "&")
		for i, p := range parts {
			if name, _, ok := strings.Cut(p, "="); ok {
				parts[i] = name + "=" + hidden
			} else {
				parts[i] = hidden
			}
		}
		out += "?" + strings.Join(parts, "&")
	}
	return out + trail
}
