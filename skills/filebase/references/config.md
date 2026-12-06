# `config` Subcommands & `.filebase/config.json`

## `config` Subcommands

`config` manages `.filebase/config.json` (or an explicit `--config <path>`) using the same single-line JSON `stdout` contract.

Global flag `-C <dir>` / `--workdir <dir>` applies before `config`. `config` also accepts persistent flags `--root <path>` and `--config <path>`.

- `filebase config show`
  - Returns `{"status":"ok","path":"...","exists":true|false,"config":{...}}`.
- `filebase config get <key>`
  - Supports dotted keys (e.g. `query.limit`).
  - Returns `{"status":"ok","path":"...","key":"...","exists":true|false,"value":...}`.
- `filebase config set <key>=<value>... [--dry-run] [--verbose]`
  - Parses `<value>` as JSON first (e.g. `true`, `10`, `["md"]`); if not valid JSON, stores it as a string.
  - Validates all keys and values before writing atomically.
  - Returns `{"status":"ok","dry_run":...,"path":"...","changed":true|false,"changes":[...]}`.
- `filebase config unset <key>... [--dry-run] [--verbose]`
  - Removes one or more allowed keys (cleans up empty `query` object automatically).

## Allowed & Forbidden Config Keys

- **Allowed top-level**: `format`, `include`, `exclude`, `max_depth`, `strict`, `verbose`
- **Allowed nested `query`**: `query.select`, `query.sort`, `query.limit`
- **Forbidden**: `where`, `ops`, `all`, `root`, `dry_run`, `config`, `no_config`, `query.where`, `query.offset`, `query.count`

## Config Path Resolution

1. If `config` / `--config` is explicitly provided, that exact path is required (missing file produces `invalid_config`).
2. Otherwise, resolves `<target-dir>/.filebase/config.json`, where `<target-dir>` is `root` (or `dirname(root)` if `root` is a regular file), defaulting to `--workdir`. A missing default config is treated as `{}` (`exists: false`).
3. In `exec`, setting `"no_config": true` (in `global` or a command) skips loading any config file.

## Merge Precedence (highest to lowest)

1. Command-level fields
2. `global` fields (including `global.query.{select,sort,limit}` for `query`)
3. `.filebase/config.json` fields (including `query.{select,sort,limit}` for `query`)
4. Built-in defaults (`format: "all"`, `strict: false`, `verbose: false`, `dry_run: false`)

Note: Array fields (`include`, `exclude`, `select`, `sort`) are replaced by higher-precedence layers, not concatenated.
