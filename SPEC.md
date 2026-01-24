# Chromerang Specification

## Project Overview
Chromerang is a high-performance Go daemon that indexes Google Chrome history and page content to provide just-in-time local search. It uses a hybrid ranking model that combines FTS5, vector similarity (sqlite-vec), and frecency. The daemon monitors Chrome's History SQLite database, safely copies it to bypass locks, extracts and cleans page content, generates embeddings locally with chromem-go, and persists all results in a local SQLite index.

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
Stores page metadata and frecency inputs.

```sql
CREATE TABLE IF NOT EXISTS entries (
  id INTEGER PRIMARY KEY,
  url TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL,
  visit_count INTEGER NOT NULL DEFAULT 1,
  last_visit_ts INTEGER NOT NULL,
  first_visit_ts INTEGER NOT NULL
);
```

### fts_idx (FTS5)
Stores searchable text.

```sql
CREATE VIRTUAL TABLE IF NOT EXISTS fts_idx USING fts5(
  title,
  body,
  content='',
  tokenize='unicode61'
);
```

Weights: title has higher weight than body during search.

### vec_idx (sqlite-vec)
Stores 384-dimensional embeddings aligned with `all-MiniLM-L6-v2`.

```sql
CREATE VIRTUAL TABLE IF NOT EXISTS vec_idx USING vec0(
  embedding float[384]
);
```

### Linking strategy
Use rowid alignment between `entries`, `fts_idx`, and `vec_idx` to keep lookup fast.
- Insert into `entries`, capture rowid.
- Use rowid for `fts_idx` and `vec_idx`.

## Indexing Flow
Pipeline: **Discovery -> Safe Copy -> Two-Stage Extraction -> Embedding -> Persistence**

1) **Discovery**
   - Poll Chrome History on a fixed interval (e.g., 10 minutes).
   - Query visits since last sync time.

2) **Safe Copy**
   - Copy History DB to temp location.
   - Open temp DB read-only.

3) **Two-Stage Extraction**
   - Fetch HTML (prefer cache, fall back to HTTP).
   - Run go-readability.
   - Sanitize with bluemonday to plain text.

4) **Embedding**
   - Generate 384-dim embedding via chromem-go.
   - Model: `all-MiniLM-L6-v2` (local, Go-native).

5) **Persistence**
   - Upsert into `entries`.
   - Insert/update `fts_idx` and `vec_idx`.
   - Update visit_count and last_visit_ts.

## Search & Ranking Algorithm
### Query Flow
1) Generate query embedding via chromem-go.
2) Run FTS query against `fts_idx`.
3) Run vector search against `vec_idx`.
4) Merge candidate sets by URL/rowid.
5) Compute final score and sort.

### Scoring Formula
```
Score = (W_fts * FTS_Score) + (W_vec * Vec_Sim) + (W_frec * Frecency)
```

Recommended defaults:
- `W_fts = 0.55`
- `W_vec = 0.30`
- `W_frec = 0.15`

### FTS Scoring
Use bm25() from FTS5:
```
FTS_Score = bm25(fts_idx, 2.0, 1.0)
```
Title weighted higher than body.

### Vector Similarity
Use cosine similarity from sqlite-vec:
```
Vec_Sim = 1.0 - vec_distance_cosine(embedding, :query_vec)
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

Safe-copy pseudocode:
```
src = chrome_history_path()
tmp = temp_path("History_copy_<nanos>")
copy_file(src, tmp)
db = open_sqlite("file:" + tmp + "?mode=ro")
rows = db.query(recent_visits_sql)
for row in rows:
  enqueue_index(row.url, row.title, row.visited_local)
close(db)
delete(tmp)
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
      "fts_score": 12.3,
      "vec_score": 0.71,
      "frecency": 0.44,
      "last_visit_ts": 1710000000
    }
  ]
}
```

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

Example (format=human):
```
Chromerang results for "distributed tracing" (1)

Distributed Tracing in Practice
https://example.com/article
…cleaned excerpt…
score=0.842 fts=12.3 vec=0.71 frec=0.44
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

## Security & Performance
### Privacy
- All data remains local.
- No external API calls required for embedding.
- Optional HTTP fetching disabled by default.

### Resource Throttling
- CPU: limit concurrent extraction/embedding workers (default 3 fetches).
- Memory: cap in-memory batches.
- IO: rate-limit crawling and embedding phases.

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
- `model_name`: default `all-MiniLM-L6-v2`

## Operational Notes
- Indexing is resilient to Chrome DB locks due to safe-copy reads.
- All timestamps stored as Unix epoch seconds.
- Daemon should handle model load failures gracefully and continue with FTS-only indexing until embeddings are available.

## Observability (Minimal)
- Structured logs with levels (INFO/WARN/ERROR), written locally only.
- Key counters: pages discovered, pages indexed, embedding failures, prune removals.
- Latency timers for fetch, extract, embed, and persist stages.

## Troubleshooting the Pipeline
- Discovery: confirm History copy succeeds and recent visits are found.
- Fetch: verify cache hit rate and HTTP fallback for misses.
- Extraction: ensure readability output is non-empty before sanitization.
- Embedding: log model load/embedding errors and skip with FTS-only indexing.
- Persistence: verify rowid alignment across `entries`, `fts_idx`, and `vec_idx`.

## Development
- TDD-first workflow; keep test coverage at 85% or higher.
- Use `make` targets to enforce linting and testing guidelines.
- License: MIT.
