---
name: filebase
description: Query, count, and safely batch-update structured text files (JSON, Markdown Front Matter, YAML, and TOML) in a local directory via the filebase CLI. Use when filtering, sorting, paginating, projecting, or mutating fields across multiple structured files while preserving Markdown bodies, previewing with dry_run, and writing atomically. Not for general source-code editing or plain text without Front Matter.
metadata:
  version: "0.1.0"
---

# filebase

`filebase` treats JSON (`.json`), Markdown Front Matter (`.md`), YAML (`.yaml`, `.yml`), and TOML (`.toml`) files in a directory tree as structured records for querying and atomic batch updates.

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

2. **Invoke `<bin>` directly** via `exec -` on `stdin` (pass `-C <dir>` or `"root"` instead of relying on `cd`):
   - **macOS / Linux / Windows (Git Bash / MSYS2)**:
     ```sh
     "<bin>" -C "<target-dir>" exec - <<'EOF'
     {"version":1,"commands":[{"cmd":"query","count":true}]}
     EOF
     ```
   - **Windows (PowerShell)** (prefix UTF-8 encoding so PowerShell 5.1 does not mangle non-ASCII `stdin`/`stdout`):
     ```powershell
     [Console]::OutputEncoding=$OutputEncoding=[Text.Encoding]::UTF8
     @'
     {"version":1,"commands":[{"cmd":"query","count":true}]}
     '@ | & "<bin>" -C "<target-dir>" exec -
     ```

Always prefer `exec -` via `stdin` over inline JSON arguments (especially on Windows PowerShell, where inline JSON arguments strip `"`).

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

### 3. Safe two-step update (`dry_run` then apply)

First preview matched files and field diffs without writing to disk:

```json
{
  "version": 1,
  "commands": [
    {
      "cmd": "update",
      "where": "status = 'draft'",
      "dry_run": true,
      "ops": [
        {"op": "set", "path": "status", "value": "review"},
        {"op": "add", "path": "reviewed", "value": false}
      ]
    }
  ]
}
```

After verifying `matched`, `modified`, and `changes`, re-run without `"dry_run": true` (add `"verbose": true` if you want `changes` included in the real write response).

### 4. Multi-command request

`commands` executes sequentially in order. A `query` failure under `"strict": true`, a discovery `io_error`, or a `strict: true` `update` failure stops execution and marks remaining commands `"status": "skipped"`.

```json
{
  "version": 1,
  "global": {"format": "yaml", "strict": true},
  "commands": [
    {"cmd": "update", "where": "env = 'staging'", "ops": [{"op": "rename", "from": "owner", "to": "maintainer"}]},
    {"cmd": "query", "where": "env = 'staging'", "select": ["_path", "maintainer"]}
  ]
}
```

## Core Syntax Cheatsheet

- **Supported files**: `.json`, `.md` (Front Matter delimited by `---` only; `.md` files without opening `---` are ignored), `.yaml`/`.yml`, `.toml`. `.filebase/` is always ignored; `.git` and `node_modules` are skipped unless targeted by `include`; symlinks are skipped.
- **Built-in read-only metadata**:
  - `_path` (POSIX relative path), `_dir`, `_name`, `_format` (`"json"`, `"md-frontmatter"`, `"yaml"`, `"toml"`).
  - Note: discovery `format` filter uses `"md"` (not `"md-frontmatter"`).
  - Omitting `select` returns document fields plus `_path` and `_format` (without `_dir` and `_name`).
- **`where` expression rules (case-sensitive!)**:
  - Logical operators MUST be **UPPERCASE**: `AND`, `OR`, `NOT`, plus parentheses `(...)`.
  - Predicates MUST be **lowercase**: `exists`, `not exists`, `contains`, `in`, plus `=`, `!=`, `>`, `>=`, `<`, `<=`.
  - `"where"` accepts either a single string or an array of strings (joined with `AND`).
  - Strict typing: no implicit coercion (`"1" = 1` is false; `!=` requires the same value type).
- **`sort` syntax**: `"field"` or `"+field"` for ascending, `"-field"` for descending. Missing/`null` values sort last; `_path` ascending breaks ties.
- **`ops` operations**:
  - `set`: `{"op":"set","path":"a.b","value":1}` (creates missing objects; overwrites existing).
  - `add`: `{"op":"add","path":"a.b","value":1}` (writes only if path is missing).
  - `unset`: `{"op":"unset","path":"a.b"}` (no-op if missing).
  - `rename`: `{"op":"rename","from":"old","to":"new","overwrite":false}` (fails with `rename_conflict` if `to` exists unless `"overwrite": true`).

## Safety & Output Contract

- **Preview before mutating**: Run batch `update` with `"dry_run": true` before writing, unless the user explicitly asks to skip preview on a trivial targeted edit.
- **Never guess `"all": true`**: Directory-level `update` without `where` is rejected (`missing_filter`). Only pass `"all": true` when the user explicitly intends to modify every matching file in the directory.
- **Write-back behavior**: Unchanged files are never rewritten. In `.md` files, the Markdown body is preserved byte-for-byte. When a file actually changes, rewritten JSON, YAML, TOML, and Front Matter drop comments and custom spacing/formatting.
- **Read `stdout` only**: Every invocation emits one compact JSON line on `stdout` (`"status": "ok"` exit `0`, or `"status": "failed"` exit `1`) and leaves `stderr` silent. Always inspect `status` and `errors[].code` (including `bootstrap_failed` from the wrapper).

## References

Read these files only when needed:
- [`references/exec-protocol.md`](references/exec-protocol.md) — Complete `exec` request/response schema, `where` grammar & type matrix, dotted-path escaping (`\.`, `\\`), `ops` edge cases, and all error codes.
- [`references/config-and-formats.md`](references/config-and-formats.md) — `config` CLI subcommands, `.filebase/config.json` schema & precedence, discovery rules, and per-format codec behavior.
