package app

import (
	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/core"
	"github.com/BorrowedMirror/divvy/internal/ipc"
)

// Real items are a few KiB.
const maxItemText = 64 * 1024

type itemTextError struct {
	msg string
	err error // the parser's error, nil for oversized text
}

func (e *itemTextError) Error() string { return e.msg }

func (e *itemTextError) Unwrap() error { return e.err }

var _ ipc.KindedError = (*itemTextError)(nil)

// IPCKind is the frontend error kind: [ipc.KindParse].
func (*itemTextError) IPCKind() ipc.Kind { return ipc.KindParse }

type uniqueIndex interface {
	UniquesByBase(baseType string) []*core.UniqueDef
}

func processItemText(text string, catalog core.Catalog, opts *core.QueryOptions) (*core.ParsedItem, core.FilterSet, error) {
	// catalog may be nil: no stat matching, no unique candidates.
	if len(text) > maxItemText {
		return nil, core.FilterSet{}, &itemTextError{msg: "item text too large"}
	}
	item, err := core.ParseItem(text)
	if err != nil {
		return nil, core.FilterSet{}, &itemTextError{msg: err.Error(), err: err}
	}
	if catalog != nil {
		core.MatchStats(item, catalog)
	}
	filters := core.BuildFilters(item, opts)
	// Catalogs that index uniques by base list the candidates of an unidentified unique.
	if byBase, ok := catalog.(uniqueIndex); ok && item.Rarity == core.RarityUnique && item.Unidentified {
		uniques := byBase.UniquesByBase(item.BaseType)
		names := make([]string, 0, len(uniques))
		for _, u := range uniques {
			names = append(names, u.Name)
		}
		filters.UniqueCandidates = names
	}
	return item, filters, nil
}

func queryOptions(settings *config.Settings, league string) core.QueryOptions {
	return core.QueryOptions{
		League:         league,
		Status:         settings.Trade.Sellers,
		WidenPct:       settings.Trade.WidenPct,
		EnableAllStats: settings.Trade.EnableAllStats,
	}
}
