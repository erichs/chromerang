# Chromerang

Chromerang is a local, privacy-first daemon that indexes your Google Chrome history for fast search. It combines full-text search (FTS5) and frecency scoring, with optional weighting for titles, URLs, and typed search terms.

## Features
- Local-only indexing of Chrome History metadata and typed search terms.
- Fast FTS5 ranking with frecency scoring.
- No cache parsing, network fetches, or extensions required.
- Background daemon with a localhost REST API and CLI.

## Quick Start
1) Build
```
make
```

2) Start the daemon
```
./build/chromerang daemon start --foreground
```

3) Search
```
./build/chromerang search "distributed tracing"
```

Progress check:
```
curl http://127.0.0.1:17381/stats
```

## Configuration
Config file: `~/.chromerang/config.json` (optional).

Supported keys and defaults:
- `api_bind`: `127.0.0.1:17381`
- `api_auth_token`: empty (no auth)
- `poll_interval_minutes`: `10`
- `max_index_bytes`: `1073741824` (1 GB)
- `max_age_days`: `90`
- `chrome_profile_path`: empty (uses Chrome Default profile)
- `history_only`: `true`
- `weight_title`: `0.55`
- `weight_url`: `0.25`
- `weight_typed_terms`: `0.10`
- `weight_frecency`: `0.10`
- `model_path`: `~/.chromerang/models/bge-small-en-v1.5-q4_k_m.gguf`
- `model_url`: `https://huggingface.co/CompendiumLabs/bge-small-en-v1.5-gguf/resolve/main/bge-small-en-v1.5-q4_k_m.gguf`
- `model_download`: `true`
- `frecency_scale`: `2.0`

## sqlite-vec Setup
sqlite-vec remains optional for experiments, but history-only search works without it.

## CLI
- `chromerang search <query>`
- `chromerang prune` (supports `--max-age-days`, `--min-frecency`, `--max-bytes`, `--dry-run`)
- `chromerang daemon start|stop|status|restart`

## Tests
```
make
```

Notes:
- The test suite uses `-tags sqlite_fts5`.
- Embedding tests are skipped unless `CHROMERANG_GGML_TEST=1` and `CHROMERANG_GGML_MODEL=/path/to/model.gguf` are set.

## Security
All indexing happens locally. No browsing data leaves your machine.

## License
MIT.
