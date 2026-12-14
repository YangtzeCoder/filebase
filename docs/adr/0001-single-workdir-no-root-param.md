# Single Workspace Anchor Without a root Parameter

We removed `config --root` and `exec` `root` (`global.root` and `commands[i].root`), kept `-C`/`--workdir` as the sole Workspace anchor and path coordinate base, and chose not to introduce a `collections` configuration schema. Multi-collection repositories are managed via a single project-root `.filebase/config.json` (for workspace-level `exclude` and defaults) together with per-command `include` path patterns.

## Considered Options

- **Named `collections` in root `.filebase/config.json`**: Gives a built-in collection map, but adds schema complexity, dual path coordinate systems (workspace-relative vs collection-relative), inheritance edge cases, and extra CLI/protocol surface.
- **Decouple `exec` `root` from config lookup while keeping `root`**: Loading root `.filebase/config.json` while shifting the scan root to a subdirectory causes root-level `include`/`exclude` globs to mismatch subdirectory-relative paths unless dual-domain glob matching is added.
- **Keep single `--workdir` anchor and remove `root` (chosen)**: Eliminates coordinate-system mismatches and scattered configs with zero new schema; directory pruning on `exclude` ensures root-level scanning stays fast.

## Consequences

- Breaking CLI/protocol change: `global.root` and `commands[i].root` now fail pre-validation with `forbidden_field`, `config --root` fails with `invalid_arg`, and all `update` commands unconditionally require `where` or `"all": true`.
- Single-file updates use `include` paired with `where: "_path = '...'"`, keeping one uniform safety rule for all updates.
- The `exec` JSON protocol stays at `"version": 1` (pre-1.0, breaking changes documented for `v0.3.0`).
