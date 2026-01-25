# Chromerang Architecture

## Overview
Chromerang is a long-running Go daemon that indexes Chrome history and page content into a local SQLite database. Search is served over a localhost REST API and a CLI client.

Core components:
- **Daemon**: boots the DB, loads extensions, starts indexer + API server.
- **Indexer**: discovers recent visits, extracts text, embeds content, writes DB rows.
- **Database**: SQLite with FTS5 and sqlite-vec (when available).
- **Search**: hybrid ranking (FTS + vector similarity + frecency).
- **CLI**: thin HTTP client to the daemon.

## Data Flow
1) **Discovery**
   - `chrome.SafeCopy()` copies Chrome History to a temp file.
   - `chrome.QueryRecentVisits()` pulls visits since `state.last_sync_ts`.

2) **Extraction**
   - Cache-first HTML retrieval (`internal/cache`), optional HTTP fallback.
   - Readability extracts the main content; bluemonday sanitizes to plain text.

3) **Embedding**
   - GGUF model via ggml/llama.cpp generates a 384-dim vector.
   - If embeddings fail or are disabled, the entry is indexed as FTS-only.

4) **Persistence**
   - Upsert `entries` (metadata + body + frecency inputs).
   - FTS5 table `fts_idx` is content-backed via triggers.
   - `vec_idx` stores embeddings for entries where `has_embedding=1`.

5) **Search**
   - FTS query (`bm25`), vector search (sqlite-vec), frecency scoring.
   - Scores are normalized and combined with weights.

## Database Schema
- `entries`: URL, title, body, timestamps, visit_count, has_embedding.
- `fts_idx`: FTS5 virtual table (content-backed to `entries`).
- `vec_idx`: sqlite-vec virtual table (384-dim embeddings).
- `state`: key/value for `last_sync_ts`, `last_index_ts`, etc.

## sqlite-vec Loading
On startup, the DB attempts to load sqlite-vec on both writer and reader connections. If the extension is not found or fails to load, vector search is disabled and the schema omits `vec_idx`.

Search uses vector queries only if:
- sqlite-vec is loaded, and
- an embedder is available.

## API
- `GET /health` returns status, version, index size, entries count.
- `GET /stats` returns indexing counters and vector totals (embedded entries, vec rows).
- `GET /search` returns ranked results in JSON or human format.
- `POST /prune` applies age and size-based retention.

## Retention & Pruning
- Age cutoff: `max_age_days`.
- Size cap: `max_index_bytes`.
- When over size cap, the daemon prunes low-frecency entries and vacuums.

## Configuration
Configuration is read from `~/.chromerang/config.json`. Defaults are set in `internal/config` and cover API bind, polling, size caps, model paths, and rate limits.
Use `chrome_profile_path` to point at a non-default Chrome profile directory.

## Operational Notes
- The daemon runs indexing immediately at startup, then on a fixed interval.
- The API uses token-based auth if configured.
- Per-domain HTTP fetch rate limiting uses a token bucket (default 1 req/s, burst 2).

## Project Structure
- `cmd/chromerang`: CLI entrypoint.
- `internal/daemon`: daemon lifecycle.
- `internal/indexer`: indexing pipeline.
- `internal/embed`: embedding interface + ggml implementation.
- `internal/search`: hybrid search and scoring.
- `internal/db`: DB schema, state, and queries.
- `internal/cache`, `internal/chrome`, `internal/extract`: data sources and extraction.
