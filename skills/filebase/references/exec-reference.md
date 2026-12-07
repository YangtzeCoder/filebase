# filebase exec Reference

## Response Schemas

### Execution Response

```json
{
  "status": "ok",
  "results": [ ... ]
}
```

- `query` result object:
  - `cmd`: `"query"`
  - `status`: `"ok"` | `"failed"`
  - `total`: integer (total matched before pagination)
  - `returned`: integer (omitted when equal to `total` or when `count: true`)
  - `records`: array of objects (omitted when `count: true`)
  - `errors`: array of `Error` (present if non-strict file errors occurred or strict/discovery failed)
- `update` result object:
  - `cmd`: `"update"`
  - `status`: `"ok"` | `"failed"`
  - `dry_run`: `true` (omitted when `false`)
  - `matched`: integer
  - `modified`: integer
  - `unchanged`: integer (omitted if `0`)
  - `failed`: integer (omitted if `0`)
  - `changes`: `[{"path":"...","ops":[{"op":"...","path":"...","from":"...","to":"...","old":...,"new":...}]}]` (included when `dry_run` or `verbose` is `true` and changes exist)
  - `errors`: array of `Error` (omitted if empty)
- Skipped command object (after prior stopping failure):
  - `{"cmd":"query|update","status":"skipped"}`

### Pre-Validation / Bootstrap Error Response

```json
{
  "status": "failed",
  "errors": [{"code":"...","at":"...","msg":"..."}]
}
```

## Error Codes

| Code | Meaning |
| :--- | :--- |
| `invalid_arg` | Invalid CLI arguments, flags, missing required fields, invalid field type (including non-string `ops` entries, located at `"commands[i].ops[j]"`), or missing, inaccessible, symbolic-link, or non-regular/non-directory `root` (`at`: `"commands[i].root"`) |
| `invalid_workdir` | `--workdir` / `-C` missing, unreadable, or not a directory |
| `invalid_json` | Request payload is not valid strict JSON |
| `forbidden_field` | Disallowed key in top-level request, `global`, or command |
| `unsupported_version` | Request `version` is not `1` |
| `invalid_command` | Command `cmd` is neither `"query"` nor `"update"` |
| `invalid_config` | Config file missing (when explicit), invalid JSON, or violates config schema |
| `invalid_where` | Empty or unparseable `where` expression |
| `invalid_query` | Invalid `select`, `sort`, `limit`, or `offset` |
| `invalid_ops` | Invalid operation DSL syntax/value/option or overlapping `rename` paths (syntax errors include a 1-based Unicode column) |
| `reserved_field` | Attempt to mutate `_path`, `_dir`, `_name`, or `_format` |
| `missing_filter` | Directory `update` missing both `where` and `"all": true` |
| `io_error` | File/directory discovery, read, or atomic write failure |
| `parse_error` | Target file failed to decode in its format |
| `non_object_root` | Target file top-level value is not an object (in `strict: true` mode) |
| `unsupported_null` | Attempting to write `null` into a TOML file |
| `rename_conflict` | `rename` target already exists and `with overwrite` is omitted |
| `path_conflict` | Traversing through a non-object segment during `update` |
| `file_error` | Other per-file update preparation failure |
| `bootstrap_failed` | Wrapper script failed before invoking `filebase` (download, checksum, OS/arch) |

## Dotted Paths Escaping & Conflicts

- Escape literal dots or backslashes in key names using `\.` and `\\`. Inside JSON requests, backslashes must be JSON-escaped as `\\.` and `\\\\` (for example `"annotations.example\\.com/tag"`).
- In `query` `select`, dotted paths emit flat top-level keys matching the requested path string (preserving escape backslashes, e.g. `"example\\.com/tag"`), not nested objects.
- Other `\x` escapes and empty segments (`a..b`, `.a`, `a.`) are invalid.
- During `set`, `add`, or `rename`, if an intermediate segment is already a non-object (e.g. string, array, number, bool, null), the operation fails for that file with `path_conflict`.

## `ops` DSL

`update.ops` is a required array of strings (an empty array `[]` is allowed as a no-op). Each string contains one operation on one line (embedded `\r` or `\n` fails with `invalid_ops`), and operations run in array order:

```json
{
  "ops": [
    "set status = 'review'",
    "add reviewed = false",
    "unset draft_note",
    "rename owner to maintainer with overwrite"
  ]
}
```

The four actions are `set <path> = <value>`, `add <path> = <value>`, `unset <path>`, and `rename <source> to <target>`. Action keywords (`set`, `add`, `unset`, `rename`, `to`, `with`) and `overwrite` are lowercase, case-sensitive, and require horizontal whitespace (space or tab) separation from adjacent paths, values, or options (e.g., `set 'a' = 1`, not `set'a' = 1`). `with overwrite` is the only supported option and is valid only for `rename`; options cannot repeat and do not accept a value. `rename` rejects ancestor/descendant source and target paths. By default it fails with `rename_conflict` if the destination exists, including when its value is `null`.

Values use strict JSON decimal-number syntax (no leading zeros such as `01`; original precision is preserved), lowercase `true`/`false`/`null`, single- or double-quoted strings, nested arrays, and ordered objects with single- or double-quoted string keys and `:` separators. Trailing commas, duplicate decoded object keys, and unquoted bareword values (other than `true`, `false`, and `null`) are invalid. Strings support `\\`, `\'`, `\"`, `\/`, `\b`, `\f`, `\n`, `\r`, `\t`, and `\uXXXX`; unescaped control characters (`< 0x20`) and unpaired Unicode surrogates are rejected.

Bare paths accept Unicode letters, combining marks, numbers, `_`, `.`, `-`, and `\` (written as `\\` inside JSON strings). Quote a whole path to include spaces or punctuation, or when the path starts with an ASCII digit (`0`–`9`) or `-` followed by an ASCII digit (e.g., `'01'`, `'1.name'`). Quoted paths are decoded as string literals before dotted-path parsing, so a literal dot inside a quoted path needs `\\.` in the DSL string (e.g., `'meta.example\\.com'`, or `"set 'meta.example\\\\.com' = 1"` in JSON). Action keywords such as `to` and `with` may be field names in path positions. Non-array `ops` returns `invalid_arg` at `commands[i].ops`; non-string items return `invalid_arg` at `commands[i].ops[j]`; empty strings and DSL syntax, value, or option errors return `invalid_ops` at `commands[i].ops[j]` with a 1-based Unicode character column. Reserved metadata paths return `reserved_field` at `commands[i].ops[j].path` (or `.from`/`.to` for `rename`). All commands are prevalidated before any file is written, including when a later command contains invalid DSL.

## Advanced Evaluation & Execution Semantics

### `sort` Mixed-Type Ordering

- Mixed types order as `bool < number < string < array < object`.
- Missing values and `null` always sort last.
- Omitting `sort` defaults to `_path` ascending (also used as fallback tiebreaker).

### `where` Literals & Predicate Details

- **Existence predicates (case-sensitive, lowercase)**:
  - `<field> exists`: true when the field path exists (even if its value is `null`).
  - `<field> not exists`: true when the field path is absent (or intermediate value is non-object).
- **Literals**:
  - Strings: `'...'` or `"..."` (supports `\"`, `\'`, `\\`, `\n`, `\t`, etc.)
  - Numbers: JSON-style integers, decimals, scientific notation (compared with arbitrary-precision rational `big.Rat`)
  - Booleans: `true`, `false` (`false < true`)
  - Null: `null`
  - Arrays (for `in`): `[literal, ...]`
- **Comparison rules**:
  - `>`, `>=`, `<`, `<=`: require identical comparable kind (`bool`, `number`, or `string`).
  - `contains`: if field is a string, checks substring with string RHS; if field is an array, checks exact element match (`kind` + `equal`) with literal RHS.
  - `in`: RHS must be an array literal `[...]`; checks exact element match (`kind` + `equal`).

### `ops` Edge Cases

- `set`: If `<path>` already equals `<value>`, records no change.
- `add`: No-op if `<path>` already exists, including when its value is `null`.
- `rename`:
  - No-op if `<source>` and `<target>` resolve to the same path or `<source>` does not exist.
  - Rejects nested overlapping paths (`<source>` is ancestor of `<target>` or vice versa) during validation (`invalid_ops`).
  - Same-parent renames preserve key position; cross-object moves append at destination.

### `update` Staging & Strict Failure Semantics

- Under `"strict": true`, all matched files are decoded and prepared in memory before writing; if any file fails during read, decode, or update preparation, zero files are written to disk (partial writes can only occur if an atomic write itself fails).
- Under `"strict": false`, failing files are skipped while other valid matched files proceed.

## Bootstrap Cache & Environment Overrides

The first bootstrap requires network access unless the binary is already cached under `$XDG_CACHE_HOME/filebase/bin/v<ver>`, `~/.cache/filebase/bin/v<ver>`, or `%LOCALAPPDATA%\filebase\bin\v<ver>`. Both `ensure.sh` and `ensure.ps1` support `FILEBASE_BIN` (point directly to a pre-installed local executable for offline/sandboxed environments) and `FILEBASE_DOWNLOAD_BASE_URL` (override the download mirror base URL).
