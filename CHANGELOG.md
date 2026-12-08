# Changelog

## v2.1.0 (unreleased)

The stream takes the same filters as search. Only the renamed stream filters break; everything else is
additive. The module path stays `github.com/callbk/finlight-client-go/v2`.

Contract kit: 3.1.0-rc.2.

### Breaking

- `StreamParams` and `RawStreamParams`: `Language` (one string) is now `Languages` (a `[]string`; `["en"]`
  by default on the server, several languages are delivered live).
- `StreamParams` only: `ExcludeEmptyContent` is now `HasContent`. `RawStreamParams` never had
  `ExcludeEmptyContent` and takes no `HasContent` (raw is delivered before tagging).
- Why a minor release: since the server update for this release, the v3 stream rejects the old names with
  `VALIDATION_FAILED` (no aliases), so code with the old names fails at runtime on any SDK version. In Go
  the old names now fail at compile time instead, and the fix is the rename.

### Added

- `StreamParams` takes the same 19 filters as `SearchParams`: `Languages`, `HasContent`, `Roles`,
  `MinRelevance`, `Sectors`, `CompanyCountries`, `Exchanges`, `EventTypes`, `EventDirections` and
  `MinImportance` are new on the stream. `RawStreamParams` takes the six that need no enrichment (`Query`,
  `Sources`, `ExcludeSources`, `SourceTypes`, `ExcludeSourceTypes`, `Languages`). One internal filter type
  checks and writes them for the search and both streams.
- `StreamParams.ClientNonce` and `RawStreamParams.ClientNonce`: set, the value goes out on every connection
  of the stream; unset, the SDK sends its own per connection as before.
- Frame metadata on `StreamEvent`: `EventID`, `OccurredAt`, `PayloadVersion` and `ChangedFields` (each nil
  when the frame does not have it).
- `finlight.DedupeCacheSize` (10000), the number of `eventId`s a stream remembers.

### Changed

- Duplicate frames are dropped by `eventId` (it was a hash of event, article id and data): one cache per
  stream, kept across reconnects and rotations, never shared between streams, oldest out first. A frame
  without an `eventId` is delivered without dedupe. A dropped duplicate is logged at debug level
  (`duplicate delivery dropped`, with `event` and `eventId`).
- `Config.DedupeCacheSize` defaults to 10000 (was 1000) and is capped at 10000 with one warning in the log.
  A negative value turns the dedupe off (0 still means the default, as for every `Config` field).
- `Languages: []string{}` and a `MinRelevance` outside 0 to 1 are rejected locally on `Stream` and
  `RawStream` too, as `Articles.Search` already did.
- The `Issue` of a `FieldIssue`, from a stream `connection.error` or a REST problem, is the `issue` of the
  server detail; a detail with constraints only falls back to the constraint texts joined with `, `.

## v2.0.0 (2026-11-29)

**Breaking release.** The module path is now `github.com/callbk/finlight-client-go/v2`, and v2.0.0
speaks only the finlight API v3 (REST `/v3`, WebSocket `payloadVersion` 3, v3 webhooks). Code written for
v1 does not compile unchanged. To stay on v1 (API v2), keep importing `github.com/callbk/finlight-client-go`.
Migration guide: https://docs.finlight.me/migration/v2-to-v3

Contract kit: 3.0.0-rc.6.

### Removed

- Everything from API v1 and v2: `finlight.New`, `ArticleService.FetchArticles`, `GetArticlesParams`,
  the WebSocket and raw WebSocket clients, `WebSocketOptions`, the v2 models, `FlexTime`, `FlexFloat`,
  the old webhook helpers, and the special handling of the old close codes and admin kicks.
- Go 1.23.
- Since contract 3.0.0-rc.6 the SDK keeps no cache of company records: `Config.CompanyCacheSize` and
  `CacheInfo.NotModified` are gone (both were only on the v3 pre-release branch). `Companies.Get` sends
  `If-None-Match` only with your own `CompanyGetOptions.IfNoneMatch`.

### Added

- `finlight.NewClient(finlight.Config)` with `Articles.Search`, `Articles.SearchAll` (`SearchAllResult`
  with `All()` and `Pages()` as `iter.Seq2`, `NextCursor`, `Truncated`, `PagesFetched`), `Articles.Get`,
  `Articles.GetByLink`, `Companies.Search`, `Companies.GetMany`, `Companies.Get` (`CacheInfo()` with
  `ETag` and `CacheControl`, your own `IfNoneMatch` with 304 as `(nil, nil)`; the SDK keeps no cache)
  and `Sources.List`. Lists carry `Skipped` (`SkippedEntry`) for entries that could not be read. Each lookup costs 1 credit, like an article
  request (`Companies.GetMany` one per request); a 304 and error answers cost 1 credit too. To save
  credits, keep the records yourself and do not call again within `max-age`.
- Tolerant models: exact key matching, required keys only where the contract says so, `RawJSON()`,
  strict `...Time()` accessors, and `Field[T]` for the gated keys (absent, null, value) with
  `ContentPresent`, `SentimentPresent`, `CompaniesPresent` and `EventsPresent`.
- Open vocabularies as named string types with `<Type><Value>` constants (for example
  `finlight.CompanyRoleAcquirer`, `finlight.ReconnectReasonRotation`) and `...Values()` functions.
- Source types: `SearchParams.SourceTypes` and `SearchParams.ExcludeSourceTypes` (`[]finlight.SourceType`)
  filter a search by the type of the article's source; articles of unclassified sources never match
  `SourceTypes` and are kept by `ExcludeSourceTypes`. `StreamParams` and `RawStreamParams` take the same
  two fields and send them as `sourceTypes` and `excludeSourceTypes`; the SDK does not check the values
  locally, so an unknown one ends the stream with a terminal `*APIError` (`validation_failed`, field
  `sourceTypes`, `AllowedValues` set). `finlight.SourceType` has
  the constants `SourceTypeNewswire`, `SourceTypePressRelease`, `SourceTypeFinancialMedia`,
  `SourceTypeGeneralMedia`, `SourceTypeAggregator`, `SourceTypeBlog` and `SourceTypeGovernment`.
  `Article.Source.Type` and `Source.Type` are nil when the source is not classified.
- `client.Stream` and `client.RawStream` return a `*finlight.Stream`; `Events()` is an
  `iter.Seq2[StreamEvent, error]`. Ping and pong watchdog, rotation before the 2 hour limit, the same
  subscribe after every reconnect, a duplicate filter, a `Takeover` option, typed terminal errors and the
  hooks `OnAdmitted`, `OnReconnect`, `OnError` and `OnQuotaWait`. Hooks run in order on their own
  goroutine, so a slow hook never delays pongs, and a hook may call `Close`. The reconnect backoff grows
  until a connection delivers an article or a pong. The API key goes out as a lowercase `x-api-key`
  header.
- Rotation opens the new connection before it closes the old one. When that dial is refused or fails
  (for example at a connection limit of 1, which the old connection itself uses), the old connection is
  closed, its close reply awaited, and the stream dials again at once, without `OnError`. Only a refusal
  of that second dial is reported and waits. Refusals that end a stream still end it.
- When the monthly WebSocket quota is used up (dial 403 "quota exceeded" or `connection.preempted` with
  reason `quota_exceeded`), the stream tries again every hour until the quota allows it, logging a warning
  and calling `OnQuotaWait` each time. On by default; `DisableQuotaReconnect` ends the stream with the
  error instead; `QuotaReconnectInterval` sets the interval. A preempt with reason `connection_limit`
  stays terminal.
- Package `webhook`: `ConstructEvent`, `ConstructEventFromValues`, `VerifySignature`, `DefaultTolerance`
  (300 s), `WithTolerance`, `WithNow`. A correctly signed body that is not `payloadVersion` 3 returns
  `*webhook.WrongPayloadVersionError` (answer it with 2xx). Failures are `*webhook.VerificationError` with
  a `Reason`.
- Errors: `finlight.Error` with `Kind()`; `*APIError` (with `APIKind`, `LimitType`, `RetryAfter`),
  `*ValidationError`, `*NetworkError`, `*TimeoutError`, `*DecodeError`, `*PreemptedError`.
- Retries: up to 3 for 5xx, network errors and attempt timeouts; never for 400, 401, 403, 404 and a
  monthly 429. A monthly 429 fails at once, also inside `SearchAll`. A burst 429 waits exactly
  `Retry-After` (10 s without it) and retries once; on by default, `RetryOnBurst: BurstRetryOff` turns it
  off. One `X-Request-Id` per call, kept on retries. net/http does not replay a GET on its own, and
  redirects are not followed (a 3xx is an `*APIError`), so the key never reaches another host.
- `User-Agent: finlight-client-go/2.0.0` and `x-client-version: 2.0.0` on every request and handshake;
  `finlight.Version` is the single source.
- Conformance suite: every case of the shared API v3 contract kit runs as a Go subtest (`CASES.md`), with
  a real HTTP server and an in-process WebSocket server; the kit is checked against its MANIFEST.
- Five examples under `examples/` (search, search-all, lookup, stream, webhook-endpoint), tested in CI.

### Requirements

- Go 1.24+, `github.com/coder/websocket` v1.8.13+.
