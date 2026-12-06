# `exec` Protocol Reference

`filebase [-C|--workdir <dir>] exec <json|->` validates the entire request and config before touching any target file. Any pre-validation error aborts with zero disk writes.

## Top-Level Request

```json
{
  "version": 1,
  "global": {},
  "commands": [ ... ]
}
```

- `version` (required, integer): Must be `1`.
- `global` (optional, object): Shared defaults merged below each command.
- `commands` (required, non-empty array of objects): Executed sequentially.
- Unknown top-level keys are rejected (`forbidden_field`).

### Allowed `global` Fields

| Field | Type | Notes |
| :--- | :--- | :--- |
| `root` | non-empty string | Directory or single file (resolved relative to `--workdir`) |
| `format` | `"all"` \| `"json"` \| `"md"` \| `"yaml"` \| `"toml"` | Default `"all"` |
| `include` | `string[]` | Doublestar globs matched against `_path` |
| `exclude` | `string[]` | Doublestar globs matched against `_path` |
| `max_depth` | positive integer (`>= 1`) | Directory traversal depth (`1` = direct children only) |
| `strict` | boolean | Abort on first file error (`false` by default) |
| `config` | non-empty string | Explicit path to config JSON file |
| `no_config` | boolean | Disable reading `.filebase/config.json` |
| `dry_run` | boolean | Default for `update` commands |
| `verbose` | boolean | Default for `update` commands (`changes` emitted even on real write) |
| `query` | object | May only contain `select` (`string[]`), `sort` (`string[]`), `limit` (`>= 0`) |

Forbidden in `global`: `where`, `ops`, `all`, `cmd`, `offset`, `count`, `global.query.where`, `global.query.offset`, `global.query.count`.

## Command Schemas

### `cmd: "query"`

| Field | Type | Default / Behavior |
| :--- | :--- | :--- |
| `cmd` | `"query"` | Required |
| `root`, `format`, `include`, `exclude`, `max_depth`, `strict`, `config`, `no_config`, `verbose` | see `global` | Inherited from `global` / config if omitted |
| `where` | string or `string[]` | Array elements are `AND`-joined |
| `select` | `string[]` | Missing fields serialize as `null`. If omitted, returns document fields + `_path` + `_format` (without `_dir`, `_name`) |
| `sort` | `string[]` | Prefix `-` descending, optional `+` or none ascending; missing/`null` last; fallback tiebreaker `_path` asc |
| `limit` | integer `>= 0` | Max records returned after `offset` |
| `offset` | integer `>= 0` | Records skipped before `limit` |
| `count` | boolean | If `true`, omits `records` and `returned` and returns only `total` |

### `cmd: "update"`

| Field | Type | Default / Behavior |
| :--- | :--- | :--- |
| `cmd` | `"update"` | Required |
| `root`, `format`, `include`, `exclude`, `max_depth`, `strict`, `config`, `no_config`, `dry_run`, `verbose` | see `global` | Inherited from `global` / config if omitted |
| `where` | string or `string[]` | Required for directory `root` unless `"all": true` |
| `all` | boolean | Must be `true` to update a directory without `where`; cannot be set in `global` |
| `ops` | array of operation objects | Required; evaluated in order per matched file |

Note: If `dry_run` is `true`, field-level `changes` are always returned (even if `verbose` is `false`).

## `where` Grammar & Evaluation

- **Boolean combinators (UPPERCASE)**: `OR`, `AND`, `NOT`, parentheses `( ... )`. Precedence: `NOT` > `AND` > `OR`.
- **Unary existence predicates (lowercase)**:
  - `<field> exists`: true when the field path exists (even if its value is `null`).
  - `<field> not exists`: true when the field path is absent (or intermediate value is non-object).
- **Binary comparison operators**: `=`, `!=`, `>`, `>=`, `<`, `<=`, `contains`, `in`.
- **Literals**:
  - Strings: `'...'` or `"..."` (supports `\"`, `\'`, `\\`, `\n`, `\t`, etc.)
  - Numbers: JSON-style integers, decimals, scientific notation (compared with arbitrary-precision rational `big.Rat`)
  - Booleans: `true`, `false` (`false < true`)
  - Null: `null`
  - Arrays (for `in`): `[literal, ...]`
- **Strict type rules**:
  - Missing field: all binary comparisons return `false`.
  - `=` and `!=`: require identical value kind (`"1" != 1` is `false`; `1 != 2` is `true`).
  - `>`, `>=`, `<`, `<=`: require identical comparable kind (`bool`, `number`, or `string`).
  - `contains`: if field is a string, checks substring with string RHS; if field is an array, checks exact element match (`kind` + `equal`) with literal RHS.
  - `in`: RHS must be an array literal `[...]`; checks exact element match (`kind` + `equal`).

## Dotted Paths & Escaping

- Segments are separated by `.` (e.g. `meta.author.name`).
- Escape literal dots or backslashes in key names using `\.` and `\\` (for example `annotations.example\.com/tag`). Other `\x` escapes and empty segments (`a..b`, `.a`, `a.`) are invalid.
- `set` and `add` create missing intermediate objects automatically. If an intermediate segment is already a non-object (e.g. string, array, number, bool, null), the operation fails for that file with `path_conflict`.

## `ops` Semantics

Operations run sequentially on each matched document:

1. `{"op":"set","path":"<p>","value":<any>}`
   - Sets `<p>` to `<value>`. If `<p>` already equals `<value>`, records no change.
2. `{"op":"add","path":"<p>","value":<any>}`
   - Sets `<p>` only if `<p>` does not currently exist; otherwise no-op.
3. `{"op":"unset","path":"<p>"}`
   - Removes `<p>` if it exists; otherwise no-op.
4. `{"op":"rename","from":"<p1>","to":"<p2>","overwrite":false}`
   - No-op if `from` and `to` resolve to the same path or `from` does not exist.
   - Rejects nested overlapping paths (`from` is ancestor of `to` or vice versa) during validation (`invalid_ops`).
   - Same-parent renames preserve key position; cross-object moves append at destination.
   - Fails with `rename_conflict` if `to` already exists and `overwrite` is false/omitted.
5. **Reserved meta fields**: `_path`, `_dir`, `_name`, `_format` cannot be targeted by `path`, `from`, or `to` (`reserved_field`).

No-op files (where resulting data equals original data) are counted in `unchanged` and never written to disk.

## Response Schemas

All output is single-line compact JSON on `stdout` (`stderr` silent):

### Success / Partial Failure / Execution Response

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
| `invalid_arg` | Invalid CLI arguments, flags, missing required fields, or invalid field type |
| `invalid_workdir` | `--workdir` / `-C` missing, unreadable, or not a directory |
| `invalid_json` | Request payload is not valid strict JSON |
| `forbidden_field` | Disallowed key in top-level request, `global`, command, or `ops` item |
| `unsupported_version` | Request `version` is not `1` |
| `invalid_command` | Command `cmd` is neither `"query"` nor `"update"` |
| `invalid_config` | Config file missing (when explicit), invalid JSON, or violates config schema |
| `invalid_where` | Empty or unparseable `where` expression |
| `invalid_query` | Invalid `select`, `sort`, `limit`, or `offset` |
| `invalid_ops` | Invalid operation shape or overlapping `rename` `from`/`to` |
| `reserved_field` | Attempt to mutate `_path`, `_dir`, `_name`, or `_format` |
| `missing_filter` | Directory `update` missing both `where` and `"all": true` |
| `io_error` | File/directory discovery, read, or atomic write failure |
| `parse_error` | Target file failed to decode in its format |
| `non_object_root` | Target file top-level value is not an object (in `strict: true` mode) |
| `unsupported_null` | Attempting to write `null` into a TOML file |
| `rename_conflict` | `rename` target already exists with `overwrite: false` |
| `path_conflict` | Traversing through a non-object segment during `update` |
| `file_error` | Other per-file update preparation failure |
| `bootstrap_failed` | Wrapper script failed before invoking `filebase` (download, checksum, OS/arch) |
