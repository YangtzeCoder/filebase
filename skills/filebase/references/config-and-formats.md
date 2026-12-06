# `config` Subcommands, Discovery & Format Rules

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

## `.filebase/config.json` Schema & Precedence

### Allowed Config Keys

- Top-level: `format`, `include`, `exclude`, `max_depth`, `strict`, `verbose`
- Nested `query`: `query.select`, `query.sort`, `query.limit`

Config files explicitly forbid `where`, `ops`, `all`, `root`, `dry_run`, `config`, `no_config`, `query.where`, `query.offset`, `query.count`.

### Config Path Resolution

1. If `config` / `--config` is explicitly provided, that exact path is required (missing file produces `invalid_config`).
2. Otherwise, resolves `<target-dir>/.filebase/config.json`, where `<target-dir>` is `root` (or `dirname(root)` if `root` is a regular file), defaulting to `--workdir`. A missing default config is treated as `{}` (`exists: false`).
3. In `exec`, setting `"no_config": true` (in `global` or a command) skips loading any config file.

### Merge Precedence (highest to lowest)

1. Command-level fields
2. `global` fields (including `global.query.{select,sort,limit}` for `query`)
3. `.filebase/config.json` fields (including `query.{select,sort,limit}` for `query`)
4. Built-in defaults (`format: "all"`, `strict: false`, `verbose: false`, `dry_run: false`)

Note: Array fields (`include`, `exclude`, `select`, `sort`) are replaced by higher-precedence layers, not concatenated.

## File Discovery & Filtering

- **Supported extensions** (case-insensitive): `.json`, `.md`, `.yaml`, `.yml`, `.toml`.
- **`format` filter vs `_format` field**:
  - Filter `"all"` matches all supported extensions.
  - Filter `"md"` matches `.md` files, whose `_format` metadata is `"md-frontmatter"`.
  - Filters `"json"`, `"yaml"`, `"toml"` match `_format` `"json"`, `"yaml"`, `"toml"`.
- **Excluded paths**:
  - `.filebase/` (and any path inside `.filebase`) is permanently excluded.
  - `.git` and `node_modules` directories are skipped by default unless explicitly targeted by an `include` glob pattern.
  - Symbolic links are never followed or included.
- **Glob matching**: `include` and `exclude` use `doublestar` globs matched against POSIX relative `_path`. A file must match at least one `include` pattern (if non-empty) and match zero `exclude` patterns.
- **`max_depth`**: `1` scans only files directly inside `root`; `2` includes one subdirectory level, etc.

## Format Codecs & Write-Back Behavior

Unchanged files (and `query` / `dry_run` runs) never rewrite files on disk. When an `update` modifies logical data, files are written atomically as UTF-8 (no BOM) with `LF` line endings, preserving key order and non-ASCII characters:

| Format | Decode Behavior | Encode Behavior on Modification |
| :--- | :--- | :--- |
| **JSON** (`.json`) | Strips UTF-8 BOM. Top-level non-object is ignored when `strict: false` or fails with `non_object_root` when `strict: true`. | 2-space indentation, multi-line objects/arrays (`{}` and `[]` inline). |
| **Markdown** (`.md`) | Must start with `---` line and have a closing `---` line; otherwise ignored. Unclosed `---` fails (`parse_error`). Empty Front Matter decodes as `{}`. | Front Matter encoded as YAML between `---` lines; **Markdown body preserved byte-for-byte**. |
| **YAML** (`.yaml`, `.yml`) | Single mapping document only. Duplicate keys and recursive aliases fail (`parse_error`). Empty/non-mapping/multi-doc ignored when `strict: false`, fails when `strict: true`. | 2-space indentation; keys and string values encoded with double quotes; comments and blank lines removed. |
| **TOML** (`.toml`) | Supports standard TOML tables, arrays of tables, dates/times (decoded as formatted strings). `null` and NaN/Inf fail. | Top-level `key = value`; nested objects and arrays serialized inline; `null` rejected with `unsupported_null`; comments and blank lines removed. |
