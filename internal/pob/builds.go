package pob

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// SavedBuild is a build in the user's Path of Building folder.
type SavedBuild struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Class string `json:"class"`
	Level uint32 `json:"level"`
}

// OpenBuild is the build PoB Redux has open.
type OpenBuild struct {
	Build
	// Path is the build's file; empty when it was never saved.
	Path string `json:"path"`
}

// Builds are the builds to compare with.
type Builds struct {
	// Open is null when no build is open.
	Open  *OpenBuild   `json:"open"`
	Saved []SavedBuild `json:"saved"`
}

var errOtherGame = &ToolError{Message: "PoB Redux has a Path of Exile 1 build open"}

type character struct {
	Name    string  `json:"name"`
	Level   uint32  `json:"level"`
	Game    string  `json:"game"`
	File    *string `json:"file"`
	Unsaved bool    `json:"unsaved"`
}

func (c *Client) character(ctx context.Context) (character, error) {
	var ch character
	if err := c.call(ctx, "get_character", map[string]any{}, &ch); err != nil {
		return character{}, err
	}
	if ch.Game != "poe2" {
		return character{}, errOtherGame
	}
	return ch, nil
}

// Builds lists the saved builds and names the open one.
func (c *Client) Builds(ctx context.Context) (Builds, error) {
	var list struct {
		Builds []struct {
			Path  string  `json:"path"`
			Name  string  `json:"name"`
			Class *string `json:"class_name"`
			Level *uint32 `json:"level"`
		} `json:"builds"`
	}
	if err := c.call(ctx, "list_local_builds", map[string]any{}, &list); err != nil {
		return Builds{}, err
	}
	out := Builds{Saved: []SavedBuild{}}
	for _, b := range list.Builds {
		out.Saved = append(out.Saved, SavedBuild{
			Path: filepath.Clean(b.Path), Name: b.Name, Class: deref(b.Class), Level: deref(b.Level),
		})
	}
	ch, err := c.character(ctx)
	if noBuildOpen(err) {
		return out, nil
	}
	if err != nil {
		return Builds{}, err
	}
	out.Open = &OpenBuild{Name: ch.Name, Level: ch.Level}
	if file := deref(ch.File); file != "" {
		// Path of Building joins paths with `/` on Windows too, unlike the list.
		out.Open.Path = filepath.Clean(file)
	}
	return out, nil
}

// Open opens a saved build in PoB Redux in place of the open one. When the open one has unsaved
// changes it does nothing and reports false, unless discard is set.
func (c *Client) Open(ctx context.Context, path string, discard bool) (bool, error) {
	if !discard {
		ch, err := c.character(ctx)
		if err != nil && !noBuildOpen(err) {
			return false, err
		}
		if ch.Unsaved {
			return false, nil
		}
	}
	if err := c.call(ctx, "load_build", map[string]any{"source": path}, nil); err != nil {
		return false, err
	}
	return true, nil
}

func noBuildOpen(err error) bool {
	refused, ok := errors.AsType[*ToolError](err)
	return ok && strings.Contains(refused.Message, "no build is loaded")
}

func deref[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}
