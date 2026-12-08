package finlight

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// SearchParams are the parameters of Articles.Search and Articles.SearchAll.
// The SDK sends only what is set: an empty string, a nil slice and a nil
// pointer mean "not set", and no default is ever added. Pointers mark the
// parameters where false or 0 is a real value. Vocabulary values are not
// checked locally; the server answers unknown values with a 400.
type SearchParams struct {
	Query          string
	Sources        []string
	OptInSources   []string
	ExcludeSources []string
	// SourceTypes keeps articles whose source has one of these types;
	// ExcludeSourceTypes drops them. Both filter inside the source pool and
	// never add a source to it. Articles of unclassified sources (source.type
	// null) never match SourceTypes and are kept by ExcludeSourceTypes.
	SourceTypes        []SourceType
	ExcludeSourceTypes []SourceType
	// From and To are sent unchanged. Send UTC with milliseconds, e.g.
	// t.UTC().Format("2006-01-02T15:04:05.000Z"), or a date "2006-01-02".
	From             string
	To               string
	Languages        []string // must not be empty when set
	Tickers          []string
	Countries        []string
	Categories       []string
	HasContent       *bool
	Roles            []CompanyRole
	MinRelevance     *float64 // 0 to 1
	EventTypes       []EventType
	EventDirections  []EventDirection
	MinImportance    Importance
	Sectors          []string
	CompanyCountries []string
	Exchanges        []string
	OrderBy          OrderBy
	Order            SortOrder
	Limit            int // 1 to 100; 0 means not set (server default 20)
	Cursor           string
	Include          []IncludeBlock // at most 3 values
}

// filters returns the 19 shared filters of the search.
func (p SearchParams) filters() articleFilters {
	return articleFilters{
		Query: p.Query, Sources: p.Sources, OptInSources: p.OptInSources, ExcludeSources: p.ExcludeSources,
		SourceTypes: p.SourceTypes, ExcludeSourceTypes: p.ExcludeSourceTypes, Languages: p.Languages,
		Tickers: p.Tickers, Countries: p.Countries, Categories: p.Categories, HasContent: p.HasContent,
		Roles: p.Roles, MinRelevance: p.MinRelevance, Sectors: p.Sectors, CompanyCountries: p.CompanyCountries,
		Exchanges: p.Exchanges, EventTypes: p.EventTypes, EventDirections: p.EventDirections, MinImportance: p.MinImportance,
	}
}

// body builds the request body from the fixed key list. Slices are copied, so
// later changes by the caller do not reach the frozen body of SearchAll.
func (p SearchParams) body() (map[string]any, error) {
	if p.Limit < 0 || p.Limit > 100 {
		return nil, validationErr("limit", "limit must be an integer from 1 to 100, got %d", p.Limit)
	}
	if err := p.filters().check(); err != nil {
		return nil, err
	}
	if err := checkInclude(p.Include); err != nil {
		return nil, err
	}
	b := map[string]any{}
	p.filters().put(b)
	setStr(b, "from", p.From)
	setStr(b, "to", p.To)
	setStr(b, "orderBy", string(p.OrderBy))
	setStr(b, "order", string(p.Order))
	if p.Limit != 0 {
		b["limit"] = p.Limit
	}
	setStr(b, "cursor", p.Cursor)
	if len(p.Include) > 0 {
		b["include"] = toStrings(p.Include)
	}
	return b, nil
}

// articleFilters is the one filter set of the search, the enriched stream and
// (in part, see rawFilters) the raw stream, in the order of the contract kit.
// SearchParams and StreamParams spell the same fields flat, so that existing
// composite literals keep compiling; filters() copies them in here and this
// type is the only place that checks and writes them.
type articleFilters struct {
	Query              string
	Sources            []string
	OptInSources       []string
	ExcludeSources     []string
	SourceTypes        []SourceType
	ExcludeSourceTypes []SourceType
	Languages          []string
	Tickers            []string
	Countries          []string
	Categories         []string
	HasContent         *bool
	Roles              []CompanyRole
	MinRelevance       *float64
	Sectors            []string
	CompanyCountries   []string
	Exchanges          []string
	EventTypes         []EventType
	EventDirections    []EventDirection
	MinImportance      Importance
}

// rawFilters is the part of the filters a raw stream takes (it is delivered
// before tagging): the first six that need no enrichment.
type rawFilters struct {
	Query              string
	Sources            []string
	ExcludeSources     []string
	SourceTypes        []SourceType
	ExcludeSourceTypes []SourceType
	Languages          []string
}

func checkLanguages(languages []string) error {
	if languages != nil && len(languages) == 0 {
		return validationErr("languages", "languages must not be empty")
	}
	return nil
}

func checkMinRelevance(v *float64) error {
	// Written as !(0 <= v <= 1) so that NaN fails too.
	if v != nil && !(*v >= 0 && *v <= 1) {
		return validationErr("minRelevance", "minRelevance must be between 0 and 1")
	}
	return nil
}

func (f articleFilters) check() error {
	if err := checkLanguages(f.Languages); err != nil {
		return err
	}
	return checkMinRelevance(f.MinRelevance)
}

func (f rawFilters) check() error { return checkLanguages(f.Languages) }

// put writes the set filters. Unset is the zero value of a string, a nil slice
// or a nil pointer; false, 0 and an empty list are set and go out.
func (f articleFilters) put(m map[string]any) {
	setStr(m, "query", f.Query)
	setList(m, "sources", f.Sources)
	setList(m, "optInSources", f.OptInSources)
	setList(m, "excludeSources", f.ExcludeSources)
	setList(m, "sourceTypes", toStrings(f.SourceTypes))
	setList(m, "excludeSourceTypes", toStrings(f.ExcludeSourceTypes))
	setList(m, "languages", f.Languages)
	setList(m, "tickers", f.Tickers)
	setList(m, "countries", f.Countries)
	setList(m, "categories", f.Categories)
	setBool(m, "hasContent", f.HasContent)
	setList(m, "roles", toStrings(f.Roles))
	if f.MinRelevance != nil {
		m["minRelevance"] = *f.MinRelevance
	}
	setList(m, "sectors", f.Sectors)
	setList(m, "companyCountries", f.CompanyCountries)
	setList(m, "exchanges", f.Exchanges)
	setList(m, "eventTypes", toStrings(f.EventTypes))
	setList(m, "eventDirections", toStrings(f.EventDirections))
	setStr(m, "minImportance", string(f.MinImportance))
}

func (f rawFilters) put(m map[string]any) {
	setStr(m, "query", f.Query)
	setList(m, "sources", f.Sources)
	setList(m, "excludeSources", f.ExcludeSources)
	setList(m, "sourceTypes", toStrings(f.SourceTypes))
	setList(m, "excludeSourceTypes", toStrings(f.ExcludeSourceTypes))
	setList(m, "languages", f.Languages)
}

func toStrings[T ~string](v []T) []string {
	if v == nil {
		return nil
	}
	out := make([]string, len(v))
	for i, s := range v {
		out[i] = string(s)
	}
	return out
}

func checkInclude(include []IncludeBlock) error {
	if len(include) > 3 {
		return validationErr("include", "include takes at most 3 values, got %d", len(include))
	}
	return nil
}

// marshalBody writes a request body; an empty body is {} (never null or []).
// body() rejects every value JSON cannot hold, so an error here is a bug; it
// still comes back as a *ValidationError instead of a panic.
func marshalBody(b map[string]any) ([]byte, error) {
	data, err := json.Marshal(b)
	if err != nil {
		return nil, &ValidationError{Message: "cannot encode the request body: " + err.Error()}
	}
	return data, nil
}

// GetOptions are the options of Articles.Get and Articles.GetByLink.
type GetOptions struct {
	Include []IncludeBlock // at most 3 values
}

// SearchAllOptions are the options of Articles.SearchAll.
type SearchAllOptions struct {
	MaxPages int // 0 uses Config.MaxPages (default 10)
}

// CompanySearchParams are the parameters of Companies.Search.
type CompanySearchParams struct {
	Q   string // required, at most 200 characters
	MIC string // optional, at most 32 characters; narrows a Q lookup
}

func (p CompanySearchParams) validate() error {
	if strings.TrimSpace(p.Q) == "" {
		return validationErr("q", "q is required")
	}
	if utf8.RuneCountInString(p.Q) > 200 {
		return validationErr("q", "q has at most 200 characters")
	}
	if utf8.RuneCountInString(p.MIC) > 32 {
		return validationErr("mic", "mic has at most 32 characters")
	}
	return nil
}

// CompanyGetOptions are the options of Companies.Get.
type CompanyGetOptions struct {
	// IfNoneMatch is an ETag from an earlier response (CacheInfo().ETag), sent
	// as If-None-Match. When the server answers 304, Get returns (nil, nil):
	// not modified. The 304 costs 1 credit too.
	IfNoneMatch string
}

// StreamParams are the parameters of an enriched stream: the same filters as
// SearchParams, plus Include, IncludeUpdates and ClientNonce. The subscribe
// frame carries only what is set, plus payloadVersion 3 and a clientNonce.
// A nil slice, a nil pointer and an empty string mean "not set"; false, 0 and
// an empty list are set values and are sent as they are. Vocabulary values are
// not checked locally; the server ends the stream with a terminal
// VALIDATION_FAILED for an unknown value.
type StreamParams struct {
	Query          string
	Sources        []string
	ExcludeSources []string
	OptInSources   []string
	// SourceTypes and ExcludeSourceTypes filter by the type of the article's
	// source, as in SearchParams.
	SourceTypes        []SourceType
	ExcludeSourceTypes []SourceType
	Languages          []string // must not be empty when set; the server default is ["en"]
	Tickers            []string
	Countries          []string
	Categories         []string
	HasContent         *bool
	Roles              []CompanyRole
	MinRelevance       *float64 // 0 to 1
	Sectors            []string
	CompanyCountries   []string
	Exchanges          []string
	EventTypes         []EventType
	EventDirections    []EventDirection
	MinImportance      Importance
	IncludeUpdates     *bool // without it no article.updated is delivered
	Include            []IncludeBlock
	// ClientNonce is sent on every connection of the stream as it is. Empty
	// means not set: the SDK then sends its own nonce, new for each connection.
	ClientNonce string
}

// RawStreamParams are the parameters of a raw stream. Raw streams deliver the
// article skeleton before tagging: they take the six filters that need no
// enrichment and know no include.
type RawStreamParams struct {
	Query          string
	Sources        []string
	ExcludeSources []string
	// SourceTypes and ExcludeSourceTypes work as in StreamParams.
	SourceTypes        []SourceType
	ExcludeSourceTypes []SourceType
	Languages          []string // must not be empty when set
	IncludeUpdates     *bool
	// ClientNonce works as in StreamParams.
	ClientNonce string
}

func (p StreamParams) filters() articleFilters {
	return SearchParams{
		Query: p.Query, Sources: p.Sources, OptInSources: p.OptInSources, ExcludeSources: p.ExcludeSources,
		SourceTypes: p.SourceTypes, ExcludeSourceTypes: p.ExcludeSourceTypes, Languages: p.Languages,
		Tickers: p.Tickers, Countries: p.Countries, Categories: p.Categories, HasContent: p.HasContent,
		Roles: p.Roles, MinRelevance: p.MinRelevance, Sectors: p.Sectors, CompanyCountries: p.CompanyCountries,
		Exchanges: p.Exchanges, EventTypes: p.EventTypes, EventDirections: p.EventDirections, MinImportance: p.MinImportance,
	}.filters()
}

func (p StreamParams) subscribe() (map[string]any, error) {
	f := p.filters()
	if err := f.check(); err != nil {
		return nil, err
	}
	if err := checkInclude(p.Include); err != nil {
		return nil, err
	}
	m := map[string]any{}
	f.put(m)
	setBool(m, "includeUpdates", p.IncludeUpdates)
	if len(p.Include) > 0 {
		m["include"] = toStrings(p.Include)
	}
	setStr(m, "clientNonce", p.ClientNonce)
	return m, nil
}

func (p RawStreamParams) subscribe() (map[string]any, error) {
	f := rawFilters{
		Query: p.Query, Sources: p.Sources, ExcludeSources: p.ExcludeSources, SourceTypes: p.SourceTypes,
		ExcludeSourceTypes: p.ExcludeSourceTypes, Languages: p.Languages,
	}
	if err := f.check(); err != nil {
		return nil, err
	}
	m := map[string]any{}
	f.put(m)
	setBool(m, "includeUpdates", p.IncludeUpdates)
	setStr(m, "clientNonce", p.ClientNonce)
	return m, nil
}

func setStr(m map[string]any, k, v string) {
	if v != "" {
		m[k] = v
	}
}

func setList(m map[string]any, k string, v []string) {
	if v != nil {
		m[k] = append([]string{}, v...)
	}
}

func setBool(m map[string]any, k string, v *bool) {
	if v != nil {
		m[k] = *v
	}
}
