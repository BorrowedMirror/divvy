package app

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/trade"
)

// tradeMock is the trade site, poe.ninja and poe2scout on one local server: two listings (1
// divine, 200 exalted) for any search, a divine rate of 100 exalted for every league, and
// leagues Dawn and Standard. Routes named in failing answer 500.
type tradeMock struct {
	server *httptest.Server

	mu      sync.Mutex
	failing map[string]bool
	hits    map[string]int
}

const (
	mockLeagues = `{"result":[{"id":"Dawn","realm":"poe2"},{"id":"Standard","realm":"poe2"}]}`
	mockStatic  = `{"result":[{"id":"Currency","entries":[{"id":"divine","text":"Divine Orb","image":"/divine.png"}]}]}`
	mockSearch  = `{"id":"Q1","result":["a","b"],"total":2}`
	mockFetch   = `{"result":[` +
		`{"id":"a","listing":{"price":{"type":"~price","amount":1,"currency":"divine"},"account":{"name":"One","online":{"league":"Standard"}}}},` +
		`{"id":"b","listing":{"price":{"type":"~price","amount":200,"currency":"exalted"},"account":{"name":"Two","online":null}}}]}`
	mockScoutLeagues = `[{"Value":"Standard","DivinePrice":100,"BaseCurrencyApiId":"exalted"},{"Value":"Dawn","DivinePrice":100,"BaseCurrencyApiId":"exalted"}]`
)

func newTradeMock(t *testing.T) *tradeMock {
	t.Helper()
	m := &tradeMock{failing: map[string]bool{}, hits: map[string]int{}}
	m.server = httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(m.server.Close)
	return m
}

func (m *tradeMock) serve(w http.ResponseWriter, r *http.Request) {
	key := route(r.URL.Path)
	m.mu.Lock()
	m.hits[key]++
	fail := m.failing[key]
	m.mu.Unlock()
	if fail {
		http.Error(w, `{"error":{"message":"mock failure"}}`, http.StatusInternalServerError)
		return
	}
	body, ok := map[string]string{
		"leagues":       mockLeagues,
		"static":        mockStatic,
		"search":        mockSearch,
		"fetch":         mockFetch,
		"scout-leagues": mockScoutLeagues,
	}[key]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(body))
}

func route(path string) string {
	switch {
	case path == "/api/trade2/data/leagues":
		return "leagues"
	case path == "/api/trade2/data/static":
		return "static"
	case strings.HasPrefix(path, "/api/trade2/search/"):
		return "search"
	case strings.HasPrefix(path, "/api/trade2/fetch/"):
		return "fetch"
	case path == "/poe2/Leagues":
		return "scout-leagues"
	}
	return path
}

func (m *tradeMock) fail(key string) {
	m.mu.Lock()
	m.failing[key] = true
	m.mu.Unlock()
}

func (m *tradeMock) hit(key string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hits[key]
}

// sources are uncached price sources that all talk to the mock.
func (m *tradeMock) sources(t *testing.T) *priceSources {
	t.Helper()
	u, err := url.Parse(m.server.URL)
	require.NoError(t, err)
	client, err := trade.NewClient(trade.Config{BaseURL: u, UserAgent: "divvy-test", FetchCount: 20})
	require.NoError(t, err)
	opts := trade.SourceOptions{BaseURL: u, UserAgent: "divvy-test"}
	ninja, err := trade.NewNinjaSource(opts)
	require.NoError(t, err)
	scout, err := trade.NewScoutSource(opts)
	require.NoError(t, err)
	return &priceSources{trade: client, ninja: ninja, scout: scout}
}
