# `config` 子命令与 `.filebase/config.json`

## `config` 子命令

`config` 用于管理 `.filebase/config.json`（或通过 `--config <path>` 显式指定的配置文件），并遵循同样的单行 JSON `stdout` 输出契约。

全局参数 `-C <dir>` / `--workdir <dir>` 需置于 `config` 之前，用于指定项目根目录。`config` 还支持持久参数 `--config <path>`。

- `filebase config show`
  - 返回 `{"status":"ok","path":"...","exists":true|false,"config":{...}}`。
- `filebase config get <key>`
  - 支持点分键名（例如 `query.limit`）。
  - 返回 `{"status":"ok","path":"...","key":"...","exists":true|false,"value":...}`。
- `filebase config set <key>=<value>... [--dry-run] [--verbose]`
  - 优先将 `<value>` 按 JSON 解析（例如 `true`、`10`、`["md"]`）；若不是合法 JSON，则按字符串存储。
  - 在原子写入前会先全量校验所有键与值。
  - 返回 `{"status":"ok","dry_run":...,"path":"...","changed":true|false,"changes":[...]}`。
- `filebase config unset <key>... [--dry-run] [--verbose]`
  - 移除一个或多个允许的配置键（若移除后 `query` 对象变空，会自动清理空 `query` 对象）。

## 允许与禁止的配置键

- **允许的顶层键**：`format`、`include`、`exclude`、`max_depth`、`strict`、`verbose`
- **允许的嵌套 `query` 键**：`query.select`、`query.sort`、`query.limit`
- **禁止的键**：`where`、`ops`、`all`、`dry_run`、`config`、`no_config`、`query.where`、`query.offset`、`query.count`（以及 `global` 中禁止的 `root`）

## 配置路径解析

1. 若显式提供了 `config` / `--config`，则必须存在该精确路径（文件缺失将返回 `invalid_config`）。
2. 否则固定解析 `<workdir>/.filebase/config.json`（默认 `--workdir` 为 `.`）。默认配置文件不存在时视为空配置 `{}`（`exists: false`）。
3. 在 `exec` 中设置 `"no_config": true`（可在 `global` 或单条命令中设置）将跳过加载任何配置文件。

## 多集合仓库最佳实践

- **项目根唯一配置**：仅在项目根目录维护唯一一份 `.filebase/config.json`，在其中集中设置工作区级 `exclude`（如 `["skills/**", ".agents/**", "workspace/**"]`）和通用运行选项（如 `strict`、`verbose`）。
- **通过 `include` 划分集合**：日常始终在项目根目录（或 `-C <项目根>`）执行 `filebase`，在每次 `exec` 请求中用 `include`（如 `"include": ["tests/**/*.md"]`）限定目标集合，确保根级 `exclude` 始终生效且返回的 `_path` 统一相对于项目根。

## 合并优先级（从高到低）

1. 命令级字段
2. `global` 字段（对于 `query`，包含 `global.query.{select,sort,limit}`）
3. `.filebase/config.json` 字段（对于 `query`，包含 `query.{select,sort,limit}`）
4. 内置默认值（`format: "all"`、`strict: false`、`verbose: false`、`dry_run: false`）

注：数组字段（`include`、`exclude`、`select`、`sort`）由高优先级层整体替换覆盖，而非拼接合并。
