---
name: filebase
description: Query, count, and safely update individual or batches of structured text files (JSON, Markdown Front Matter, YAML, and TOML) via the filebase CLI. Use when filtering, sorting, paginating, projecting, or mutating fields in structured files while preserving Markdown bodies, previewing with dry_run, and writing atomically. Not for general source-code editing or plain text without Front Matter.
metadata:
  version: "0.2.1"
---

# filebase

`filebase` treats JSON (`.json`), Markdown Front Matter (`.md`), YAML (`.yaml`, `.yml`), and TOML (`.toml`) files in a directory tree as structured records for querying and atomic updates to either one file or a batch of files.

## Invocation

Always resolve `<skill-dir>` as the directory containing this `SKILL.md` file (do not hardcode an installation path). Use a two-step flow on all platforms: bootstrap the cached binary path once, then invoke `<bin>` directly.

1. **Bootstrap once per session** (automatically downloads and SHA-256 verifies the version-pinned binary if not cached, returning `{"status":"ok","version":"...","bin":"..."}`):
   - **macOS / Linux / Windows (Git Bash / MSYS2)**:
     ```sh
     "<skill-dir>/scripts/ensure.sh"
     ```
   - **Windows (PowerShell)**:
     ```powershell
     powershell -NoProfile -ExecutionPolicy Bypass -File "<skill-dir>\scripts\ensure.ps1"
     ```

2. **Invoke `<bin>` directly** via `filebase [-C|--workdir <dir>] exec <json|->` (prefer `exec -` on `stdin`; `-C <dir>` / `--workdir <dir>` is optional and defaults to `.`, the current working directory; to target another directory without relying on `cd`, pass `-C <dir>` or set `"root"` in the request):
   - **macOS / Linux / Windows (Git Bash / MSYS2)**:
     ```sh
     "<bin>" exec - <<'EOF'
     {"version":1,"commands":[{"cmd":"query","count":true}]}
     EOF
     ```
     Or target another directory explicitly with `-C` / `--workdir`: `"<bin>" -C "<target-dir>" exec - <<'EOF'`.
   - **Windows (PowerShell)** (prefix UTF-8 encoding so PowerShell 5.1 does not mangle non-ASCII `stdin`/`stdout`):
     ```powershell
     [Console]::OutputEncoding=$OutputEncoding=[Text.Encoding]::UTF8
     @'
     {"version":1,"commands":[{"cmd":"query","count":true}]}
     '@ | & "<bin>" exec -
     ```
     Or target another directory explicitly with `-C` / `--workdir`: `@' ... '@ | & "<bin>" -C "<target-dir>" exec -`.

`exec` validates the entire request and config before touching any target file — any pre-validation error aborts with zero disk writes. Always prefer `exec -` via `stdin` over inline JSON arguments (especially on Windows PowerShell, where inline JSON arguments strip `"`).

## Quick-Start Recipes

### 1. Query with filter, projection, sorting, and pagination

```json
{
  "version": 1,
  "commands": [
    {
      "cmd": "query",
      "format": "md",
      "where": ["status = 'published'", "priority >= 2"],
      "select": ["_path", "title", "priority", "meta.author"],
      "sort": ["-priority", "_path"],
      "limit": 20,
      "offset": 0
    }
  ]
}
```

### 2. Count matching records only

```json
{
  "version": 1,
  "commands": [
    {
      "cmd": "query",
      "where": "tags contains 'urgent' AND archived not exists",
      "count": true
    }
  ]
}
```

### 3. Preview an update (`dry_run`)

Use `dry_run` to inspect matched files and field diffs without writing to disk:

```json
{
  "version": 1,
  "commands": [
    {
      "cmd": "update",
      "where": "status = 'draft'",
      "dry_run": true,
      "ops": [
        "set status = 'review'",
        "add reviewed = false"
      ]
    }
  ]
}
```

If you preview before applying, check the preview status, `matched`, and `modified`. Treat an omitted `changes` in a successful preview as an empty change list. To apply, re-run without `"dry_run": true`. Add `"verbose": true` to include any `changes` in the write response.

### 4. Update one file

Set `root` to a supported file path to update only that file. A single-file update does not require `where` or `"all": true`:

```json
{
  "version": 1,
  "commands": [
    {
      "cmd": "update",
      "root": "notes/todo.json",
      "ops": [
        "set status = 'done'"
      ]
    }
  ]
}
```

### 5. Multi-command request

`commands` executes sequentially in order. A `query` failure under `"strict": true`, a discovery `io_error`, or a `strict: true` `update` failure stops execution and marks remaining commands `"status": "skipped"`.

```json
{
  "version": 1,
  "global": {"format": "yaml", "strict": true},
  "commands": [
    {"cmd": "update", "where": "env = 'staging'", "ops": ["rename owner to maintainer"]},
    {"cmd": "query", "where": "env = 'staging'", "select": ["_path", "maintainer"]}
  ]
}
```

## Safety Rules

- **Choose when to preview**: Use `dry_run` when the user asks to see changes before applying them or when a preview would help verify the scope or impact of an update, such as a broad batch or an uncertain filter. Apply clear, low-risk updates directly when a preview adds little value.
- **Never guess `"all": true`**: Directory-level `update` without `where` is rejected (`missing_filter`). Only pass `"all": true` when the user explicitly intends to modify every matching file in the directory.
- **Write-back behavior**: Unchanged files are never rewritten. In `.md` files, the Markdown body is preserved byte-for-byte. When a file actually changes, rewritten JSON, YAML, TOML, and Front Matter drop comments and custom spacing/formatting.

## `exec` Request Schema

Top-level request: `{"version": 1, "global": {}, "commands": [ ... ]}` (`version` is required and must be `1`; `global` is optional; `commands` is a required non-empty array; unknown top-level keys fail with `forbidden_field`).

| Field | Type | Scope | Notes |
| :--- | :--- | :--- | :--- |
| `cmd` | `"query"` \| `"update"` | `query`, `update` (required) | Command type |
| `root` | non-empty string | `global`, `query`, `update` | Target directory or single file (resolved relative to `--workdir`, default `.`) |
| `format` | `"all"` \| `"json"` \| `"md"` \| `"yaml"` \| `"toml"` | `global`, `query`, `update` | Default `"all"`; `"md"` matches `_format: "md-frontmatter"` |
| `include` | `string[]` | `global`, `query`, `update` | Doublestar globs matched against POSIX `_path` |
| `exclude` | `string[]` | `global`, `query`, `update` | Doublestar globs matched against POSIX `_path` |
| `max_depth` | integer `>= 1` | `global`, `query`, `update` | Directory traversal depth (`1` = direct children only) |
| `strict` | boolean | `global`, `query`, `update` | Abort on first file error (default `false`) |
| `config` | non-empty string | `global`, `query`, `update` | Explicit path to config JSON file |
| `no_config` | boolean | `global`, `query`, `update` | Disable reading `.filebase/config.json` |
| `verbose` | boolean | `global`, `query`, `update` | Include `changes` on real `update` writes (accepted by `query`, no effect) |
| `where` | string \| `string[]` | `query`, `update` | Array elements `AND`-joined; required for dir `update` unless `"all": true` (optional for single-file `root`) |
| `select` | `string[]` | `query`, `global.query` | Missing → `null`; dotted paths emit flat keys (`{"meta.x": ...}`); omitted returns doc fields + `_path` + `_format` |
| `sort` | `string[]` | `query`, `global.query` | `-` desc / `+` or bare asc; missing/`null` last; default & tiebreaker `_path` asc |
| `limit` | integer `>= 0` | `query`, `global.query` | Max records returned after `offset` |
| `offset` | integer `>= 0` | `query` only | Records skipped before `limit` |
| `count` | boolean | `query` only | If `true`, omits `records` and `returned` and returns only `total` |
| `ops` | `string[]` | `update` only (required) | Ordered mutation DSL operations (`set`, `add`, `unset`, `rename`); see [`references/exec-reference.md`](references/exec-reference.md) |
| `all` | boolean | `update` only | Must be `true` to update a directory without `where` |
| `dry_run` | boolean | `update`, `global` | Preview `update` without writing. Emits `changes` for proposed modifications even when `verbose` is `false`. Omits `changes` when `modified` is `0`. |

- Unknown or out-of-scope fields are rejected (`forbidden_field`).
- In `global`, `select`, `sort`, and `limit` must be nested under `global.query` (e.g. `{"global":{"query":{"limit":20}}}`).
- Merge precedence (highest to lowest): command > `global` > `.filebase/config.json` > built-in defaults (array fields replace rather than concatenate).

## Core Syntax & Rules

- **Built-in read-only metadata**: `_path` (POSIX relative path), `_dir`, `_name`, `_format` (`"json"`, `"md-frontmatter"`, `"yaml"`, `"toml"`). Discovery `format` filter uses `"md"` (not `"md-frontmatter"`). Omitting `select` returns document fields plus `_path` and `_format` (without `_dir` and `_name`). All four are read-only and cannot be targeted by `ops` (`reserved_field`).
- **File discovery**: Supports `.json`, `.md`, `.yaml`, `.yml`, and `.toml` (case-insensitive). Scans skip symbolic links, permanently exclude `.filebase/`, and skip `.git` and `node_modules` unless targeted by `include`. Pass a regular file or directory as `root` and verify the resolved target if the path goes through a linked parent directory.
- **Dotted paths**: Segments are separated by `.` (e.g. `meta.author.name`). `set` and `add` create missing intermediate objects automatically (for literal `.` / `\` escaping and `path_conflict`, see [`references/exec-reference.md`](references/exec-reference.md)).
- **`where` expressions**:
  - **Identifier restriction**: `where` field paths only match `[A-Za-z_][A-Za-z0-9_.\\]*`. Keys with `-`, `/`, non-ASCII characters, or a leading digit fail with `invalid_where` (even though they work in `select` and `ops`); query without `where` using `select` and filter client-side.
  - **Case-sensitive operators**: Boolean combinators MUST be **UPPERCASE** (`OR`, `AND`, `NOT`, precedence `NOT` > `AND` > `OR`, with `(...)`); word predicates MUST be **lowercase** (`exists`, `not exists`, `contains`, `in`, plus `=`, `!=`, `>`, `>=`, `<`, `<=`).
  - **Strict typing (no implicit coercion)**: Missing fields evaluate to `false` for all binary comparisons. `=` and `!=` require identical value kind (`"1" = 1` and `"1" != 1` are both `false`; when `field` is missing or a different kind, `field != 'x'` is `false`, whereas `NOT field = 'x'` is `true`).
- **`ops` operations** (evaluated sequentially per matched document):
  - `"set <path> = <value>"` — creates missing intermediate objects; overwrites existing.
  - `"add <path> = <value>"` — sets `<path>` only if it does not currently exist; otherwise no-op (an existing key with value `null` is left unchanged).
  - `"unset <path>"` — removes `<path>` if it exists; otherwise no-op.
  - `"rename <source> to <target> [with overwrite]"` — fails with `rename_conflict` if the target exists (including `null`) and `with overwrite` is omitted.
  - Each entry is a single-line DSL string with lowercase, space-separated keywords. Values are JSON-like literals (single/double-quoted strings, exact decimal numbers, `true`/`false`/`null`, nested arrays, and ordered objects). Quote paths containing spaces or punctuation; escape literal dots/backslashes per [`references/exec-reference.md`](references/exec-reference.md). Invalid operations report `invalid_ops` with a 1-based Unicode column.
  - Quote paths that start with an ASCII digit (`0`–`9`) or a minus sign followed by an ASCII digit. For example, use `"set '01' = 2"` or `"set '1.name' = 2"` in `ops`.
  - Writing `null` into a `.toml` file fails with `unsupported_null`. No-op files are counted in `unchanged` and never written to disk.

## Output Contract

- Every invocation (except `help` / `--help`) emits one compact JSON line on `stdout` (`"status": "ok"` exit `0`, or `"status": "failed"` exit `1`) and leaves `stderr` silent (`filebase --version` emits `{"status":"ok","version":"..."}`). Always inspect `status` and `errors[].code`.
- Under `"strict": false`, if any single file fails during `query` or `update`, both the command `status` and top-level `status` become `"failed"` (exit `1`) while still returning `records`/`total` or `matched`/`modified` for valid files, with per-file `errors[].at` set to each failing file's `_path`.

## References

Read these only when needed:
- [`references/exec-reference.md`](references/exec-reference.md) — Full `exec` response schemas, all error codes, dotted-path escaping (`\\.` / `\\\\`), `where`/`ops`/`sort` edge cases, `strict` staging/failure semantics, and bootstrap cache/environment overrides.
- [`references/formats-and-discovery.md`](references/formats-and-discovery.md) — File discovery/glob rules and per-format (JSON, Markdown, YAML, TOML) decode/encode write-back behavior.
- [`references/config.md`](references/config.md) — `filebase config` subcommands, `.filebase/config.json` allowed/forbidden keys, path resolution, and merge precedence.
