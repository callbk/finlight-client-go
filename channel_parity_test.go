package finlight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Tests of the channel parity release: one filter set on search, stream and
// raw stream, frame metadata, and the dedupe on eventId. They use the wsMock
// and the kit article only, no network.

// The independent source of truth: the lists of contract.md 2.2 and 3.2,
// written out here and not derived from the SDK.
var (
	contractArticleFilters = []string{
		"query", "sources", "optInSources", "excludeSources", "sourceTypes", "excludeSourceTypes", "languages",
		"tickers", "countries", "categories", "hasContent", "roles", "minRelevance", "sectors", "companyCountries",
		"exchanges", "eventTypes", "eventDirections", "minImportance",
	}
	contractRawFilters = []string{"query", "sources", "excludeSources", "sourceTypes", "excludeSourceTypes", "languages"}
)

func fieldFor(t reflect.Type, wire string) (reflect.StructField, bool) {
	return t.FieldByNameFunc(func(n string) bool { return strings.EqualFold(n, wire) })
}

func fieldNames(v any) []string {
	rt := reflect.TypeOf(v)
	out := make([]string, rt.NumField())
	for i := range out {
		out[i] = rt.Field(i).Name
	}
	return out
}

// The three param types carry the same filters, with the same Go types.
func TestParamTypesShareTheFilterSet(t *testing.T) {
	if len(contractArticleFilters) != 19 || len(contractRawFilters) != 6 {
		t.Fatal("the contract lists changed")
	}
	search, stream, raw := reflect.TypeOf(SearchParams{}), reflect.TypeOf(StreamParams{}), reflect.TypeOf(RawStreamParams{})
	for _, k := range contractArticleFilters {
		sf, ok := fieldFor(search, k)
		if !ok {
			t.Errorf("SearchParams has no field for %q", k)
			continue
		}
		tf, ok := fieldFor(stream, k)
		if !ok {
			t.Errorf("StreamParams has no field for %q", k)
			continue
		}
		if sf.Name != tf.Name || sf.Type != tf.Type {
			t.Errorf("%q: SearchParams %s %v, StreamParams %s %v", k, sf.Name, sf.Type, tf.Name, tf.Type)
		}
	}
	for _, k := range contractRawFilters {
		rf, ok := fieldFor(raw, k)
		if !ok {
			t.Errorf("RawStreamParams has no field for %q", k)
			continue
		}
		sf, _ := fieldFor(search, k)
		if rf.Name != sf.Name || rf.Type != sf.Type {
			t.Errorf("%q: RawStreamParams %s %v, SearchParams %s %v", k, rf.Name, rf.Type, sf.Name, sf.Type)
		}
	}
	// Exactly the filters plus the channel keys, nothing more.
	wantStream := append(slices.Clone(contractArticleFilters), "include", "includeUpdates", "clientNonce")
	wantRaw := append(slices.Clone(contractRawFilters), "includeUpdates", "clientNonce")
	wantSearch := append(slices.Clone(contractArticleFilters), "from", "to", "orderBy", "order", "limit", "cursor", "include")
	for _, c := range []struct {
		v    any
		want []string
	}{{SearchParams{}, wantSearch}, {StreamParams{}, wantStream}, {RawStreamParams{}, wantRaw}} {
		var got []string
		for _, n := range fieldNames(c.v) {
			got = append(got, strings.ToLower(n))
		}
		var want []string
		for _, n := range c.want {
			want = append(want, strings.ToLower(n))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%T fields = %v, want %v", c.v, got, want)
		}
	}
}

// Raw has no enrichment filter and no include, and no param
// type has a v2 or REST-only name left. The key set is closed by the type, so
// the user gets a compile error instead of a silent drop.
func TestStreamParamsHaveNoRestOrV2Keys(t *testing.T) {
	enrichment := []string{"optInSources", "tickers", "countries", "categories", "hasContent", "roles", "minRelevance",
		"sectors", "companyCountries", "exchanges", "eventTypes", "eventDirections", "minImportance", "include"}
	raw := reflect.TypeOf(RawStreamParams{})
	for _, k := range enrichment {
		if _, ok := fieldFor(raw, k); ok {
			t.Errorf("RawStreamParams has a field for %q", k)
		}
	}
	old := []string{"language", "excludeEmptyContent", "source", "includeContent", "includeEntities", "includeEvents", "extended", "payloadVersion"}
	rest := []string{"from", "to", "orderBy", "order", "limit", "cursor"}
	for _, ty := range []reflect.Type{reflect.TypeOf(StreamParams{}), raw} {
		for _, k := range append(slices.Clone(old), rest...) {
			if _, ok := fieldFor(ty, k); ok {
				t.Errorf("%s has a field for %q", ty.Name(), k)
			}
		}
	}
	if _, ok := fieldFor(reflect.TypeOf(SearchParams{}), "language"); ok {
		t.Error("SearchParams has a language field")
	}
}

func boolPtr(b bool) *bool        { return &b }
func floatPtr(f float64) *float64 { return &f }

func subscribeOf(t *testing.T, p interface {
	subscribe() (map[string]any, error)
}) map[string]any {
	t.Helper()
	m, err := p.subscribe()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// False, 0 and empty lists go on the wire as set; unset
// filters are absent. The comparison is exact.
func TestSubscribeSendsExactlyWhatIsSet(t *testing.T) {
	t.Run("enriched, set to false/0/empty", func(t *testing.T) {
		got := subscribeOf(t, StreamParams{
			Query: "Tesla", HasContent: boolPtr(false), Tickers: []string{}, Sources: []string{}, Roles: []CompanyRole{},
			MinRelevance: floatPtr(0), Languages: []string{"en"}, ClientNonce: "c-mine",
		})
		want := map[string]any{
			"query": "Tesla", "hasContent": false, "tickers": []string{}, "sources": []string{}, "roles": []string{},
			"minRelevance": 0.0, "languages": []string{"en"}, "clientNonce": "c-mine",
		}
		assertFrameJSON(t, got, want)
	})
	t.Run("raw, empty lists", func(t *testing.T) {
		got := subscribeOf(t, RawStreamParams{Sources: []string{}, ExcludeSourceTypes: []SourceType{}})
		assertFrameJSON(t, got, map[string]any{"sources": []string{}, "excludeSourceTypes": []string{}})
	})
	t.Run("nothing set", func(t *testing.T) {
		assertFrameJSON(t, subscribeOf(t, StreamParams{}), map[string]any{})
		assertFrameJSON(t, subscribeOf(t, RawStreamParams{}), map[string]any{})
	})
	t.Run("all 19 filters reach the enriched frame", func(t *testing.T) {
		got := subscribeOf(t, StreamParams{
			Query: "q", Sources: []string{"a"}, OptInSources: []string{"b"}, ExcludeSources: []string{"c"},
			SourceTypes: []SourceType{"blog"}, ExcludeSourceTypes: []SourceType{"newswire"}, Languages: []string{"en", "de"},
			Tickers: []string{"X"}, Countries: []string{"US"}, Categories: []string{"markets"}, HasContent: boolPtr(true),
			Roles: []CompanyRole{"acquirer"}, MinRelevance: floatPtr(0.5), Sectors: []string{"Tech"}, CompanyCountries: []string{"DE"},
			Exchanges: []string{"XNAS"}, EventTypes: []EventType{"mna"}, EventDirections: []EventDirection{"positive"},
			MinImportance: "high", Include: []IncludeBlock{"companies"}, IncludeUpdates: boolPtr(true),
		})
		for _, k := range contractArticleFilters {
			if _, ok := got[k]; !ok {
				t.Errorf("filter %q did not reach the frame", k)
			}
		}
		if got["include"] == nil || got["includeUpdates"] != true {
			t.Errorf("channel keys missing: %v", got)
		}
	})
	t.Run("all 6 filters reach the raw frame", func(t *testing.T) {
		got := subscribeOf(t, RawStreamParams{
			Query: "q", Sources: []string{"a"}, ExcludeSources: []string{"c"}, SourceTypes: []SourceType{"blog"},
			ExcludeSourceTypes: []SourceType{"newswire"}, Languages: []string{"en"},
		})
		keys := make([]string, 0, len(got))
		for k := range got {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		want := slices.Clone(contractRawFilters)
		slices.Sort(want)
		if !slices.Equal(keys, want) {
			t.Errorf("raw frame keys = %v, want %v", keys, want)
		}
	})
}

func assertFrameJSON(t *testing.T, got map[string]any, want map[string]any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if !jsonEqual(t, g, w) {
		t.Errorf("frame = %s, want %s", g, w)
	}
}

// Local value checks the search already makes, mirrored on stream and raw.
func TestStreamParamsLocalValueChecks(t *testing.T) {
	check := func(t *testing.T, err error, param string) {
		t.Helper()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Param != param {
			t.Errorf("err = %v, want a *ValidationError for %s", err, param)
		}
	}
	c := newTestClient(t, Config{WSSURL: "ws://127.0.0.1:1"})
	for _, raw := range []bool{false, true} {
		var err error
		if raw {
			_, err = c.RawStream(t.Context(), RawStreamParams{Languages: []string{}}, nil)
		} else {
			_, err = c.Stream(t.Context(), StreamParams{Languages: []string{}}, nil)
		}
		check(t, err, "languages")
	}
	for _, bad := range []float64{-0.1, 1.1, math.NaN()} {
		_, err := c.Stream(t.Context(), StreamParams{MinRelevance: floatPtr(bad)}, nil)
		check(t, err, "minRelevance")
	}
	if _, err := c.Stream(t.Context(), StreamParams{MinRelevance: floatPtr(1), Languages: []string{"en"}}, nil); err != nil {
		t.Errorf("minRelevance 1 must pass: %v", err)
	}
	if _, err := c.Stream(t.Context(), StreamParams{Include: []IncludeBlock{"a", "b", "c", "d"}}, nil); err == nil {
		t.Error("more than 3 include values must fail")
	}
}

// ---- helpers for the stream tests ----

func kitArticleFrame(t testing.TB) map[string]any {
	t.Helper()
	steps := loadFixture(t, "ws-sessions/created-then-updated.json")["steps"].([]any)
	return obj(obj(steps[4])["frame"])
}

// frameOf is a copy of the kit article frame with its own event and eventId
// (eventID "" leaves the key out).
func frameOf(base map[string]any, event, eventID string) map[string]any {
	f := map[string]any{}
	for k, v := range base {
		f[k] = v
	}
	f["event"] = event
	if eventID == "" {
		delete(f, "eventId")
	} else {
		f["eventId"] = eventID
	}
	return f
}

type collector struct {
	mu       sync.Mutex
	items    []StreamEvent
	terminal error
}

func (c *collector) n() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

func (c *collector) eventIDs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, it := range c.items {
		if it.EventID != nil {
			out = append(out, *it.EventID)
		}
	}
	return out
}

func collect(s *Stream) *collector {
	c := &collector{}
	go func() {
		for ev, err := range s.Events() {
			c.mu.Lock()
			if err != nil {
				c.terminal = err
			} else {
				c.items = append(c.items, ev)
			}
			c.mu.Unlock()
		}
	}()
	return c
}

// liveClient is a client for the wsMock with the system clock and fast backoff.
func liveClient(t *testing.T, ws *wsMock, cfg Config) *Client {
	cfg.WSSURL = ws.URL()
	cfg.Clock = systemClock{}
	cfg.ReconnectBaseDelay = time.Millisecond
	cfg.ReconnectMaxDelay = 2 * time.Millisecond
	return newTestClient(t, cfg)
}

type duplicateLog struct {
	mu  sync.Mutex
	ids []string
}

func (d *duplicateLog) add(id string) {
	d.mu.Lock()
	d.ids = append(d.ids, id)
	d.mu.Unlock()
}

func (d *duplicateLog) get() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.ids)
}

// openStream opens an enriched or raw stream with a duplicate log; the stream
// is closed when the test ends.
func openStream(t *testing.T, c *Client, raw bool) (*Stream, *collector, *duplicateLog) {
	t.Helper()
	var (
		s   *Stream
		err error
	)
	if raw {
		s, err = c.RawStream(t.Context(), RawStreamParams{}, nil)
	} else {
		s, err = c.Stream(t.Context(), StreamParams{}, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	dups := &duplicateLog{}
	s.hooks.onDuplicate = dups.add
	col := collect(s)
	t.Cleanup(func() { _ = s.Close() })
	return s, col, dups
}

// The cache survives a reconnect. A frame seen before the
// reconnect is dropped as a replay; the next eventId of the same article passes.
func TestDedupeSurvivesReconnect(t *testing.T) {
	for _, raw := range []bool{false, true} {
		t.Run(fmt.Sprintf("raw=%v", raw), func(t *testing.T) {
			ws := newWSMock(t)
			c := liveClient(t, ws, Config{})
			_, col, dups := openStream(t, c, raw)
			base := kitArticleFrame(t)
			d1 := ws.nextDial(t, "dial")
			d1.conn.nextNonPing(t, "subscribe")
			d1.conn.send(t, frameOf(base, "article.created", "evt_1"))
			waitFor(t, "first item", func() bool { return col.n() == 1 })
			d1.conn.close()
			d2 := ws.nextDial(t, "redial")
			d2.conn.nextNonPing(t, "re-subscribe")
			d2.conn.send(t, frameOf(base, "article.created", "evt_1"))
			waitFor(t, "the dropped replay", func() bool { return len(dups.get()) == 1 })
			d2.conn.send(t, frameOf(base, "article.updated", "evt_2"))
			waitFor(t, "the update", func() bool { return col.n() == 2 })
			if got := col.eventIDs(); !slices.Equal(got, []string{"evt_1", "evt_2"}) {
				t.Errorf("delivered = %v", got)
			}
			if got := dups.get(); !slices.Equal(got, []string{"evt_1"}) {
				t.Errorf("dropped = %v", got)
			}
			col.mu.Lock()
			kinds := []StreamEventKind{col.items[0].Kind, col.items[1].Kind}
			col.mu.Unlock()
			if kinds[0] != StreamEventKindCreated || kinds[1] != StreamEventKindUpdated {
				t.Errorf("kinds = %v", kinds)
			}
		})
	}
}

// Two streams of one client never share a cache.
func TestParallelStreamsDoNotShareTheCache(t *testing.T) {
	ws := newWSMock(t)
	c := liveClient(t, ws, Config{})
	s1, err := c.Stream(t.Context(), StreamParams{Include: []IncludeBlock{"companies"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := c.Stream(t.Context(), StreamParams{Include: []IncludeBlock{"events"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s1.Close()
	defer s2.Close()
	col1, col2 := collect(s1), collect(s2)
	// Both dial: tell them apart by the include in their subscribe frame.
	conns := map[string]*serverConn{}
	for i := 0; i < 2; i++ {
		d := ws.nextDial(t, "dial")
		sub := d.conn.nextNonPing(t, "subscribe")
		inc := sub["include"].([]any)
		conns[inc[0].(string)] = d.conn
	}
	base := frameOf(kitArticleFrame(t), "article.created", "evt_same")
	conns["companies"].send(t, base)
	conns["events"].send(t, base)
	waitFor(t, "one item on each stream", func() bool { return col1.n() == 1 && col2.n() == 1 })
}

// The cache holds DedupeCacheSize ids, oldest out first.
func TestDedupeCacheIsBounded(t *testing.T) {
	if DedupeCacheSize != 10000 {
		t.Fatalf("DedupeCacheSize = %d", DedupeCacheSize)
	}
	if got := mustClientConfig(t, Config{}).DedupeCacheSize; got != DedupeCacheSize {
		t.Fatalf("default cache size = %d", got)
	}
	ws := newWSMock(t)
	c := liveClient(t, ws, Config{})
	_, col, dups := openStream(t, c, false)
	d := ws.nextDial(t, "dial")
	d.conn.nextNonPing(t, "subscribe")
	base := kitArticleFrame(t)
	id := func(i int) string { return fmt.Sprintf("evt_%d", i) }
	for i := 1; i <= DedupeCacheSize+1; i++ {
		d.conn.send(t, frameOf(base, "article.created", id(i)))
	}
	waitFor(t, "all frames delivered", func() bool { return col.n() == DedupeCacheSize+1 })
	d.conn.send(t, frameOf(base, "article.created", id(2)))                 // still known
	d.conn.send(t, frameOf(base, "article.created", id(DedupeCacheSize+1))) // still known
	d.conn.send(t, frameOf(base, "article.created", id(1)))                 // pushed out, delivered again
	waitFor(t, "the last frame", func() bool { return col.n() == DedupeCacheSize+2 })
	if got := dups.get(); !slices.Equal(got, []string{id(2), id(DedupeCacheSize + 1)}) {
		t.Errorf("dropped = %v", got)
	}
	if ids := col.eventIDs(); ids[len(ids)-1] != "evt_1" {
		t.Errorf("last delivered = %s, want evt_1", ids[len(ids)-1])
	}
}

func mustClientConfig(t *testing.T, cfg Config) Config {
	t.Helper()
	cfg.APIKey = kitAPIKey
	out, err := cfg.withDefaults()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// recordingLogger returns a logger that collects the warnings.
func recordingLogger() (*slog.Logger, func() []string) {
	var mu sync.Mutex
	var warns []string
	h := &recHandler{add: func(m string) { mu.Lock(); warns = append(warns, m); mu.Unlock() }}
	return slog.New(h), func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(warns) }
}

type recHandler struct{ add func(string) }

func (h *recHandler) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelWarn }
func (h *recHandler) Handle(_ context.Context, r slog.Record) error {
	line := r.Message
	r.Attrs(func(a slog.Attr) bool {
		line += " " + a.String()
		return true
	})
	h.add(line)
	return nil
}
func (h *recHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recHandler) WithGroup(string) slog.Handler      { return h }

func TestDedupeCacheSizeConfig(t *testing.T) {
	t.Run("above the cap: capped, one warning", func(t *testing.T) {
		log, warns := recordingLogger()
		cfg := mustClientConfig(t, Config{DedupeCacheSize: 50000, Logger: log})
		if cfg.DedupeCacheSize != DedupeCacheSize {
			t.Errorf("size = %d", cfg.DedupeCacheSize)
		}
		w := warns()
		want := "finlight: DedupeCacheSize is above the maximum; capped dedupeCacheSize=50000 max=10000"
		if len(w) != 1 || w[0] != want {
			t.Errorf("warnings = %q", w)
		}
	})
	t.Run("at the cap, below it and off: no warning", func(t *testing.T) {
		for _, n := range []int{10000, 500, -1} {
			log, warns := recordingLogger()
			cfg := mustClientConfig(t, Config{DedupeCacheSize: n, Logger: log})
			if w := warns(); len(w) != 0 {
				t.Errorf("size %d warned: %q", n, w)
			}
			if n == 500 && cfg.DedupeCacheSize != 500 {
				t.Errorf("size = %d", cfg.DedupeCacheSize)
			}
		}
	})
	t.Run("a smaller cache forgets earlier", func(t *testing.T) {
		c := newEventIDCache(3)
		for _, id := range []string{"a", "b", "c"} {
			if !c.add(id) {
				t.Fatalf("%s is new", id)
			}
		}
		if c.add("a") { // a hit does not refresh the position: FIFO, not LRU
			t.Error("a is a duplicate")
		}
		if !c.add("d") { // pushes out a
			t.Error("d is new")
		}
		if !c.add("a") {
			t.Error("a was pushed out and is new again")
		}
		if c.len() != 3 {
			t.Errorf("len = %d", c.len())
		}
	})
	t.Run("off: every frame is delivered", func(t *testing.T) {
		ws := newWSMock(t)
		c := liveClient(t, ws, Config{DedupeCacheSize: -1})
		_, col, dups := openStream(t, c, false)
		d := ws.nextDial(t, "dial")
		d.conn.nextNonPing(t, "subscribe")
		f := frameOf(kitArticleFrame(t), "article.created", "evt_1")
		d.conn.send(t, f)
		d.conn.send(t, f)
		waitFor(t, "both frames", func() bool { return col.n() == 2 })
		if len(dups.get()) != 0 {
			t.Errorf("dropped = %v", dups.get())
		}
	})
	t.Run("the cache is safe for concurrent use", func(t *testing.T) {
		c := newEventIDCache(100)
		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < 500; i++ {
					c.add(fmt.Sprintf("evt_%d", i))
					_ = c.len()
				}
			}()
		}
		wg.Wait()
		if c.len() != 100 {
			t.Errorf("len = %d", c.len())
		}
	})
}

// A frame without eventId is delivered without dedupe; a broken article takes
// no id.
func TestFrameWithoutEventIDIsDelivered(t *testing.T) {
	ws := newWSMock(t)
	c := liveClient(t, ws, Config{})
	_, col, dups := openStream(t, c, false)
	d := ws.nextDial(t, "dial")
	d.conn.nextNonPing(t, "subscribe")
	f := frameOf(kitArticleFrame(t), "article.created", "")
	delete(f, "occurredAt")
	d.conn.send(t, f)
	d.conn.send(t, f)
	waitFor(t, "both frames", func() bool { return col.n() == 2 })
	if len(dups.get()) != 0 {
		t.Errorf("dropped = %v", dups.get())
	}
	col.mu.Lock()
	it := col.items[0]
	col.mu.Unlock()
	if it.EventID != nil || it.OccurredAt != nil || it.PayloadVersion == nil || *it.PayloadVersion != 3 || it.ChangedFields != nil {
		t.Errorf("metadata of a bare frame = %+v", it)
	}
	// The broken article (no id) is reported and takes no eventId.
	broken := frameOf(kitArticleFrame(t), "article.created", "evt_broken")
	broken["data"] = "not an article"
	d.conn.send(t, broken)
	d.conn.send(t, frameOf(kitArticleFrame(t), "article.created", "evt_broken"))
	waitFor(t, "the good frame with the same eventId", func() bool { return col.n() == 3 })
}

// Frame metadata reaches the item, additively.
func TestFrameMetadataOnTheItem(t *testing.T) {
	ws := newWSMock(t)
	c := liveClient(t, ws, Config{})
	_, col, _ := openStream(t, c, false)
	d := ws.nextDial(t, "dial")
	d.conn.nextNonPing(t, "subscribe")
	f := frameOf(kitArticleFrame(t), "article.updated", "evt_meta")
	f["occurredAt"] = "2026-11-23T21:03:59.000Z"
	f["changedFields"] = []string{"title", "summary"}
	d.conn.send(t, f)
	waitFor(t, "item", func() bool { return col.n() == 1 })
	col.mu.Lock()
	it := col.items[0]
	col.mu.Unlock()
	if it.EventID == nil || *it.EventID != "evt_meta" || it.OccurredAt == nil || *it.OccurredAt != "2026-11-23T21:03:59.000Z" ||
		it.PayloadVersion == nil || *it.PayloadVersion != 3 || !slices.Equal(it.ChangedFields, []string{"title", "summary"}) {
		t.Errorf("metadata = %+v", it)
	}
	if it.Kind != StreamEventKindUpdated || it.Data == nil || it.Data.ID == "" {
		t.Errorf("kind, data = %v, %+v", it.Kind, it.Data)
	}
	// Wrong types are fail-soft: the metadata is missing, the article arrives.
	g := frameOf(kitArticleFrame(t), "article.updated", "evt_x")
	g["eventId"], g["occurredAt"], g["changedFields"], g["payloadVersion"] = 5, true, "title", "3"
	d.conn.send(t, g)
	waitFor(t, "second item", func() bool { return col.n() == 2 })
	col.mu.Lock()
	it = col.items[1]
	col.mu.Unlock()
	if it.EventID != nil || it.OccurredAt != nil || it.PayloadVersion != nil || it.ChangedFields != nil {
		t.Errorf("metadata of wrong types = %+v", it)
	}
}

// clientNonce: a nonce set by the caller goes out on every connection; without
// one the SDK sets its own per connection.
func TestClientNonce(t *testing.T) {
	nonceOf := func(sub map[string]any) string { n, _ := sub["clientNonce"].(string); return n }
	for _, raw := range []bool{false, true} {
		t.Run(fmt.Sprintf("raw=%v set", raw), func(t *testing.T) {
			ws := newWSMock(t)
			c := liveClient(t, ws, Config{})
			var s *Stream
			var err error
			if raw {
				s, err = c.RawStream(t.Context(), RawStreamParams{ClientNonce: "c-mine"}, nil)
			} else {
				s, err = c.Stream(t.Context(), StreamParams{ClientNonce: "c-mine"}, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			collect(s)
			d1 := ws.nextDial(t, "dial")
			first := d1.conn.nextNonPing(t, "subscribe")
			d1.conn.close()
			d2 := ws.nextDial(t, "redial")
			second := d2.conn.nextNonPing(t, "re-subscribe")
			if nonceOf(first) != "c-mine" || nonceOf(second) != "c-mine" {
				t.Errorf("nonces = %q, %q", nonceOf(first), nonceOf(second))
			}
		})
	}
	t.Run("unset: one per connection", func(t *testing.T) {
		ws := newWSMock(t)
		c := liveClient(t, ws, Config{})
		s, _ := c.Stream(t.Context(), StreamParams{}, nil)
		defer s.Close()
		collect(s)
		d1 := ws.nextDial(t, "dial")
		first := d1.conn.nextNonPing(t, "subscribe")
		d1.conn.close()
		second := ws.nextDial(t, "redial").conn.nextNonPing(t, "re-subscribe")
		a, b := nonceOf(first), nonceOf(second)
		if !strings.HasPrefix(a, "c-") || !strings.HasPrefix(b, "c-") || a == b {
			t.Errorf("nonces = %q, %q", a, b)
		}
	})
	t.Run("an empty ClientNonce is not set", func(t *testing.T) {
		if _, ok := subscribeOf(t, StreamParams{})["clientNonce"]; ok {
			t.Error("clientNonce in the params of an unset field")
		}
	})
}

// A stream VALIDATION_FAILED detail without issue falls back to its constraints.
func TestFieldIssueFallsBackToConstraints(t *testing.T) {
	got := parseFieldIssues(json.RawMessage(`[{"field":"includeContent","constraints":{"v3":"use include with payloadVersion 3"}},` +
		`{"field":"x","issue":"own text","constraints":{"x":"other"}}]`))
	if len(got) != 2 || got[0].Issue != "use include with payloadVersion 3" || got[1].Issue != "own text" {
		t.Errorf("issues = %+v", got)
	}
	got = parseFieldIssues(json.RawMessage(`[{"field":"f","constraints":{"b":"two","a":"one"}}]`))
	if got[0].Issue != "one, two" {
		t.Errorf("joined = %q", got[0].Issue)
	}
}
