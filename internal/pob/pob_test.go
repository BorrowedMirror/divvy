package pob

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/core"
)

const (
	characterReply = `{"name":"Nightahfall","level":65,"game":"poe2"}`
	// Path of Building shows this build's skill as average damage, so CombinedDPS has no poison.
	averageStats  = `{"stats":{"TotalDPS":1178.8,"CombinedDPS":308.2,"TotalDotDPS":12518.1}}`
	minionStats   = `{"stats":{"TotalDPS":100,"CombinedDPS":100,"TotalDotDPS":0,"Minion.CombinedDPS":40000}}`
	noMinionStats = `{"stats":{"TotalDPS":1000,"CombinedDPS":1000,"TotalDotDPS":0,"Minion.CombinedDPS":null}}`
	hitStats      = `{"stats":{"TotalDPS":1000,"CombinedDPS":1000,"TotalDotDPS":0}}`
	combinedStats = `{"stats":{"TotalDPS":100,"CombinedDPS":5100,"TotalDotDPS":5000}}`
	gearReply     = `{"slots":[{"slot":"Weapon 1","itemId":9},{"slot":"Ring 1","itemId":2},{"slot":"Ring 2","itemId":16},` +
		`{"slot":"Charm 1","itemId":3},{"slot":"Charm 2","itemId":0},{"slot":"Jewel 42747","itemId":0}]}`
)

type call struct {
	tool string
	args map[string]any
}

type fakePob struct {
	calls []call
	// tools answers by tool name, or by "tool slot" for one slot.
	tools map[string]string
}

func structured(reply string) string {
	return `{"jsonrpc":"2.0","id":1,"result":{"resultType":"complete","content":[],"structuredContent":` + reply + `}}`
}

func toolList(description string) string {
	return `{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"preview_item","description":"` + description + `"}]}}`
}

func refusal(msg string) string {
	return `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"` + msg + `"}],"isError":true}}`
}

func newFake(t *testing.T, stats string, previews map[string]string) (*Client, *fakePob) {
	t.Helper()
	f := &fakePob{tools: map[string]string{
		"get_character":  structured(characterReply),
		"get_items":      structured(gearReply),
		"get_stats":      structured(stats),
		"equip_item_raw": structured(`{"ok":true}`),
		"tools/list":     toolList("the stat `delta` (with `TotalDotDPS`)"),
	}}
	for slot, reply := range previews {
		f.tools["preview_item "+slot] = reply
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, "missing or wrong bearer token", http.StatusUnauthorized)
			return
		}
		var req rpcRequest
		if !assert.NoError(t, json.UnmarshalRead(r.Body, &req)) {
			return
		}
		f.calls = append(f.calls, call{req.Params.Name, req.Params.Arguments})
		reply, ok := f.tools[cmp.Or(req.Params.Name, req.Method)]
		if !ok {
			reply, ok = f.tools[fmt.Sprintf("%s %v", req.Params.Name, req.Params.Arguments["slot"])]
		}
		if !ok {
			reply = refusal("unexpected call")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data:\n\ndata: %s\n\n", reply)
	}))
	t.Cleanup(srv.Close)
	return testClient(t, srv.URL, "secret\n"), f
}

func testClient(t *testing.T, url, token string) *Client {
	t.Helper()
	c, err := NewClient(DefaultPort)
	require.NoError(t, err)
	c.addr = strings.TrimPrefix(url, "http://")
	c.tokenFile = filepath.Join(t.TempDir(), "mcp-token")
	require.NoError(t, os.WriteFile(c.tokenFile, []byte(token), 0o600))
	return c
}

func previewReply(slot, delta string) string {
	return structured(fmt.Sprintf(`{"slot":%q,"item":"New","replaces":"Old","delta":%s,"requirementsShort":[],"othersShort":[],"notCounted":[]}`, slot, delta))
}

func TestCompareScoresBothRingsBestFirst(t *testing.T) {
	c, f := newFake(t, hitStats, map[string]string{
		"Ring 1": previewReply("Ring 1", `{"TotalDPS":{"from":1000,"to":900},"CombinedDPS":{"from":1000,"to":900},"TotalEHP":{"from":1000,"to":1100}}`),
		"Ring 2": previewReply("Ring 2", `{"Life":{"from":1106,"to":1203},"CombinedDPS":{"from":1000,"to":1100},"TotalDPS":{"from":1000,"to":1100}}`),
	})
	got, err := c.Compare(t.Context(), core.ClassRing.Class(), "ring text")
	require.NoError(t, err)
	assert.Equal(t, Build{Name: "Nightahfall", Level: 65}, got.Build)
	require.Len(t, got.Slots, 2)
	assert.Equal(t, "Ring 2", got.Slots[0].Slot)
	assert.Equal(t, VerdictUpgrade, got.Slots[0].Verdict)
	assert.Equal(t, []StatChange{{statCombinedDPS, 1000, 1100}, {"Life", 1106, 1203}}, got.Slots[0].Changes)
	assert.Equal(t, VerdictTradeOff, got.Slots[1].Verdict)
	for _, call := range f.calls {
		assert.NotContains(t, call.tool, "equip", "comparing must not change the build")
	}
}

func TestVerdicts(t *testing.T) {
	for name, tc := range map[string]struct {
		stats, delta string
		want         Verdict
	}{
		"less damage":      {hitStats, `{"CombinedDPS":{"from":1000,"to":900}}`, VerdictDowngrade},
		"barely any":       {hitStats, `{"CombinedDPS":{"from":1000,"to":1005}}`, VerdictSimilar},
		"only mana":        {hitStats, `{"Mana":{"from":100,"to":200}}`, VerdictSimilar},
		"poison unchanged": {averageStats, `{"TotalEHP":{"from":1000,"to":2000}}`, VerdictUpgrade},
		"poison reported":  {averageStats, `{"TotalDPS":{"from":1178.8,"to":1251.6},"TotalDotDPS":{"from":12518.1,"to":12763.9}}`, VerdictUpgrade},
		"poison worse":     {averageStats, `{"TotalDPS":{"from":1178.8,"to":1251.6},"TotalDotDPS":{"from":12518.1,"to":10980.4}}`, VerdictDowngrade},
		"few hits lost":    {averageStats, `{"TotalDPS":{"from":1178.8,"to":1024},"TotalDotDPS":{"from":12518.1,"to":12547.2}}`, VerdictSimilar},
		"poison disabled":  {averageStats, `{"CombinedDPS":{"from":308.2,"to":0},"TotalDotDPS":{"from":12518.1,"to":0},"TotalEHP":{"from":1000,"to":1100}}`, VerdictTradeOff},
		"poison combined":  {combinedStats, `{"TotalDPS":{"from":100,"to":90},"CombinedDPS":{"from":5100,"to":5500}}`, VerdictUpgrade},
		"minions":          {minionStats, `{"TotalEHP":{"from":1000,"to":2000}}`, VerdictUnclear},
		"no minions":       {noMinionStats, `{"TotalEHP":{"from":1000,"to":2000}}`, VerdictUpgrade},
		"skill disabled":   {hitStats, `{"CombinedDPS":{"from":1000,"to":0}}`, VerdictDowngrade},
		"from no hit pool": {hitStats, `{"TotalEHP":{"from":0,"to":10}}`, VerdictUpgrade},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := newFake(t, tc.stats, map[string]string{"Belt": previewReply("Belt", tc.delta)})
			got, err := c.Compare(t.Context(), core.ClassBelt.Class(), "belt text")
			require.NoError(t, err)
			require.Len(t, got.Slots, 1)
			assert.Equal(t, tc.want, got.Slots[0].Verdict)
			assert.Equal(t, tc.stats == minionStats, got.Minions)
		})
	}
}

func TestDamageOverTimeThatIsNotReportedIsUnclear(t *testing.T) {
	c, f := newFake(t, averageStats, map[string]string{"Belt": previewReply("Belt", `{"TotalDPS":{"from":1178.8,"to":1251.6}}`)})
	f.tools["tools/list"] = toolList("the stat `delta`")
	got, err := c.Compare(t.Context(), core.ClassBelt.Class(), "belt text")
	require.NoError(t, err)
	assert.Equal(t, VerdictUnclear, got.Slots[0].Verdict)

	f.tools["tools/list"] = "not json"
	_, err = c.Compare(t.Context(), core.ClassBelt.Class(), "belt text")
	require.ErrorContains(t, err, "unexpected reply")
}

func TestCompareReportsTheEquippedItemAndWarnings(t *testing.T) {
	c, _ := newFake(t, averageStats, map[string]string{
		"Gloves": structured(`{"slot":"Gloves","item":"Beast Mitts","replaces":"Beast Mitts","delta":{}}`),
		"Helmet": structured(`{"slot":"Helmet","item":"Shabby Hood","replaces":null,"delta":{},"requirementsShort":["Str 121"],` +
			`"othersShort":[{"slot":"Body Armour","item":"Serpentscale Coat","attribute":"Dex","required":59,"have":15}],"notCounted":["Odd line"]}`),
	})
	got, err := c.Compare(t.Context(), core.ClassGloves.Class(), "gloves")
	require.NoError(t, err)
	assert.Equal(t, VerdictEquipped, got.Slots[0].Verdict)

	got, err = c.Compare(t.Context(), core.ClassHelmet.Class(), "helmet")
	require.NoError(t, err)
	assert.Nil(t, got.Slots[0].Replaces)
	assert.Equal(t, []string{"Str 121"}, got.Slots[0].RequirementsShort)
	assert.Equal(t, []AttributeShort{{"Body Armour", new("Serpentscale Coat"), "Dex", 59, 15}}, got.Slots[0].OthersShort)
	assert.Equal(t, []string{"Odd line"}, got.Slots[0].NotCounted)
}

func TestCandidateSlots(t *testing.T) {
	gear := []equipSlot{{"Ring 1", 2}, {"Ring 2", 16}, {"Charm 1", 3}, {"Charm 2", 0}, {"Jewel 42747", 0}}
	for _, tc := range []struct {
		class core.ItemClass
		want  []string
	}{
		{core.ClassRing.Class(), []string{"Ring 1", "Ring 2"}},
		{core.ClassCharm.Class(), []string{"Charm 2"}},
		{core.ClassJewel.Class(), []string{"Jewel 42747"}},
		{core.WeaponClass("Daggers"), []string{"Weapon 1", "Weapon 2"}},
		{core.WeaponClass("One Hand Maces"), []string{"Weapon 1", "Weapon 2"}},
		{core.WeaponClass("Bows"), []string{"Weapon 1"}},
		{core.ClassWaystone.Class(), nil},
	} {
		assert.Equal(t, tc.want, candidateSlots(tc.class, gear), tc.class)
	}
	for _, kind := range Comparable {
		assert.NotEmpty(t, candidateSlots(kind.Class(), gear), kind)
	}
}

func TestCompareSkipsASlotThatRefusesTheItem(t *testing.T) {
	c, _ := newFake(t, hitStats, map[string]string{
		"Weapon 1": previewReply("Weapon 1", `{"CombinedDPS":{"from":1000,"to":1200}}`),
		"Weapon 2": refusal("Dagger does not fit Weapon 2"),
	})
	got, err := c.Compare(t.Context(), core.WeaponClass("Daggers"), "dagger")
	require.NoError(t, err)
	require.Len(t, got.Slots, 1)
	assert.Equal(t, "Weapon 1", got.Slots[0].Slot)
}

func TestRefusals(t *testing.T) {
	c, f := newFake(t, hitStats, map[string]string{"Boots": refusal("could not parse the item")})
	var refused *ToolError
	_, err := c.Compare(t.Context(), core.ClassBoots.Class(), "boots")
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, "could not parse the item", refused.Message)

	_, err = c.Compare(t.Context(), core.ClassWaystone.Class(), "waystone")
	require.ErrorAs(t, err, &refused)

	f.tools["get_items"] = structured(`{"slots":[]}`)
	_, err = c.Compare(t.Context(), core.ClassJewel.Class(), "jewel")
	require.ErrorAs(t, err, &refused, "no allocated jewel socket")

	f.tools["get_character"] = structured(`{"name":"x","level":1,"game":"poe1"}`)
	_, err = c.character(t.Context())
	require.ErrorAs(t, err, &refused)

	f.tools["get_character"] = `{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"unknown tool"}}`
	_, err = c.character(t.Context())
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, "unknown tool", refused.Message)
}

func TestEquipNamesTheSlot(t *testing.T) {
	c, f := newFake(t, hitStats, nil)
	require.NoError(t, c.Equip(t.Context(), "ring text", "Ring 2"))
	assert.Equal(t, []call{{"equip_item_raw", map[string]any{"item_text": "ring text", "slot": "Ring 2"}}}, f.calls)
}

const savedBuilds = `{"directory":"/b","builds":[` +
	`{"path":"/b/a.xml","name":"Nightahfall","class_name":"Shadow","ascend_class_name":"None","level":65,"modified":1},` +
	`{"path":"/b/x/c.xml","name":"Bow","class_name":"Ranger","ascend_class_name":"Deadeye","level":92,"modified":2},` +
	`{"path":"/b/d.xml","name":"New","class_name":null,"ascend_class_name":null,"level":null,"modified":3}]}`

func TestBuilds(t *testing.T) {
	c, f := newFake(t, hitStats, nil)
	f.tools["list_local_builds"] = structured(savedBuilds)
	saved := []SavedBuild{
		{filepath.FromSlash("/b/a.xml"), "Nightahfall", "Shadow", 65},
		{filepath.FromSlash("/b/x/c.xml"), "Bow", "Ranger", 92},
		{filepath.FromSlash("/b/d.xml"), "New", "", 0},
	}
	got, err := c.Builds(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Builds{Open: &OpenBuild{Build: Build{"Nightahfall", 65}}, Saved: saved}, got)

	f.tools["get_character"] = structured(`{"name":"Nightahfall","level":65,"game":"poe2","file":"/b//a.xml"}`)
	got, err = c.Builds(t.Context())
	require.NoError(t, err)
	assert.Equal(t, saved[0].Path, got.Open.Path)

	f.tools["get_character"] = refusal("no build is loaded; call new_build first")
	got, err = c.Builds(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Builds{Saved: saved}, got)

	f.tools["get_character"] = structured(`{"name":"x","level":1,"game":"poe1"}`)
	_, err = c.Builds(t.Context())
	require.ErrorIs(t, err, errOtherGame)
}

func TestOpenKeepsUnsavedChanges(t *testing.T) {
	c, f := newFake(t, hitStats, nil)
	f.tools["load_build"] = structured(`{"loaded":true}`)
	load := call{"load_build", map[string]any{"source": "/b/a.xml"}}

	f.tools["get_character"] = structured(`{"name":"x","level":1,"game":"poe2","unsaved":true}`)
	opened, err := c.Open(t.Context(), "/b/a.xml", false)
	require.NoError(t, err)
	assert.False(t, opened)
	assert.NotContains(t, f.calls, load)

	opened, err = c.Open(t.Context(), "/b/a.xml", true)
	require.NoError(t, err)
	assert.True(t, opened)
	assert.Contains(t, f.calls, load)

	for _, reply := range []string{structured(characterReply), refusal("no build is loaded")} {
		f.tools["get_character"], f.calls = reply, nil
		opened, err = c.Open(t.Context(), "/b/a.xml", false)
		require.NoError(t, err)
		assert.True(t, opened)
		assert.Contains(t, f.calls, load)
	}

	f.tools["get_character"], f.calls = structured(`{"name":"x","level":1,"game":"poe1"}`), nil
	_, err = c.Open(t.Context(), "/b/a.xml", false)
	require.ErrorIs(t, err, errOtherGame)
	assert.NotContains(t, f.calls, load)
}

func TestOpenStopsWhenUnsavedChangesAreUnknown(t *testing.T) {
	c, f := newFake(t, hitStats, nil)
	f.tools["load_build"] = structured(`{"loaded":true}`)
	for _, reply := range []string{refusal("the engine is busy"), `{"jsonrpc":"2.0","id":1,"error":{"message":"internal error"}}`} {
		f.tools["get_character"], f.calls = reply, nil
		_, err := c.Open(t.Context(), "/b/a.xml", false)
		require.Error(t, err)
		assert.Len(t, f.calls, 1)
	}
}

func TestARefusedListOrBuildIsReported(t *testing.T) {
	c, f := newFake(t, hitStats, nil)
	f.tools["list_local_builds"] = refusal("the builds folder is missing")
	_, err := c.Builds(t.Context())
	require.ErrorContains(t, err, "the builds folder is missing")

	f.tools["load_build"] = refusal("the file is gone")
	opened, err := c.Open(t.Context(), "/b/a.xml", false)
	require.ErrorContains(t, err, "the file is gone")
	assert.False(t, opened)
}

func TestAServerThatDoesNotAnswerIsNotCalledUnavailable(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		// The server only notices the client leaving once it has read the request.
		_, _ = io.Copy(io.Discard, r.Body)
		cancel()
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	_, err := testClient(t, srv.URL, "secret").character(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, ErrUnavailable)
}

func TestConnectionsAreNotKept(t *testing.T) {
	var kept atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kept.Store(!r.Close)
		_, _ = w.Write([]byte(structured(characterReply)))
	}))
	t.Cleanup(srv.Close)
	_, err := testClient(t, srv.URL, "secret").character(t.Context())
	require.NoError(t, err)
	assert.False(t, kept.Load())
}

func TestDetected(t *testing.T) {
	c, f := newFake(t, hitStats, nil)
	assert.True(t, c.Detected(t.Context()))
	assert.Empty(t, f.calls)
	require.NoError(t, os.Remove(c.tokenFile))
	assert.False(t, c.Detected(t.Context()), "the server was never turned on")

	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	assert.False(t, testClient(t, closed.URL, "secret").Detected(t.Context()))
}

func TestUnavailable(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	c := testClient(t, closed.URL, "secret")
	_, err := c.character(t.Context())
	require.ErrorIs(t, err, ErrUnavailable)

	require.NoError(t, os.Remove(c.tokenFile))
	_, err = c.character(t.Context())
	require.ErrorIs(t, err, ErrUnavailable, "the server was never turned on")
}

func TestBadReplies(t *testing.T) {
	c, f := newFake(t, hitStats, nil)
	f.tools["get_character"] = "not json"
	_, err := c.character(t.Context())
	require.ErrorContains(t, err, "unexpected reply")

	require.NoError(t, os.WriteFile(c.tokenFile, []byte("wrong"), 0o600))
	_, err = c.character(t.Context())
	require.ErrorContains(t, err, "401")
	assert.NotContains(t, err.Error(), "wrong")
}

func TestCompareFailsWhenPobReduxDoes(t *testing.T) {
	for _, tool := range []string{"get_character", "get_items", "get_stats", "tools/list", "preview_item Boots"} {
		t.Run(tool, func(t *testing.T) {
			c, f := newFake(t, averageStats, map[string]string{"Boots": previewReply("Boots", `{}`)})
			_, err := c.Compare(t.Context(), core.ClassBoots.Class(), "boots")
			require.NoError(t, err)
			f.tools[tool] = "not json"
			_, err = c.Compare(t.Context(), core.ClassBoots.Class(), "boots")
			require.ErrorContains(t, err, "unexpected reply")
		})
	}
}

func TestUnexpectedAnswers(t *testing.T) {
	c, f := newFake(t, hitStats, nil)
	f.tools["get_character"] = structured(`{"level":"high"}`)
	_, err := c.character(t.Context())
	require.ErrorContains(t, err, "unexpected reply")

	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("data: "))
	}))
	t.Cleanup(cut.Close)
	_, err = testClient(t, cut.URL, "secret").character(t.Context())
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)

	c.tokenFile = t.TempDir()
	_, err = c.character(t.Context())
	require.ErrorContains(t, err, "read the PoB Redux token")
	require.NotErrorIs(t, err, ErrUnavailable)
}

func TestTheTokenIsNotSentToARedirect(t *testing.T) {
	var reached bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	t.Cleanup(other.Close)
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	t.Cleanup(srv.Close)
	_, err := testClient(t, srv.URL, "secret").character(t.Context())
	require.Error(t, err)
	assert.False(t, reached)
}
