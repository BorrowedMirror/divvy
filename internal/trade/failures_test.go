package trade

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/core"
)

// badHost passes checkBaseURL but no request can be built from it.
func badHost() *url.URL { return &url.URL{Scheme: "http", Host: "bad host"} }

func requireKind(t *testing.T, want ErrorKind, err error) {
	t.Helper()
	require.Error(t, err)
	assert.Equal(t, want, asTradeErr(t, err).Kind, "%v", err)
}

func TestUnbuildableRequestsAreTransportErrors(t *testing.T) {
	cfg := DefaultConfig("dev")
	cfg.BaseURL = badHost()
	c := newClient(t, cfg)
	_, err := c.Leagues(t.Context())
	requireKind(t, KindTransport, err)
	_, err = c.CurrencyIcons(t.Context())
	requireKind(t, KindTransport, err)
	search := testFilters(core.RouteSearch, "Gold Ring")
	_, err = c.Price(t.Context(), &PriceRequest{Filters: search})
	requireKind(t, KindTransport, err)
	exchange := testFilters(core.RouteExchange, "Divine Orb")
	_, err = c.Price(t.Context(), &PriceRequest{Filters: exchange})
	requireKind(t, KindTransport, err)

	ninja := newNinja(t, badHost(), DefaultSourceCacheTTL)
	_, err = ninja.Rates(t.Context(), ninjaLeague)
	requireKind(t, KindTransport, err)
	scout := newScout(t, badHost(), DefaultSourceCacheTTL)
	_, err = scout.Rates(t.Context(), scoutLeagueStr)
	requireKind(t, KindTransport, err)
}

func TestUnbuildableRequestAfterACachedStep(t *testing.T) {
	m := newMock(t)
	m.mount(mockSpec{Path: "/api/trade2/data/static", Expect: 1}, respond(200, fixtureBytes(t, "static.sample.json")))
	m.mount(mockSpec{Method: "POST", Path: "/api/trade2/search/poe2/Standard", Expect: 1}, searchOK(t))
	c := newClient(t, tradeConfig(m))
	_, ok, err := c.staticID(t.Context(), "Orb of Transmutation")
	require.NoError(t, err)
	require.True(t, ok)
	_, err = c.search(t.Context(), "Standard", testQuery())
	require.NoError(t, err)

	c.Config().BaseURL = badHost()
	f := testFilters(core.RouteExchange, "Orb of Transmutation")
	_, err = c.listingsFor(t.Context(), &f)
	requireKind(t, KindTransport, err)
	_, err = c.searchListings(t.Context(), "Standard", testQuery())
	requireKind(t, KindTransport, err)
}

func TestExchangeFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		resp response
		want ErrorKind
	}{
		{"server error", respond(500, []byte(`{"error":{"message":"down"}}`)), KindHTTP},
		{"invalid JSON", respond(200, []byte(`{"result":`)), KindDecode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMock(t)
			m.mount(mockSpec{Path: "/api/trade2/data/static", Expect: 1}, respond(200, fixtureBytes(t, "static.sample.json")))
			m.mount(mockSpec{Method: "POST", Path: "/api/trade2/exchange/poe2/Standard", Expect: 1}, tc.resp)
			f := testFilters(core.RouteExchange, "Orb of Transmutation")
			_, err := newClient(t, tradeConfig(m)).Price(t.Context(), &PriceRequest{Filters: f})
			requireKind(t, tc.want, err)
		})
	}
}

func TestFetchFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		resp response
		want ErrorKind
	}{
		{"server error", respond(502, []byte("bad gateway")), KindHTTP},
		{"invalid JSON", respond(200, []byte(`{"result":[`)), KindDecode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMock(t)
			m.mount(mockSpec{Method: "POST", Expect: 1}, searchOK(t))
			m.mount(mockSpec{Method: "GET", Expect: anyHits}, tc.resp)
			_, err := newClient(t, tradeConfig(m)).searchListings(t.Context(), "Standard", testQuery())
			requireKind(t, tc.want, err)
		})
	}
}

func TestExchangeListingsStopAtFetchCount(t *testing.T) {
	m := newMock(t)
	m.mount(mockSpec{Path: "/api/trade2/data/static", Expect: 1}, respond(200, fixtureBytes(t, "static.sample.json")))
	m.mount(mockSpec{Method: "POST", Expect: 1}, respond(200, fixtureBytes(t, "exchange.json")))
	cfg := tradeConfig(m)
	cfg.FetchCount = 1
	page, err := newClient(t, cfg).listingsFor(t.Context(), new(testFilters(core.RouteExchange, "Orb of Transmutation")))
	require.NoError(t, err)
	assert.Equal(t, uint32(3), page.Total)
	assert.Len(t, page.Listings, 1)
}

func TestExchangeRouteFallsBackToTheItemName(t *testing.T) {
	m := newMock(t)
	m.mount(mockSpec{Path: "/api/trade2/data/static", Expect: 1}, respond(200, fixtureBytes(t, "static.sample.json")))
	body, err := json.Marshal(exchangeBody("transmute", core.StatusOnline))
	require.NoError(t, err)
	m.mount(mockSpec{Method: "POST", Match: matchers(bodyJSON(t, body)), Expect: 1}, respond(200, fixtureBytes(t, "exchange.json")))
	f := testFilters(core.RouteExchange, "")
	f.BaseType = nil
	f.Name = new("Orb of Transmutation")
	page, err := newClient(t, tradeConfig(m)).listingsFor(t.Context(), &f)
	require.NoError(t, err)
	assert.Len(t, page.Listings, 3)
}

func TestUnencodableQueryIsADecodeError(t *testing.T) {
	q := testQuery()
	q.Query.Stats[0].Filters = []core.StatCondition{{ID: "x", Value: core.Bounds{Min: new(math.NaN())}}}
	_, err := newClient(t, DefaultConfig("dev")).search(t.Context(), "Standard", q)
	requireKind(t, KindDecode, err)
	assert.Contains(t, err.Error(), "search query")
}

func TestCancelledContextSendsNothing(t *testing.T) {
	m := newMock(t)
	m.mount(mockSpec{Expect: 0}, respond(200, fixtureBytes(t, "leagues.json")))
	cfg := tradeConfig(m)
	cfg.CacheTTL = 0
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := newClient(t, cfg).Leagues(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

func TestDataEndpointFailures(t *testing.T) {
	m := newMock(t)
	m.mount(mockSpec{Path: "/api/trade2/data/leagues", Expect: 1}, respond(200, []byte(`{}`)))
	m.mount(mockSpec{Path: "/api/trade2/data/static", Expect: 1}, respond(200, []byte(`{"result":[`)))
	c := newClient(t, tradeConfig(m))
	_, err := c.Leagues(t.Context())
	requireKind(t, KindDecode, err)
	assert.Contains(t, err.Error(), "leagues: no result")
	_, err = c.CurrencyIcons(t.Context())
	requireKind(t, KindDecode, err)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type failingBody struct{ err error }

func (b failingBody) Read([]byte) (int, error) { return 0, b.err }
func (failingBody) Close() error               { return nil }

var errBodyRead = errors.New("connection reset mid-body")

func brokenBodyTransport() roundTripFunc {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: failingBody{errBodyRead}}, nil
	}
}

func TestBodyReadErrorsAreTransportErrors(t *testing.T) {
	c := newClient(t, DefaultConfig("dev"))
	c.http.Transport = brokenBodyTransport()
	_, err := c.Leagues(t.Context())
	requireKind(t, KindTransport, err)
	require.ErrorIs(t, err, errBodyRead)

	ninja := newNinja(t, mustURL(t, "http://localhost"), DefaultSourceCacheTTL)
	ninja.http.Transport = brokenBodyTransport()
	_, err = ninja.Rates(t.Context(), ninjaLeague)
	requireKind(t, KindTransport, err)
	require.ErrorIs(t, err, errBodyRead)
}

func TestTransportErrCausedByTheContextIsTheContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := transportErr(ctx, fmt.Errorf("read: %w", context.Canceled))
	assert.Equal(t, context.Canceled, err)
	err = transportErr(ctx, io.ErrUnexpectedEOF)
	requireKind(t, KindTransport, err)
	err = transportErr(t.Context(), context.Canceled)
	requireKind(t, KindTransport, err)
}

func TestHTTPClientWithACustomDefaultTransport(t *testing.T) {
	orig := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = orig })
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("unused") })
	c := newHTTPClient()
	assert.Nil(t, c.Transport, "falls back to http.DefaultTransport")
	assert.Equal(t, requestTimeout, c.Timeout)
}

func TestInvalidSeedRulesAreAConfigError(t *testing.T) {
	orig := seedRules
	t.Cleanup(func() { seedRules = orig })
	seedRules = map[string]string{"search": "not:a:rule"}
	_, err := NewClient(DefaultConfig("dev"))
	requireKind(t, KindConfig, err)
	assert.Contains(t, err.Error(), "seed rules for search")
}

func TestListingWithoutAccountHasNoSeller(t *testing.T) {
	e := fetchEntry{ID: "a", Listing: fetchListing{Price: &fetchPrice{Amount: 1, Currency: "divine"}}}
	l, ok := listingFromFetch(&e)
	require.True(t, ok)
	assert.Nil(t, l.Seller)
	assert.False(t, l.Online)
}

func TestUnknownErrorKind(t *testing.T) {
	e := &Error{Kind: ErrorKind(99)}
	assert.Equal(t, "unknown trade error", e.Error())
	assert.Empty(t, e.Info().Kind)
}

func TestNinjaExchangeItemWithoutALineIsNotFound(t *testing.T) {
	var ov ninjaOverview
	require.NoError(t, json.Unmarshal([]byte(`{"core":{"primary":"divine"},
		"items":[{"id":"divine","name":"Divine Orb"}],"lines":[{"id":"exalted","primaryValue":0.01},{"id":7}]}`), &ov))
	it := testItem(core.ClassStackableCurrency.Class(), core.CategoryCurrency, nil, "Divine Orb")
	_, _, ok := ov.find(endpointExchange, &it)
	assert.False(t, ok)
}

func TestNinjaOverviewWithoutCoreCurrencyIsADecodeError(t *testing.T) {
	m := newMock(t)
	m.mount(mockSpec{Method: "GET", Path: ninjaExchange, Expect: 1}, respond(200, []byte(`{"core":{},"lines":[]}`)))
	_, err := ninjaSourceFor(t, m).Rates(t.Context(), ninjaLeague)
	requireKind(t, KindDecode, err)
	assert.Contains(t, err.Error(), "no core currency")
}

func TestScoutNullListIsADecodeError(t *testing.T) {
	m := newMock(t)
	m.mount(mockSpec{Path: "/poe2/Leagues", Expect: 1}, jsonResp([]byte("null")))
	_, err := scoutSourceFor(t, m).Rates(t.Context(), scoutLeagueStr)
	requireKind(t, KindDecode, err)
	assert.Contains(t, err.Error(), "expected a list, got null")
}

func TestScoutFindMisses(t *testing.T) {
	items := []scoutItem{{Text: "Divine Orb", Name: new("Headhunter")}}
	nameless := testItem(core.ClassBelt.Class(), core.CategoryUnique, nil, "Leather Belt")
	assert.Nil(t, scoutFind(items, &nameless))
	missing := scoutUnique("Mageblood", "Heavy Belt")
	assert.Nil(t, scoutFind(items, &missing))
	unknown := scoutCurrency("Mirror of Kalandra")
	assert.Nil(t, scoutFind(items, &unknown))
	divine := scoutCurrency("Divine Orb")
	assert.Same(t, &items[0], scoutFind(items, &divine))
}

func TestExchangeEntriesRejectMalformedJSON(t *testing.T) {
	for _, in := range []string{
		`[1]`,
		`{"a":1}`,
		`{"a":{}`,
		`{"a":{},`,
		`[{}`,
		`{1:{}}`,
	} {
		var e exchangeEntries
		require.Error(t, json.Unmarshal([]byte(in), &e), in)
	}
	var e exchangeEntries
	require.NoError(t, json.Unmarshal([]byte(`{"a":{"id":"x"},"b":{"id":"y"}}`), &e))
	assert.Equal(t, []string{"x", "y"}, []string{e[0].ID, e[1].ID})
	require.ErrorContains(t, json.Unmarshal([]byte(`"x"`), &e), "expected a map or list")
}
