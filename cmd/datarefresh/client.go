package main

// `client`: fetch the few game files the translations need from GGG's patch CDN and extract
// them with tools/game-extract, so no installed game is needed.

import (
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	patchServer = "patch.pathofexile2.com:13060"
	// clientRaw is the extractor's output, next to the downloaded Bundles2/.
	clientRaw = "l10n-raw.json"
)

// patchRoot pins the CDN host and the version's form: the patch server's reply is neither
// encrypted nor signed, and the version ends up in a workflow output.
var patchRoot = regexp.MustCompile(`^https://patch-poe2\.poecdn\.com/([0-9]+(?:\.[0-9]+)+)/$`)

// livePatch asks the patch server, as the game does, where the current version's files are.
func livePatch(ctx context.Context, addr string) (root, version string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", "", err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return "", "", err
		}
	}
	// Request 1, patching protocol version 7.
	if _, err := conn.Write([]byte{1, 7}); err != nil {
		return "", "", err
	}
	// The reply: 33 bytes of header, then the root URL as a big-endian length and UTF-16LE.
	head := make([]byte, 35)
	if _, err := io.ReadFull(conn, head); err != nil {
		return "", "", fmt.Errorf("patch server reply: %w", err)
	}
	units := make([]uint16, binary.BigEndian.Uint16(head[33:]))
	if err := binary.Read(conn, binary.LittleEndian, units); err != nil {
		return "", "", fmt.Errorf("patch server reply: %w", err)
	}
	root = string(utf16.Decode(units))
	m := patchRoot.FindStringSubmatch(root)
	if m == nil {
		return "", "", fmt.Errorf("patch server reply names no known patch URL: %q", root)
	}
	return root, m[1], nil
}

// bundleCache mirrors files of the CDN's Bundles2/ in dir. Their ETags survive game versions
// in which a file did not change, so only changed files are downloaded again.
type bundleCache struct {
	client    *http.Client
	root, dir string
}

func (c *bundleCache) request(ctx context.Context, method, name string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.root+"Bundles2/"+name, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: HTTP %s", req.URL, resp.Status)
	}
	return resp, nil
}

func (c *bundleCache) sync(ctx context.Context, name string) (downloaded bool, err error) {
	path := filepath.Join(c.dir, "Bundles2", filepath.FromSlash(name))
	tagPath := path + ".etag"
	// The CDN answers a conditional GET with the whole file, so compare the ETag first.
	head, err := c.request(ctx, http.MethodHead, name)
	if err != nil {
		return false, err
	}
	head.Body.Close()
	if tag, err := os.ReadFile(tagPath); err == nil && len(tag) > 0 && string(tag) == head.Header.Get("ETag") {
		return false, nil
	}
	resp, err := c.request(ctx, http.MethodGet, name)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	// The ETag is written last, so an interrupted download is not taken for a complete one.
	if err := os.Remove(tagPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	f, err := os.Create(path)
	if err != nil {
		return false, err
	}
	_, err = io.Copy(f, resp.Body)
	if err := errors.Join(err, f.Close()); err != nil {
		return false, err
	}
	return true, os.WriteFile(tagPath, []byte(resp.Header.Get("ETag")), 0o644)
}

// An extractor runs tools/game-extract with args and returns what it prints.
type extractor func(ctx context.Context, args ...string) ([]byte, error)

func cargoExtract(root string) extractor {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "cargo", append([]string{"run", "--quiet", "--release", "--locked", "--"}, args...)...)
		// In its directory, so rustup picks the pinned toolchain.
		cmd.Dir = filepath.Join(root, "tools", "game-extract")
		cmd.Stderr = os.Stderr
		return cmd.Output()
	}
}

func extractClient(ctx context.Context, cache *bundleCache, extract extractor) error {
	if _, err := cache.sync(ctx, "_.index.bin"); err != nil {
		return err
	}
	list, err := extract(ctx, "bundles", cache.dir)
	if err != nil {
		return fmt.Errorf("list the bundles: %w", err)
	}
	names := strings.Fields(string(list))
	downloaded := 0
	for _, name := range names {
		fresh, err := cache.sync(ctx, name+".bundle.bin")
		if err != nil {
			return err
		}
		if fresh {
			downloaded++
		}
	}
	slog.Info("game bundles up to date", "bundles", len(names), "downloaded", downloaded)
	if _, err := extract(ctx, "l10n", cache.dir, filepath.Join(cache.dir, clientRaw)); err != nil {
		return fmt.Errorf("extract the tables: %w", err)
	}
	return nil
}

func runClient(ctx context.Context, args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("client", flag.ContinueOnError)
	versionOnly := flags.Bool("version", false, "only print the live game version")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("client: unexpected arguments %q", flags.Args())
	}
	root, err := moduleRoot()
	if err != nil {
		return err
	}
	url, version, err := livePatch(ctx, patchServer)
	if err != nil {
		return err
	}
	if *versionOnly {
		_, err := fmt.Fprintln(stdout, version)
		return err
	}
	slog.Info("live game client", "version", version)
	cache := &bundleCache{
		client: &http.Client{Timeout: 10 * time.Minute},
		root:   url,
		dir:    filepath.Join(root, "target", "data-cache", "client"),
	}
	return extractClient(ctx, cache, cargoExtract(root))
}
