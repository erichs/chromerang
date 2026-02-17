# Chromerang

Chromerang is a local, privacy-first daemon that indexes your Google Chrome history for fast search. It combines full-text search (FTS5) and frecency scoring, with configurable weighting for titles, URLs, and typed search terms.

## Features

- Local-only indexing of Chrome history metadata and typed search terms.
- Fast FTS5 (BM25) ranking blended with frecency scoring.
- URL deduplication and canonicalization in results.
- No cache parsing, network fetches, or extensions required.
- Background daemon with a localhost REST API and CLI.
- Token-bucket rate limiting and optional bearer-token auth.
- Pruning with age, frecency, and size-based retention policies.

## Quick Start

1. Build
```
make
```

2. Start the daemon
```
./build/chromerang daemon start --foreground
```

3. Search
```
./build/chromerang search "distributed tracing"
```

4. Check stats
```
./build/chromerang stats
```

## Installation

```
make install
```

This installs the `chromerang` binary to your `$GOBIN`.

## Configuration

Config file: `~/.chromerang/config.json` (optional). All keys have sensible defaults.

| Key | Default | Description |
|-----|---------|-------------|
| `api_bind` | `127.0.0.1:17381` | Address for the REST API |
| `api_auth_token` | _(empty)_ | Bearer token for API auth (disabled if empty) |
| `poll_interval_minutes` | `10` | How often to re-sync Chrome history |
| `max_index_bytes` | `1073741824` (1 GB) | Maximum index database size |
| `max_age_days` | `90` | Default retention window for pruning |
| `chrome_profile_path` | _(empty)_ | Chrome profile directory (uses Default profile if empty) |
| `history_only` | `true` | Index history metadata only (no page content fetching) |
| `weight_title` | `0.55` | BM25 weight for page titles |
| `weight_url` | `0.25` | BM25 weight for URLs |
| `weight_typed_terms` | `0.10` | BM25 weight for typed search terms |
| `weight_frecency` | `0.10` | Blend weight for frecency vs. FTS score |
| `frecency_scale` | `2.0` | Frecency normalization scale factor |

## CLI

```
chromerang search <query> [--json] [--limit N]
chromerang stats
chromerang prune [--max-age-days N] [--min-frecency F] [--max-bytes N] [--dry-run]
chromerang daemon start [--foreground]
chromerang daemon stop
chromerang daemon status
chromerang daemon restart
```

## REST API

All endpoints listen on `api_bind` (default `127.0.0.1:17381`).

| Method | Path | Description |
|--------|------|-------------|
| GET | `/health` | Health check with version and index stats |
| GET | `/stats` | Detailed indexer statistics and uptime |
| GET | `/search?q=<query>&limit=N&format=json\|human` | Search indexed history |
| POST | `/prune` | Enforce retention policies (JSON body) |

## Tests

```
make test
```

The test suite uses `-tags sqlite_fts5` and `-race`. Lint checks (formatting, vet, revive, gosec) run via:

```
make lint
```

## Security

All indexing happens locally. No browsing data leaves your machine. The API binds to localhost by default and supports optional bearer-token authentication.

## License

[MIT](LICENSE)
