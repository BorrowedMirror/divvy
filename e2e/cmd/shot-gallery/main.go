// Command shot-gallery builds one self-contained HTML page from the e2e screenshot artifacts of
// a run, one row per test step and a column per platform, for CI to upload unzipped so it opens
// in the browser.
//
//	shot-gallery -in <dir of e2e-screenshots-<platform>/> -out gallery.html [-title T] [-run URL]
package main

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

//go:embed gallery.html.tmpl
var page string

const prefix = "e2e-screenshots-"

var labels = map[string]string{
	"linux-x11": "Linux X11", "linux-wayland": "Wayland (sway)", "windows": "Windows", "macos": "macOS",
}

var order = []string{"linux-x11", "linux-wayland", "windows", "macos"}

type row struct {
	Area string            `json:"area"`
	Test string            `json:"test"`
	Shot string            `json:"shot"`
	Name string            `json:"name"`
	Img  map[string]string `json:"img"`
}

type gallery struct {
	Plats [][2]string `json:"plats"`
	Rows  []row       `json:"rows"`
	Count int         `json:"-"`
}

func main() {
	in := flag.String("in", ".", "directory holding the e2e-screenshots-<platform> folders")
	out := flag.String("out", "gallery.html", "page to write")
	title := flag.String("title", "E2E screenshots", "page heading")
	run := flag.String("run", "", "URL of the workflow run")
	flag.Parse()

	g, err := collect(*in)
	if err != nil {
		log.Fatal(err)
	}
	var buf bytes.Buffer
	if err := render(&buf, g, *title, *run); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, buf.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%d screenshots, %d steps, %d platforms -> %s\n", g.Count, len(g.Rows), len(g.Plats), *out)
}

func collect(dir string) (gallery, error) {
	var g gallery
	dirs, err := filepath.Glob(filepath.Join(dir, prefix+"*"))
	if err != nil {
		return g, err
	}
	byName := map[string]*row{}
	seen := map[string]bool{}
	for _, d := range dirs {
		plat := strings.TrimPrefix(filepath.Base(d), prefix)
		err := filepath.WalkDir(d, func(f string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || filepath.Ext(f) != ".png" {
				return err
			}
			b, err := os.ReadFile(f)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(d, f)
			if err != nil {
				return err
			}
			stem := strings.TrimSuffix(filepath.ToSlash(rel), ".png")
			r := byName[stem]
			if r == nil {
				r = newRow(stem)
				byName[stem] = r
			}
			r.Img[plat] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
			seen[plat] = true
			g.Count++
			return nil
		})
		if err != nil {
			return g, err
		}
	}
	for _, p := range order {
		if seen[p] {
			g.Plats = append(g.Plats, [2]string{p, labels[p]})
			delete(seen, p)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(seen)) {
		g.Plats = append(g.Plats, [2]string{p, p})
	}
	for _, k := range slices.Sorted(maps.Keys(byName)) {
		g.Rows = append(g.Rows, *byName[k])
	}
	return g, nil
}

func newRow(stem string) *row {
	r := &row{Test: stem, Name: stem, Img: map[string]string{}}
	name, shot, ok := strings.Cut(stem[strings.LastIndex(stem, "/")+1:], "-")
	if !ok || !strings.Contains(stem, "/") {
		return r
	}
	path := stem[:strings.LastIndex(stem, "/")+1] + name
	parts := strings.Split(path, "/")
	steps := make([]string, len(parts)-1)
	for i, p := range parts[1:] {
		steps[i] = words(p)
	}
	r.Area = strings.TrimPrefix(parts[0], "Test")
	r.Test = strings.Join(steps, " / ")
	r.Shot = shot
	r.Name = path
	return r
}

var wordStart = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func words(s string) string {
	s = strings.ToLower(wordStart.ReplaceAllString(s, "$1 $2"))
	return strings.ToUpper(s[:1]) + s[1:]
}

func render(buf *bytes.Buffer, g gallery, title, run string) error {
	data, err := json.Marshal(g)
	if err != nil {
		return err
	}
	t, err := template.New("page").Parse(page)
	if err != nil {
		return err
	}
	return t.Execute(buf, map[string]any{
		"Title": title, "Run": run, "Count": g.Count, "Steps": len(g.Rows), "Plats": len(g.Plats),
		"Data": template.JS(data),
	})
}
