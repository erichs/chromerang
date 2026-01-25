# Chromerang

Chromerang is a local, privacy-first daemon that indexes your Google Chrome history and page content for fast search. It combines full-text search (FTS5), vector similarity (sqlite-vec), and frecency scoring. Embeddings are generated locally using a GGUF model via ggml/llama.cpp.

## Features
- Local-only indexing of Chrome History and cached page content.
- Hybrid ranking: FTS5 + vector similarity + frecency.
- Optional HTTP fetch fallback when cache misses.
- Background daemon with a localhost REST API and CLI.

## Quick Start
1) Build
```
make
```

2) Ensure the GGUF model file exists
- Default: `~/.chromerang/models/bge-small-en-v1.5-q4_k_m.gguf`
- Or set `model_path` in `~/.chromerang/config.json`.

3) Start the daemon
```
./build/chromerang daemon start --foreground
```

4) Search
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
- `max_concurrent_fetches`: `3`
- `max_index_bytes`: `1073741824` (1 GB)
- `max_age_days`: `90`
- `chrome_profile_path`: empty (uses Chrome Default profile)
- `weight_fts`: `0.65`
- `weight_vec`: `0.25`
- `weight_frecency`: `0.10`
- `model_path`: `~/.chromerang/models/bge-small-en-v1.5-q4_k_m.gguf`
- `model_url`: `https://huggingface.co/CompendiumLabs/bge-small-en-v1.5-gguf/resolve/main/bge-small-en-v1.5-q4_k_m.gguf`
- `model_download`: `true`
- `enable_http_fetch`: `false`
- `enable_cache_read`: `true`
- `frecency_scale`: `2.0`
- `per_domain_rps`: `1.0`
- `content_refresh_hours`: `168`

## sqlite-vec Setup
Chromerang loads the sqlite-vec extension at runtime. You must provide the shared library.

Options:
- Place the library at `./vendor/sqlite-vec/vec0/vec0.dylib` (macOS) or `./vendor/sqlite-vec/vec0/vec0.so` (Linux).
- Or set `SQLITE_VEC_PATH` to the base path or directory containing `vec0`.

If the extension fails to load, vector search is disabled and Chromerang falls back to FTS-only.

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
All indexing and embeddings happen locally. No browsing data leaves your machine.

## License
MIT.
