package main

import (
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func servePatchReply(t *testing.T, reply []byte) string {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		request := make([]byte, 2)
		if _, err := conn.Read(request); err == nil && request[0] == 1 {
			_, _ = conn.Write(reply)
		}
	}()
	return l.Addr().String()
}

func patchReply(root string) []byte {
	units := utf16.Encode([]rune(root))
	reply := make([]byte, 33)
	reply = binary.BigEndian.AppendUint16(reply, uint16(len(units)))
	for _, u := range units {
		reply = binary.LittleEndian.AppendUint16(reply, u)
	}
	return reply
}

func TestLivePatch(t *testing.T) {
	const url = "https://patch-poe2.poecdn.com/1.0.0.5.3/"
	root, version, err := livePatch(t.Context(), servePatchReply(t, patchReply(url)))
	require.NoError(t, err)
	assert.Equal(t, url, root)
	assert.Equal(t, "1.0.0.5.3", version)

	for name, reply := range map[string][]byte{
		"other host":  patchReply("https://example.com/1.0.0.5.3/"),
		"bad version": patchReply("https://patch-poe2.poecdn.com/1.0\nx=y/"),
		"truncated":   patchReply(url)[:50],
		"empty":       nil,
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := livePatch(t.Context(), servePatchReply(t, reply))
			assert.ErrorContains(t, err, "patch server reply")
		})
	}
}

func TestExtractClientDownloadsOnlyChangedBundles(t *testing.T) {
	files := map[string]string{"_.index.bin": "index", "a/b.bundle.bin": "one", "c.bundle.bin": "two"}
	var gets []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Path[len("/1.0/Bundles2/"):]
		body, ok := files[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", `"`+body+`"`)
		if r.Method == http.MethodGet {
			gets = append(gets, name)
			_, _ = w.Write([]byte(body))
		}
	}))
	defer srv.Close()
	cache := &bundleCache{client: srv.Client(), root: srv.URL + "/1.0/", dir: t.TempDir()}
	bundles := "a/b\nc\n"
	var ran []string
	extract := func(_ context.Context, args ...string) ([]byte, error) {
		ran = append(ran, args[0])
		return []byte(bundles), nil
	}

	require.NoError(t, extractClient(t.Context(), cache, extract))
	assert.Equal(t, []string{"_.index.bin", "a/b.bundle.bin", "c.bundle.bin"}, gets)
	assert.Equal(t, []string{"bundles", "l10n"}, ran)

	gets = nil
	files["c.bundle.bin"] = "changed"
	require.NoError(t, extractClient(t.Context(), cache, extract))
	assert.Equal(t, []string{"c.bundle.bin"}, gets)
	got, err := os.ReadFile(filepath.Join(cache.dir, "Bundles2", "c.bundle.bin"))
	require.NoError(t, err)
	assert.Equal(t, "changed", string(got))

	bundles = "gone"
	assert.ErrorContains(t, extractClient(t.Context(), cache, extract), "404")
}
