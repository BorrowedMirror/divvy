package app

import (
	"net/url"
	"strings"
)

// LookupSite is a site an item can be looked up on from the panel. Sent to the frontend.
type LookupSite string

// LookupSite values.
const (
	LookupPoe2db       LookupSite = "poe2db"
	LookupWiki         LookupSite = "wiki"
	LookupCraftOfExile LookupSite = "craft_of_exile"
)

var lookupSites = []LookupSite{LookupPoe2db, LookupWiki, LookupCraftOfExile}

// UnmarshalText accepts only the [LookupSite] values.
func (s *LookupSite) UnmarshalText(b []byte) error {
	return parseEnum(s, b, lookupSites...)
}

func lookupURL(site LookupSite, name, itemText string) (u string, ok bool) {
	// name is a unique's name or a base type. The hosts are fixed here, so the web view can only
	// open these three sites, and name is always one escaped path segment.
	if site == LookupCraftOfExile {
		// Craft of Exile ignores name and imports itemText (the game's copied item text, advanced
		// Ctrl+Alt+C for mods) from its `eimport` query parameter, which its page submits to its
		// Item Importer on load.
		u = "https://beta.craftofexile.com/?game=poe2"
		text := strings.ReplaceAll(itemText, "\r\n", "\n")
		if strings.TrimSpace(text) != "" {
			u += "&eimport=" + url.QueryEscape(text)
		}
		return u, true
	}
	page := strings.ReplaceAll(strings.TrimSpace(name), " ", "_")
	if page == "" {
		return "", false
	}
	base := "https://www.poe2wiki.net/wiki/"
	if site == LookupPoe2db {
		base = "https://poe2db.tw/us/"
	}
	return base + url.PathEscape(page), true
}
