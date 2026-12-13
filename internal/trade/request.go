package trade

// HTTP and caching shared by the price sources.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/maypok86/otter/v2"
)

// requestTimeout bounds every request, connection to last body byte.
const requestTimeout = 20 * time.Second

// maxBodySize is the largest response body read (the biggest, `data/stats`, is a few MiB).
const maxBodySize = 32 << 20

func newHTTPClient() *http.Client {
	tr, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Client{Timeout: requestTimeout}
	}
	// A transport of its own, keeping the default's gzip and proxy from the environment.
	tr = tr.Clone()
	tr.ForceAttemptHTTP2 = true
	return &http.Client{Transport: tr, Timeout: requestTimeout}
}

func checkBaseURL(u *url.URL) error {
	if u == nil {
		return configError("no base URL")
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return configError("base URL %q is not an http(s) URL", u.String())
	}
	return nil
}

func joinPath(base *url.URL, segments ...string) *url.URL {
	escaped := make([]string, len(segments))
	for i, s := range segments {
		// A `/` inside a segment stays part of it. Commas stay literal: RFC 3986 allows them
		// in a segment and `fetch` takes a comma-separated id list.
		escaped[i] = strings.ReplaceAll(url.PathEscape(s), "%2C", ",")
	}
	return base.JoinPath(escaped...) //nolint:gosec // slashes are escaped, and `..` can only reach another path on the same host
}

func transportErr(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
		return ctxErr
	}
	return transportError(err)
}

func readBody(ctx context.Context, resp *http.Response) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodySize))
	if err != nil {
		return nil, transportErr(ctx, err)
	}
	return body, nil
}

func get(ctx context.Context, client *http.Client, u *url.URL, userAgent string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, transportError(err)
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, transportErr(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := readBody(ctx, resp)
	if err != nil {
		return nil, err
	}
	if !isSuccess(resp.StatusCode) {
		return nil, httpError(resp.StatusCode, bodyPrefix(body))
	}
	return body, nil
}

func bodyPrefix(body []byte) string {
	s := []rune(string(body))
	return string(s[:min(len(s), 200)])
}

func isSuccess(status int) bool { return status >= 200 && status < 300 }

func newCache[K comparable, V any](capacity int, ttl time.Duration) *otter.Cache[K, V] {
	// A zero ttl disables caching: cached always loads through a nil cache.
	if ttl <= 0 {
		return nil
	}
	return otter.Must(&otter.Options[K, V]{
		MaximumSize:      capacity,
		ExpiryCalculator: otter.ExpiryWriting[K, V](ttl),
	})
}

func cached[K comparable, V any](ctx context.Context, c *otter.Cache[K, V], key K, load func(context.Context) (V, error)) (V, error) {
	if c == nil {
		return load(ctx)
	}
	// Concurrent misses for one key share a single load.
	return c.Get(ctx, key, otter.LoaderFunc[K, V](func(ctx context.Context, _ K) (V, error) { return load(ctx) }))
}
