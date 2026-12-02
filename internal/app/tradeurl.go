package app

import (
	"cmp"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"path"
	"strings"
)

func envOverride(key string) (*url.URL, bool) {
	// Endpoint overrides are for e2e tests and mock servers. Only test-hook builds honour them,
	// and only for https or loopback http URLs, so a release build can't be pointed at another
	// host.
	if !testHookBuild {
		return nil, false
	}
	raw := os.Getenv(key)
	if raw == "" {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, false
	}
	if !isSafeOverride(u) {
		slog.Warn("ignoring endpoint override: only https or loopback http URLs are allowed", "var", key)
		return nil, false
	}
	return u, true
}

// webOrigin has a lowercase scheme and host, and a defaulted port.
type webOrigin struct {
	scheme, host, port string
}

func originOf(u *url.URL) (webOrigin, bool) {
	if u == nil || u.Opaque != "" || u.User != nil {
		return webOrigin{}, false
	}
	o := webOrigin{scheme: strings.ToLower(u.Scheme), host: u.Hostname(), port: u.Port()}
	switch o.scheme {
	case "http":
		o.port = cmp.Or(o.port, "80")
	case "https":
		o.port = cmp.Or(o.port, "443")
	default:
		return webOrigin{}, false
	}
	// Refuse non-ASCII (IDN) hosts and IPv6 zones.
	if o.host == "" || strings.ContainsFunc(o.host, func(r rune) bool { return r >= 0x80 }) || strings.Contains(o.host, "%") {
		return webOrigin{}, false
	}
	o.host = strings.ToLower(o.host)
	return o, true
}

func isSafeOverride(u *url.URL) bool {
	o, ok := originOf(u)
	if !ok {
		return false
	}
	if o.scheme == "https" {
		return true
	}
	if o.host == "localhost" {
		return true
	}
	// http on loopback only: 127.0.0.0/8 or ::1, spelled canonically.
	ip, err := netip.ParseAddr(o.host)
	return err == nil && !ip.Is4In6() && ip.IsLoopback()
}

func tradeURL(rawURL string, overrideBase *url.URL) (string, bool) {
	// Only the official trade site's search pages over https, or (test-hook builds) the vetted
	// override origin. The URL is cleaned the way a browser reads it before it is checked, and
	// the result is the canonical form of the checked URL.
	u, err := url.Parse(browserClean(rawURL))
	if err != nil {
		return "", false
	}
	o, ok := originOf(u)
	if !ok || !tradePath(u) {
		return "", false
	}
	switch o.host {
	case "www.pathofexile.com", "pathofexile.com":
		if o.scheme != "https" || o.port != "443" {
			return "", false
		}
	default:
		base, ok := originOf(overrideBase)
		if !ok || !isSafeOverride(overrideBase) || base != o {
			return "", false
		}
	}
	return u.String(), true
}

func browserClean(raw string) string {
	// The URL standard's preprocessing for http(s) URLs.
	raw = strings.TrimFunc(raw, func(r rune) bool { return r <= 0x20 })
	raw = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, raw)
	end := strings.IndexAny(raw, "?#")
	if end < 0 {
		end = len(raw)
	}
	return strings.ReplaceAll(raw[:end], `\`, "/") + raw[end:]
}

func tradePath(u *url.URL) bool {
	escaped := strings.ToLower(u.EscapedPath())
	for _, enc := range []string{"%2e", "%2f", "%5c"} {
		if strings.Contains(escaped, enc) {
			return false
		}
	}
	p := path.Clean("/" + u.Path)
	// A path ending in a slash or a dot segment names the directory, as in a browser.
	if p != "/" && (strings.HasSuffix(u.Path, "/") || strings.HasSuffix(u.Path, "/.") || strings.HasSuffix(u.Path, "/..")) {
		p += "/"
	}
	return strings.HasPrefix(p, "/trade2/") || strings.HasPrefix(p, "/trade/")
}
