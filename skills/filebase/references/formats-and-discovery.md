# File Discovery & Format Codecs

## File Discovery & Filtering

- **Supported extensions** (case-insensitive): `.json`, `.md`, `.yaml`, `.yml`, `.toml`.
- **`format` filter vs `_format` field**:
  - Filter `"all"` matches all supported extensions.
  - Filter `"md"` matches `.md` files, whose `_format` metadata is `"md-frontmatter"`.
  - Filters `"json"`, `"yaml"`, `"toml"` match `_format` `"json"`, `"yaml"`, `"toml"`.
- **Excluded paths**:
  - `.filebase/` (and any path inside `.filebase`) is permanently excluded.
  - `.git` and `node_modules` directories are skipped by default unless explicitly targeted by an `include` glob pattern.
  - Directory scans skip symbolic link entries, including those matched by `include`.
- **Explicit `root`**: Pass a regular file or directory; passing a symbolic link directly as `root` fails with `invalid_arg` (at `commands[i].root`). A path can still resolve through symbolic links in its parent directories; if a path goes through a linked parent, verify the resolved target and use that path for an update.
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
