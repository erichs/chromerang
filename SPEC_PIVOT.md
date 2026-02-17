# SPEC_PIVOT.md

## Goal
Pivot Chromerang to a history-only, FTS-first indexer that avoids page content fetches, Chrome cache parsing, and browser extensions while still delivering fast local search over what Chrome has seen.

## Rationale
- Chrome HTTP cache does not reliably store top-level page HTML and is difficult to map to visited URLs.
- Network fetching introduces latency, privacy, and failure modes.
- A browser extension would solve content capture, but is out of scope.
- Chrome's History DB contains strong signals (URL, title, typed search terms, visit counts, recency).

## New Scope (In)
- Index only from Chrome History SQLite DB (read-only copy).
- Maintain a local SQLite index with FTS5 for search.
- Rank results with FTS + frecency (visit count + recency).
- Optional per-field weighting (title/url tokens/typed terms).

## Out of Scope (For This Pivot)
- Page body extraction from cache or HTTP.
- Vector embeddings and vector search.
- Chrome extension integration.

## Data Sources
- `History` SQLite DB (copied to temp to avoid locks).
- Tables:
  - `urls` (url, title, visit_count, last_visit_time)
  - `visits` (visit_time per url)
  - `keyword_search_terms` (typed queries)

## Local Index (Chromerang DB)
- `entries` table
  - `id`, `url`, `title`, `visit_count`, `last_visit_ts`, `first_visit_ts`, `last_index_ts`
- `fts_idx` virtual table (FTS5)
  - `title`
  - `url`
  - `url_tokens` (host + path + query tokens)
  - `typed_terms` (from `keyword_search_terms`)

## Indexing Pipeline
1. Copy Chrome History DB to a temp file.
2. Query visits after `last_sync_ts` and new typed search terms.
3. Upsert entries (url/title/visit_count/last_visit_ts/last_index_ts).
4. Compute `url_tokens` for each entry.
5. Populate FTS table with title, url, url_tokens, typed_terms.
6. Update `last_sync_ts` and `last_index_ts` per run.

## Search
- Primary: FTS5 query over `title`, `url_tokens`, `typed_terms`.
- Ranking: weighted FTS score + frecency (recency + visit count).
- Optional config weights to tune FTS fields and frecency.

## Configuration (Proposed)
- `history_only`: boolean to disable cache/network/vector components.
- `weight_title`, `weight_url`, `weight_typed_terms` for FTS field boosts.
- `weight_frecency` and `frecency_scale` for time/visit weighting.

## Observability
- `/stats` should report:
  - entry counts
  - last sync/index timestamps
  - indexing counters
  - (if history-only) typed-term counts

## Tradeoffs
- Pros: fast, local-only, no permissions or fetch errors.
- Cons: no page body search; depends on URL/title/typed queries.

## Success Criteria
- Searches reliably find previously visited pages by title or URL.
- Typed search queries are searchable and improve recall.
- Indexing runs without cache/network dependencies.
