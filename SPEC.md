# Chromerang Specification

## Project Overview
Chromerang is a high-performance Go daemon that indexes Google Chrome history and page content to provide just-in-time local search. It uses a hybrid ranking model that combines FTS5, vector similarity (sqlite-vec), and frecency. The daemon monitors Chrome's History SQLite database, safely copies it to bypass locks, extracts and cleans page content, generates embeddings locally with an in-process ggml/llama.cpp runtime using a GGUF model file, and persists all results in a local SQLite index.

## Goals
- Fast local search over recent and relevant browsing history.
- Strong relevance via hybrid ranking (text + semantic + frecency).
- Privacy-first: no data leaves the machine.
- Efficient background indexing with resource caps.

## Non-Goals
- Remote sync or multi-device aggregation.
- Browser extension or remote crawler.

## Architecture
- **Daemon**: Long-running Go service that polls Chrome History and maintains the index.
- **Local SQLite Index**: Stores metadata, FTS5 content, and vector embeddings.
- **API**: Localhost REST API for search and maintenance calls.
- **CLI**: Thin client that calls the daemon API.

## Data Sources
Chromerang reads Google Chrome's History DB at:
- macOS: `~/Library/Application Support/Google/Chrome/Default/History`
- Linux: `~/.config/google-chrome/Default/History`
- Windows: `%LOCALAPPDATA%\Google\Chrome\User Data\Default\History`

The DB is copied to a temp file before querying to avoid lock contention:
- Copy History to `os.TempDir()` with a unique name.
- Open copy in read-only mode for querying.
- Clean up temp file after query.

Safe-copy query details to preserve in the new implementation:
- Use SQLite read-only connection: `file:<tmp>?mode=ro`.
- Query `urls` joined to `visits` for recent activity.
- Chrome timestamps are microseconds since 1601-01-01; convert to Unix by subtracting 11644473600 seconds.
- A practical recent-visit query:
```sql
SELECT
  urls.url,
  urls.title,
  datetime((visits.visit_time/1000000) - 11644473600, 'unixepoch', 'localtime') AS visited_local
FROM urls
JOIN visits ON urls.id = visits.url
WHERE
  visits.visit_time > (
    (strftime('%s','now','-10 minutes') + 11644473600) * 1000000
  )
ORDER BY visits.visit_time ASC;
```

## Chrome Cache Access (Simple Cache)
Chromerang can read HTML from Chrome's on-disk cache to avoid HTTP fetches.

- Cache root (Default profile):
  - macOS: `~/Library/Application Support/Google/Chrome/Default/Cache/Cache_Data`
  - Linux: `~/.config/google-chrome/Default/Cache/Cache_Data`
  - Windows: `%LOCALAPPDATA%\Google\Chrome\User Data\Default\Cache\Cache_Data`
- Format: Chromium "Simple Cache" (index file + data blocks in `data_#` files).
- Access approach:
  - Implement a Simple Cache reader compatible with Chromium's `net/disk_cache/simple` format.
  - Lookup by URL key, prefer `HTTP/1.1 200` cache entries, and return raw response body.
  - If cache read fails or misses, fall back to HTTP fetch (if enabled).
- If both cache and HTTP are disabled/unavailable, skip content extraction and index metadata only.

### Appendix: Simple Cache Reader Outline
Implementation outline for Chromium Simple Cache (net/disk_cache/simple):
1) Open the cache directory and read the index file.
2) For each entry, parse the key and validate it matches the requested URL.
3) For a match, resolve the backing data file(s) and stream(s).
4) Parse response headers to confirm a cacheable `200` response.
5) Return the response body bytes for extraction.

Notes:
- The Simple Cache format stores a key, metadata, and one or more data streams per entry.
- Prefer a minimal reader that supports read-only access and the stream containing the HTTP response body.

## Content Extraction Pipeline (Two-Stage)
1) **Extraction (go-readability)**
   - Input: raw HTML from cache when available; otherwise fetch via HTTP.
   - Output: main article body and title.
   - Purpose: strip navbars, ads, and unrelated sections.

2) **Sanitization (bluemonday)**
   - Input: readability HTML body.
   - Output: sanitized plain text for FTS5 and embeddings.
   - Policy: strict, remove all tags and scripts.

## Database Schema
SQLite database (e.g., `~/.chromerang/index.db`).

### entries
Stores page metadata, cached body text, and frecency inputs.

```sql
CREATE TABLE IF NOT EXISTS entries (
  id INTEGER PRIMARY KEY,
  url TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL,
  body TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  visit_count INTEGER NOT NULL DEFAULT 1,
  last_visit_ts INTEGER NOT NULL,
  first_visit_ts INTEGER NOT NULL,
  last_index_ts INTEGER NOT NULL,
  has_embedding INTEGER NOT NULL DEFAULT 0
);
```

### fts_idx (FTS5)
Stores searchable text.

```sql
CREATE VIRTUAL TABLE IF NOT EXISTS fts_idx USING fts5(
  title,
  body,
  content='entries',
  content_rowid='id',
  tokenize='unicode61'
);
```

Weights: title has higher weight than body during search.
Maintain FTS content via triggers or explicit `INSERT INTO fts_idx(rowid, title, body)` after `entries` updates.

### vec_idx (sqlite-vec)
Stores 384-dimensional embeddings aligned with `bge-small-en-v1.5`.

```sql
CREATE VIRTUAL TABLE IF NOT EXISTS vec_idx USING vec0(
  embedding float[384]
);
```

### state
Persists daemon sync cursor and other small state.

```sql
CREATE TABLE IF NOT EXISTS state (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
```

### Linking strategy
Use rowid alignment between `entries` and `fts_idx`, and a sparse `vec_idx`.
- `fts_idx` is content-backed to `entries` via `content_rowid='id'`.
- `vec_idx` rows are inserted only when embeddings exist; use `entries.has_embedding` to gate vector search.

## Indexing Flow
Pipeline: **Discovery -> Safe Copy -> Two-Stage Extraction -> Embedding -> Persistence**

1) **Discovery**
   - Poll Chrome History on a fixed interval (e.g., 10 minutes).
   - Query visits since last sync time (stored in `state` as `last_sync_ts`).
   - After successful indexing, update `last_sync_ts` to the newest visit time seen.

2) **Safe Copy**
   - Copy History DB to temp location.
   - Open temp DB read-only.

3) **Two-Stage Extraction**
   - Fetch HTML (prefer cache, fall back to HTTP).
   - If entry exists and `last_index_ts` is within `content_refresh_hours`, skip extraction and reuse stored `body`.
   - Run go-readability.
   - Sanitize with bluemonday to plain text.

4) **Embedding**
   - Generate 384-dim embedding via ggml/llama.cpp using a local GGUF file.
   - Default model: `bge-small-en-v1.5` quantized (Q4_K_M).
   - On failure, skip vector insert and keep `has_embedding=0` for that entry.

5) **Persistence**
   - Upsert into `entries` with `body` and `content_hash` (SHA-256 of sanitized body; use hash of empty string when body is unavailable).
   - If `content_hash` changed or a refresh interval elapsed, re-embed and replace `vec_idx`.
   - If `body` is empty, skip embedding and leave `has_embedding=0`.
   - Insert/update `fts_idx` by writing to `entries` (content-backed FTS).
   - Set `has_embedding=1` only when `vec_idx` insertion succeeds.
   - Update visit_count and last_visit_ts.

## Search & Ranking Algorithm
### Query Flow
1) Generate query embedding via ggml/llama.cpp.
2) Run FTS query against `fts_idx`.
3) Run vector search against `vec_idx` for entries where `has_embedding=1`.
4) Merge candidate sets by URL/rowid.
5) Compute final score and sort.

### Scoring Formula
```
Score = (W_fts * FTS_Norm) + (W_vec * Vec_Norm) + (W_frec * Frec_Norm)
```

Recommended defaults:
- `W_fts = 0.55`
- `W_vec = 0.30`
- `W_frec = 0.15`

### FTS Scoring
Use bm25() from FTS5:
```
FTS_Raw = bm25(fts_idx, 2.0, 1.0)
```
Title weighted higher than body.

### Score Normalization
Normalize each component to [0,1] before combining:

```
FTS_Norm = 1.0 / (1.0 + FTS_Raw)
Vec_Norm = clamp(1.0 - vec_distance_cosine(embedding, :query_vec), 0.0, 1.0)
Frec_Norm = 1.0 - exp(-Frecency / frecency_scale)
```

- `frecency_scale` default 2.0; tune to map typical frecency values into the 0-1 range.
- If `has_embedding=0`, set `Vec_Norm = 0` and skip vector search for that row.

### Vector Similarity
Use cosine similarity from sqlite-vec:
```
Vec_Raw = 1.0 - vec_distance_cosine(embedding, :query_vec)
```

### Frecency
Use logarithmic decay based on visit count and hours since last visit:
```
Frecency = log(1 + visit_count) / (1 + log(1 + hours_since_last_visit))
```

Normalize frecency into [0,1] before combining.

## Daemon Logic
### Background Loop
- Poll interval: configurable, default 10 minutes.
- On each tick:
  - Safe-copy Chrome History.
  - Fetch recent visit URLs and titles.
  - For each new/updated entry:
    - Extract content.
    - Sanitize text.
    - Generate embedding.
    - Persist to SQLite.

Safe-copy pseudocode (with state, content refresh, and embeddings):
```
src = chrome_history_path()
tmp = temp_path("History_copy_<nanos>")
copy_file(src, tmp)
db = open_sqlite("file:" + tmp + "?mode=ro")
last_sync_ts = state_get("last_sync_ts", 0)
rows = db.query(recent_visits_sql, last_sync_ts)
for row in rows:
  enqueue_index(row.url, row.title, row.visited_ts)
close(db)
delete(tmp)

while item = dequeue_index():
  entry = db_index.get_entry_by_url(item.url)
  if entry && entry.last_index_ts > now - content_refresh_hours:
    body = entry.body
    content_hash = entry.content_hash
  else:
    html = cache_read(item.url)
    if !html && enable_http_fetch:
      html = http_fetch(item.url)
    if html:
      body = sanitize(readability_extract(html))
      content_hash = sha256(body)
    else:
      body = ""
      content_hash = sha256("")

  upsert_entries(url, title, body, content_hash, item.visited_ts, now)
  update_fts_from_entries(entry_id, title, body)

  if body != "" && (content_hash changed || refresh_due):
    embedding = embed(body)
    if embedding:
      upsert_vec(entry_id, embedding)
      set_has_embedding(entry_id, 1)
    else:
      set_has_embedding(entry_id, 0)
  else if body == "":
    set_has_embedding(entry_id, 0)

state_set("last_sync_ts", max_visit_ts_seen)
```

### API Interface (REST)
- Transport: HTTP over localhost.
- Default bind: `127.0.0.1:17381` (configurable).
- Authentication: optional token header for local use; if configured, requests must include it.

Endpoints:
- `GET /health`
- `GET /search?q=...&limit=...&format=...`
- `POST /prune`

#### Authentication
- If a token is configured, clients must send `Authorization: Bearer <token>`.
- If no token is configured, the API is open to localhost only.

#### GET /health
Response (200):
```json
{
  "status": "ok",
  "version": "0.1.0",
  "index_size_bytes": 12345678,
  "entries": 42000,
  "last_index_ts": 1710000000
}
```

Schema:
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "HealthResponse",
  "type": "object",
  "required": ["status", "version", "index_size_bytes", "entries", "last_index_ts"],
  "properties": {
    "status": {"type": "string", "enum": ["ok"]},
    "version": {"type": "string"},
    "index_size_bytes": {"type": "integer", "minimum": 0},
    "entries": {"type": "integer", "minimum": 0},
    "last_index_ts": {"type": "integer", "minimum": 0}
  }
}
```

#### GET /search
Query params:
- `q` (required): search query.
- `limit` (optional): default 20, max 100.
- `format` (optional): `json` (default) or `human`.

Response (200, format=json):
```json
{
  "query": "distributed tracing",
  "results": [
    {
      "url": "https://example.com/article",
      "title": "Distributed Tracing in Practice",
      "snippet": "…cleaned excerpt…",
      "score": 0.842,
      "fts_score": 0.62,
      "vec_score": 0.71,
      "frecency": 0.44,
      "last_visit_ts": 1710000000
    }
  ]
}
```

Notes:
- `fts_score`, `vec_score`, and `frecency` are normalized to [0,1] before weighting.

Schema:
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "SearchResponse",
  "type": "object",
  "required": ["query", "results"],
  "properties": {
    "query": {"type": "string"},
    "results": {
      "type": "array",
      "items": {
        "type": "object",
        "required": ["url", "title", "snippet", "score", "fts_score", "vec_score", "frecency", "last_visit_ts"],
        "properties": {
          "url": {"type": "string"},
          "title": {"type": "string"},
          "snippet": {"type": "string"},
          "score": {"type": "number"},
          "fts_score": {"type": "number"},
          "vec_score": {"type": "number"},
          "frecency": {"type": "number"},
          "last_visit_ts": {"type": "integer", "minimum": 0}
        }
      }
    }
  }
}
```

Response (200, format=human):
Plain text with a brief header and one result per block (title, URL, snippet, score).

Snippet generation:
- Use `snippet(fts_idx, 1, '…', '…', 10)` against `fts_idx` for the `snippet` field.

Example (format=human):
```
Chromerang results for "distributed tracing" (1)

Distributed Tracing in Practice
https://example.com/article
…cleaned excerpt…
score=0.842 fts=0.62 vec=0.71 frec=0.44
```

Errors:
- 400 for missing/empty `q`.
- 429 if throttling triggers.
- 500 for internal errors.

Error payload (non-2xx):
```json
{
  "error": {
    "code": "invalid_request",
    "message": "missing query parameter: q",
    "details": {}
  }
}
```

Schema:
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "ErrorResponse",
  "type": "object",
  "required": ["error"],
  "properties": {
    "error": {
      "type": "object",
      "required": ["code", "message", "details"],
      "properties": {
        "code": {"type": "string"},
        "message": {"type": "string"},
        "details": {"type": "object"}
      }
    }
  }
}
```

Rate limit headers (429):
- `Retry-After: <seconds>`
- `X-RateLimit-Limit: <requests_per_minute>`
- `X-RateLimit-Remaining: <remaining>`

Rate limit defaults:
- 120 requests/minute, burst 20.
- Clients should apply exponential backoff with jitter, starting at 500 ms, respecting `Retry-After`.

#### POST /prune
Purpose:
- Enforce retention (age-out > 90d) and size caps (1 GB default).
- Remove low-frecency entries when exceeding max size.
- Compact FTS/vector tables to reclaim space.

Request body:
```json
{
  "max_age_days": 90,
  "max_index_bytes": 1073741824,
  "min_frecency": 0.05,
  "dry_run": false
}
```

Request schema:
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "PruneRequest",
  "type": "object",
  "properties": {
    "max_age_days": {"type": "integer", "minimum": 1},
    "max_index_bytes": {"type": "integer", "minimum": 1},
    "min_frecency": {"type": "number", "minimum": 0},
    "dry_run": {"type": "boolean"}
  }
}
```

Response (200):
```json
{
  "removed_entries": 1234,
  "reclaimed_bytes": 987654321,
  "ran_vacuum": true
}
```

Response schema:
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "PruneResponse",
  "type": "object",
  "required": ["removed_entries", "reclaimed_bytes", "ran_vacuum"],
  "properties": {
    "removed_entries": {"type": "integer", "minimum": 0},
    "reclaimed_bytes": {"type": "integer", "minimum": 0},
    "ran_vacuum": {"type": "boolean"}
  }
}
```

Error payloads use the same structure as `/search`.

## CLI Design
### chromerang search <query>
- Calls `GET /search` over localhost.
- Output:
  - `--json` for machine-readable responses (`format=json`).
  - Default: human-readable snippets with URL and title (`format=human`).

### chromerang prune
- Calls `POST /prune` to remove low-value entries.
- Flags:
  - `--max-age-days`
  - `--min-frecency`

### chromerang daemon (lifecycle)
- `chromerang daemon start` (default: background; `--foreground` optional)
- `chromerang daemon stop`
- `chromerang daemon status`
- `chromerang daemon restart`
- Store a pidfile at `~/.chromerang/daemon.pid` to coordinate lifecycle.

## Security & Performance
### Privacy
- All data remains local.
- No external API calls required for embedding.
- Optional HTTP fetching disabled by default.

### Resource Throttling
- CPU: limit concurrent extraction/embedding workers (default 3 fetches).
- Memory: cap in-memory batches.
- IO: rate-limit crawling and embedding phases.
- Network: per-domain token bucket (default 1 req/s, burst 2) for HTTP fetches.

## Retention & Storage Limits
- Default max index size: 1 GB.
- Age out entries older than 90 days unless pinned (optional future feature).

## Configuration
Config file location: `~/.chromerang/config.json` (optional).

Keys:
- `api_bind`: default `127.0.0.1:17381`
- `api_auth_token`: optional; if set, requires `Authorization: Bearer <token>`
- `poll_interval_minutes`: default `10`
- `max_concurrent_fetches`: default `3`
- `max_index_bytes`: default `1073741824`
- `max_age_days`: default `90`
- `model_path`: default `~/.chromerang/models/bge-small-en-v1.5-q4_k_m.gguf`
- `model_url`: default `https://huggingface.co/CompendiumLabs/bge-small-en-v1.5-gguf/resolve/main/bge-small-en-v1.5-q4_k_m.gguf`
- `model_download`: default `true`
- `enable_http_fetch`: default `false`
- `enable_cache_read`: default `true`
- `frecency_scale`: default `2.0`
- `per_domain_rps`: default `1.0`
- `content_refresh_hours`: default `168`

## Vector Extension Loading (sqlite-vec)
- Ship platform-specific `vec0` shared library alongside the daemon (e.g., `./vendor/sqlite-vec/<os>/<arch>/vec0`).
- Load with `SELECT load_extension(?)` during startup; allow `SQLITE_VEC_PATH` override.
- If load fails, disable vector search and continue with FTS-only ranking.

## SQLite Concurrency
- Enable WAL mode on startup: `PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL;`.
- Set `PRAGMA busy_timeout=5000` on all connections.
- Use separate read-only connections for API queries (`PRAGMA query_only=ON`).
- Writers use `BEGIN IMMEDIATE` to avoid interleaving write conflicts.

## Operational Notes
- Indexing is resilient to Chrome DB locks due to safe-copy reads.
- All timestamps stored as Unix epoch seconds.
- Daemon should handle model load failures gracefully and continue with FTS-only indexing until embeddings are available.
- Handle SIGINT/SIGTERM: stop scheduling new work, flush the queue, and close DB connections.
- First run: create `~/.chromerang/`, initialize schema, set `last_sync_ts=0`, and verify the GGUF model file is available.
- Model download/first-load: if the GGUF file is missing, download once, log progress, and allow running in FTS-only mode if download is disabled or fails.

## Observability (Minimal)
- Structured logs with levels (INFO/WARN/ERROR), written locally only.
- Key counters: pages discovered, pages indexed, embedding failures, prune removals.
- Latency timers for fetch, extract, embed, and persist stages.

## Troubleshooting the Pipeline
- Discovery: confirm History copy succeeds and recent visits are found.
- Fetch: verify cache hit rate and HTTP fallback for misses.
- Extraction: ensure readability output is non-empty before sanitization.
- Embedding: log model load/embedding errors and skip with FTS-only indexing.
- Persistence: verify `fts_idx` content rowid alignment and `vec_idx` rowid matches when `has_embedding=1`.

## Development
- TDD-first workflow; keep test coverage at 85% or higher.
- Use `make` targets to enforce linting and testing guidelines.
- License: MIT.
