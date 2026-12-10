package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// allowedLicenses is the licence policy: everything here can ship inside an Apache-2.0 app.
// It is policy, not an inventory, so entries need not be in use today.
var allowedLicenses = []string{
	"0BSD", "Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "BSL-1.0", "CC0-1.0", "ISC", "MIT",
	"MIT-0", "MPL-2.0", "OFL-1.1", "Unlicense", "Zlib",
}

// The licence texts are copied into assets/licences: node_modules is not installed where the
// release makes the notices.
var bundledFonts = []struct{ pkg, license, text string }{
	{"@fontsource-variable/geist", "OFL-1.1", "geist.txt"},
	{"@fontsource-variable/geist-mono", "OFL-1.1", "geist-mono.txt"},
}

// noticeTargets are the builds whose dependencies the notices cover: each OS links a few
// modules of its own (D-Bus and X11 on Linux, COM on Windows, purego on macOS).
var noticeTargets = []struct{ goos, tags string }{
	{"linux", "gtk3"},
	{"windows", ""},
	{"darwin", "purego"},
}

const licenseLineTemplate = "{{range .}}{{.Name}}\t{{.Version}}\t{{.LicenseName}}\t{{.LicensePath}}\n{{end}}"

//go:embed assets/notices.html.tmpl
var noticesHTML string

type dependency struct {
	Name, Version, LicensePath string
	Licenses                   []string
	URL                        string
}

type noticeGroup struct {
	ID       string
	Licenses string
	Text     string
	UsedBy   []dependency
}

func runNotices(ctx context.Context, root string, args []string) error {
	flags := flag.NewFlagSet("notices", flag.ContinueOnError)
	out := flags.String("o", filepath.Join(root, outDir, "THIRD-PARTY-NOTICES.html"), "output file")
	check := flags.Bool("check", false, "only check every licence against the policy")
	if err := flags.Parse(args); err != nil {
		return err
	}
	tool, err := goLicenses(ctx, root)
	if err != nil {
		return err
	}
	tmpl, err := writeTemp("divvy-licenses-*.tmpl", licenseLineTemplate)
	if err != nil {
		return err
	}
	defer os.Remove(tmpl)

	var reports []string
	for _, t := range noticeTargets {
		env := []string{"GOOS=" + t.goos, "GOARCH=amd64", "GOFLAGS=-tags=" + t.tags}
		if t.goos != "linux" {
			env = append(env, "CGO_ENABLED=0")
		}
		report, err := sh{dir: root}.with(env...).output(ctx, tool, "report", "./cmd/divvy",
			"--template", tmpl, "--ignore", modulePath)
		if err != nil {
			return fmt.Errorf("go-licenses (%s): %w", t.goos, err)
		}
		reports = append(reports, report)
	}
	deps, err := parseLicenseReports(reports...)
	if err != nil {
		return err
	}
	fonts, err := fontDependencies(root)
	if err != nil {
		return err
	}
	deps = append(deps, fonts...)
	if err := checkLicensePolicy(deps); err != nil {
		return err
	}
	if *check {
		fmt.Fprintf(os.Stderr, "%d third-party packages, all licences allowed\n", len(deps))
		return nil
	}
	html, err := renderNotices(deps, os.ReadFile)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*out, html, 0o644); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "wrote", *out)
	return nil
}

func goLicenses(ctx context.Context, root string) (string, error) {
	// The host binary (`go tool -n` prints its path), so GOOS in its environment picks what it
	// analyses, not what it runs on.
	out, err := sh{dir: root}.with("GOOS=", "GOARCH=", "CGO_ENABLED=").output(ctx, "go", "tool",
		"-modfile="+filepath.Join(root, "tools", "go.mod"), "-n", "go-licenses")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func writeTemp(pattern, text string) (string, error) {
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func parseLicenseReports(reports ...string) ([]dependency, error) {
	byName := map[string]*dependency{}
	for _, report := range reports {
		sc := bufio.NewScanner(strings.NewReader(report))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			// A licenseLineTemplate line.
			f := strings.Split(line, "\t")
			if len(f) != 4 {
				return nil, fmt.Errorf("go-licenses: unexpected line %q", line)
			}
			d, ok := byName[f[0]]
			if !ok {
				d = &dependency{Name: f[0], Version: f[1], LicensePath: f[3]}
				byName[f[0]] = d
			}
			if !slices.Contains(d.Licenses, f[2]) {
				d.Licenses = append(d.Licenses, f[2])
				slices.Sort(d.Licenses)
			}
		}
		if err := sc.Err(); err != nil {
			return nil, err
		}
	}
	deps := make([]dependency, 0, len(byName))
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		deps = append(deps, *byName[name])
	}
	return deps, nil
}

func fontDependencies(root string) ([]dependency, error) {
	b, err := os.ReadFile(filepath.Join(root, webPackageJSON))
	if err != nil {
		return nil, err
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(b, &pkg); err != nil {
		return nil, fmt.Errorf("%s: %w", webPackageJSON, err)
	}
	deps := make([]dependency, 0, len(bundledFonts))
	for _, f := range bundledFonts {
		version := cmp.Or(pkg.Dependencies[f.pkg], pkg.DevDependencies[f.pkg])
		if version == "" {
			return nil, fmt.Errorf("%s is not in %s: update bundledFonts in cmd/release/notices.go", f.pkg, webPackageJSON)
		}
		deps = append(deps, dependency{
			Name:        f.pkg,
			Version:     version,
			LicensePath: filepath.Join(root, "cmd", "release", "assets", "licences", f.text),
			Licenses:    []string{f.license},
			URL:         "https://www.npmjs.com/package/" + f.pkg,
		})
	}
	return deps, nil
}

func checkLicensePolicy(deps []dependency) error {
	var bad []string
	for _, d := range deps {
		for _, l := range d.Licenses {
			// Includes the "Unknown" go-licenses reports when it finds no licence at all.
			if !slices.Contains(allowedLicenses, l) {
				bad = append(bad, fmt.Sprintf("  %s %s: %s", d.Name, d.Version, l))
			}
		}
	}
	if len(bad) > 0 {
		return errors.New("licences outside the policy (cmd/release/notices.go):\n" + strings.Join(bad, "\n"))
	}
	return nil
}

func renderNotices(deps []dependency, readFile func(string) ([]byte, error)) ([]byte, error) {
	groups := map[[32]byte]*noticeGroup{}
	for _, d := range deps {
		text, err := readFile(d.LicensePath)
		if err != nil {
			return nil, fmt.Errorf("%s: licence text: %w", d.Name, err)
		}
		text = bytes.TrimSpace(text)
		key := sha256.Sum256(text)
		g, ok := groups[key]
		if !ok {
			g = &noticeGroup{Licenses: strings.Join(d.Licenses, " AND "), Text: string(text)}
			groups[key] = g
		}
		g.UsedBy = append(g.UsedBy, d)
	}
	list := slices.Collect(maps.Values(groups))
	slices.SortFunc(list, func(a, b *noticeGroup) int {
		return cmp.Or(cmp.Compare(a.Licenses, b.Licenses), cmp.Compare(a.UsedBy[0].Name, b.UsedBy[0].Name))
	})
	overview := map[string]int{}
	for i, g := range list {
		g.ID = fmt.Sprintf("licence-%d", i+1)
		overview[g.Licenses] += len(g.UsedBy)
	}
	type count struct {
		Name  string
		Count int
	}
	var counts []count
	for _, name := range slices.Sorted(maps.Keys(overview)) {
		counts = append(counts, count{name, overview[name]})
	}
	t, err := template.New("notices").Parse(noticesHTML)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, map[string]any{"Overview": counts, "Groups": list}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
