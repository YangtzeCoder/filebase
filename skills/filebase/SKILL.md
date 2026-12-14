---
name: filebase
description: 通过 filebase CLI 对单个或批量结构化文本文件（JSON、Markdown Front Matter、YAML 与 TOML）执行查询、计数及安全更新。适用于在结构化文件中筛选、排序、分页、字段投影或修改字段，同时完整保留 Markdown 正文、支持 dry_run 预览与原子写入；不适用于通用源码编辑或不含 Front Matter 的纯文本。
metadata:
  version: "0.3.0"
---

# filebase

`filebase` 将目录树中的 JSON（`.json`）、Markdown Front Matter（`.md`）、YAML（`.yaml`、`.yml`）和 TOML（`.toml`）文件视为逻辑记录，用于对单个或批量文件执行查询与原子更新。

## 调用方式

始终将 `<skill-dir>` 解析为包含本 `SKILL.md` 文件的目录（切勿硬编码安装路径）。在所有平台上均采用两步流程：先运行一次引导脚本获取缓存的二进制路径，再直接调用 `<bin>`。

1. **每个会话引导一次**（若本地尚未缓存，将自动下载与当前版本绑定的二进制文件并进行 SHA-256 校验，返回 `{"status":"ok","version":"...","bin":"..."}`）：
   - **macOS / Linux / Windows (Git Bash / MSYS2)**：
     ```sh
     "<skill-dir>/scripts/ensure.sh"
     ```
   - **Windows (PowerShell)**：
     ```powershell
     powershell -NoProfile -ExecutionPolicy Bypass -File "<skill-dir>\scripts\ensure.ps1"
     ```

2. **直接调用 `<bin>`**：通过 `filebase [-C|--workdir <dir>] exec <json|->` 执行（优先通过 `stdin` 传入 `exec -`；`-C <dir>` / `--workdir <dir>` 为可选项，默认为当前工作目录 `.`，应始终指向**项目根目录**；多集合仓库应在项目根运行并通过 `include` 按集合限定范围，而不是切换到子目录）：
   - **macOS / Linux / Windows (Git Bash / MSYS2)**：
     ```sh
     "<bin>" exec - <<'EOF'
     {"version":1,"commands":[{"cmd":"query","count":true}]}
     EOF
     ```
     也可通过 `-C` / `--workdir` 显式指定目标目录：`"<bin>" -C "<target-dir>" exec - <<'EOF'`。
   - **Windows (PowerShell)**（前置 UTF-8 编码设置，避免 PowerShell 5.1 破坏 `stdin`/`stdout` 中的非 ASCII 字符）：
     ```powershell
     [Console]::OutputEncoding=$OutputEncoding=[Text.Encoding]::UTF8
     @'
     {"version":1,"commands":[{"cmd":"query","count":true}]}
     '@ | & "<bin>" exec -
     ```
     也可通过 `-C` / `--workdir` 显式指定目标目录：`@' ... '@ | & "<bin>" -C "<target-dir>" exec -`。

`exec` 会在读写任何目标文件之前对整个请求和配置进行全量预校验——任意预校验错误都会立即中止且零落盘。始终优先通过 `stdin` 使用 `exec -`，避免使用行内 JSON 参数（尤其是在 Windows PowerShell 中，行内 JSON 参数会剥离 `"`）。

## 快速上手示例

### 1. 筛选、字段投影、排序与分页查询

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

### 2. 仅统计匹配记录数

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

### 3. 预览更新（`dry_run`）

使用 `dry_run` 可在不写入磁盘的情况下查看匹配文件与字段变更详情：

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

若在应用更新前先执行预览，请检查预览结果中的 `status`、`matched` 与 `modified`。在成功的预览响应中，若省略了 `changes`，应视为空变更列表。确认无误后，去掉 `"dry_run": true` 重新执行即可正式写入；如需在写入响应中包含 `changes`，请添加 `"verbose": true`。

### 4. 更新单个文件

所有 `update` 一律要求 `where` 或 `"all": true`。更新单个文件时，通过 `include` 限定文件并配合 `where: "_path = '...'"` 实现（`include` 避免解码无关文件，`where` 满足安全护栏；文件不存在时返回 `matched: 0`；若文件名包含 `[`、`*` 等 glob 字符，可省略 `include` 仅用 `where`）：

```json
{
  "version": 1,
  "commands": [
    {
      "cmd": "update",
      "include": ["notes/todo.json"],
      "where": "_path = 'notes/todo.json'",
      "ops": [
        "set status = 'done'"
      ]
    }
  ]
}
```

### 5. 多命令顺序请求

`commands` 按数组顺序依次执行。在 `"strict": true` 模式下，若 `query` 失败、`update` 失败，或发生目录发现 `io_error`，执行会立即中止，其余未执行的命令将标记为 `"status": "skipped"`。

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

## 安全规则

- **按需选择是否预览**：当用户明确要求先看变更再应用，或预览有助于核实更新范围与影响（例如大范围批量修改或筛选条件不确定）时，先使用 `dry_run`；对于范围明确且低风险的更新，若预览价值不大可直接执行。
- **绝不擅自猜测 `"all": true`**：`update` 若未指定 `where` 将被拒绝（`missing_filter`）。仅当用户明确意图修改匹配范围中的所有文件时，才可传入 `"all": true`。
- **写回行为**：未发生逻辑变更的文件绝不会重写磁盘。对于 `.md` 文件，Markdown 正文会逐字节完整保留；当文件确实发生变更时，重写后的 JSON、YAML、TOML 及 Front Matter 区块会移除注释及手工排版空行/缩进。

## `exec` 请求结构

顶层请求格式：`{"version": 1, "global": {}, "commands": [ ... ]}`（`version` 必填且必须为 `1`；`global` 可选；`commands` 为必填的非空数组；出现未知顶层键将返回 `forbidden_field` 错误）。

| 字段 | 类型 | 作用域 | 说明 |
| :--- | :--- | :--- | :--- |
| `cmd` | `"query"` \| `"update"` | `query`, `update`（必填） | 命令类型 |
| `format` | `"all"` \| `"json"` \| `"md"` \| `"yaml"` \| `"toml"` | `global`, `query`, `update` | 默认为 `"all"`；`"md"` 匹配 `_format: "md-frontmatter"` |
| `include` | `string[]` | `global`, `query`, `update` | 针对相对 `--workdir` 的 POSIX `_path` 匹配的 doublestar glob 规则 |
| `exclude` | `string[]` | `global`, `query`, `update` | 针对相对 `--workdir` 的 POSIX `_path` 匹配的 doublestar glob 规则 |
| `max_depth` | 整数 `>= 1` | `global`, `query`, `update` | 相对于 `--workdir` 的目录遍历深度（`1` 表示仅限直接子文件） |
| `strict` | 布尔值 | `global`, `query`, `update` | 遇到首个文件错误即中止（默认为 `false`） |
| `config` | 非空字符串 | `global`, `query`, `update` | 显式指定的配置文件 JSON 路径 |
| `no_config` | 布尔值 | `global`, `query`, `update` | 禁用读取 `.filebase/config.json` |
| `verbose` | 布尔值 | `global`, `query`, `update` | 在实际 `update` 写入响应中包含 `changes`（`query` 可接受但无效果） |
| `where` | 字符串 \| `string[]` | `query`, `update` | 数组元素之间以 `AND` 连接；`update` 除非设置 `"all": true` 否则必填 |
| `select` | `string[]` | `query`, `global.query` | 缺失字段输出 `null`；点分路径扁平输出（如 `{"meta.x": ...}`）；省略时返回文档字段 + `_path` + `_format` |
| `sort` | `string[]` | `query`, `global.query` | `-` 降序 / `+` 或无前缀升序；缺失或 `null` 排在最后；默认及并列兜底排序为 `_path` 升序 |
| `limit` | 整数 `>= 0` | `query`, `global.query` | `offset` 之后最多返回的记录数 |
| `offset` | 整数 `>= 0` | 仅 `query` | 在应用 `limit` 前跳过的记录数 |
| `count` | 布尔值 | 仅 `query` | 若为 `true`，省略 `records` 与 `returned`，仅返回 `total` |
| `ops` | `string[]` | 仅 `update`（必填） | 有序变更 DSL 操作列表（`set`、`add`、`unset`、`rename`）；详见 [`references/exec-reference.md`](references/exec-reference.md) |
| `all` | 布尔值 | 仅 `update` | 不使用 `where` 更新时必须显式设为 `true` |
| `dry_run` | 布尔值 | `update`, `global` | 预览 `update` 而不落盘。即使 `verbose` 为 `false`，也会为拟修改的文件输出 `changes`；当 `modified` 为 `0` 时省略 `changes`。 |

- 未知字段或超出作用域的字段会被拒绝（`forbidden_field`）。
- 在 `global` 中，`select`、`sort` 与 `limit` 必须嵌套在 `global.query` 下（例如 `{"global":{"query":{"limit":20}}}`）。
- 合并优先级（从高到低）：命令级字段 > `global` > `.filebase/config.json` > 内置默认值（数组字段采用整体覆盖而非追加合并）。

## 核心语法与规则

- **内置只读元字段**：`_path`（POSIX 相对路径）、`_dir`、`_name`、`_format`（`"json"`、`"md-frontmatter"`、`"yaml"`、`"toml"`）。文件发现的 `format` 过滤条件使用 `"md"`（而非 `"md-frontmatter"`）。省略 `select` 时返回文档字段以及 `_path` 和 `_format`（不含 `_dir` 和 `_name`）。这四个字段均为只读，不能作为 `ops` 的修改目标（`reserved_field`）。
- **文件发现**：支持 `.json`、`.md`、`.yaml`、`.yml` 和 `.toml`（不区分大小写）。扫描时跳过符号链接，永久排除 `.filebase/`，且除非被 `include` 显式匹配，否则跳过 `.git` 和 `node_modules`。匹配整树 `exclude` 模式（如 `dir/**`）的目录会在遍历时直接剪枝跳过。若 `--workdir` 路径经过作为符号链接的父目录，请核实解析后的实际目标路径。
- **点分路径**：各层级以 `.` 分隔（例如 `meta.author.name`）。`set` 和 `add` 会自动创建缺失的中间对象（字面 `.` / `\` 的转义及 `path_conflict` 说明见 [`references/exec-reference.md`](references/exec-reference.md)）。
- **`where` 表达式**：
  - **标识符限制**：`where` 中的字段路径仅匹配 `[A-Za-z_][A-Za-z0-9_.\\]*`。包含 `-`、`/`、非 ASCII 字符或以数字开头的键名会导致 `invalid_where`（尽管这些键名在 `select` 和 `ops` 中可用）；此类情况可不带 `where` 仅用 `select` 查询并在调用端过滤。
  - **区分大小写的操作符**：布尔组合词必须为**全大写**（`OR`、`AND`、`NOT`，优先级 `NOT` > `AND` > `OR`，支持 `(...)`）；词法谓词必须为**全小写**（`exists`、`not exists`、`contains`、`in`，以及 `=`、`!=`、`>`、`>=`、`<=`、`<`）。
  - **严格类型语义（不做隐式类型强转）**：缺失字段在所有二元比较中均求值为 `false`。`=` 与 `!=` 要求左右两侧值类型完全一致（`"1" = 1` 与 `"1" != 1` 结果均为 `false`；当 `field` 缺失或类型不同时，`field != 'x'` 为 `false`，而 `NOT field = 'x'` 为 `true`）。
- **`ops` 操作**（按数组顺序对每份匹配文档依次求值）：
  - `"set <path> = <value>"` — 自动创建缺失的中间对象；若目标已存在则覆盖。
  - `"add <path> = <value>"` — 仅当 `<path>` 当前不存在时写入；若已存在则为空操作（即使既有值为 `null` 也保持不变）。
  - `"unset <path>"` — 若 `<path>` 存在则移除；否则为空操作。
  - `"rename <source> to <target> [with overwrite]"` — 若目标已存在（包括其值为 `null`）且未指定 `with overwrite`，则返回 `rename_conflict` 错误。
  - 每条操作均为单行 DSL 字符串，使用小写、空格分隔的关键字。值采用类 JSON 字面量（单引号或双引号字符串、精确十进制数字、`true`/`false`/`null`、嵌套数组以及有序对象）。路径包含空格或标点符号时须加引号；字面点号/反斜杠的转义规则见 [`references/exec-reference.md`](references/exec-reference.md)。无效操作会返回 `invalid_ops`，并附带从 1 开始计数的 Unicode 字符列号。
  - 当路径以 ASCII 数字（`0`–`9`）或负号后接 ASCII 数字开头时，必须给路径加引号。例如在 `ops` 中应写为 `"set '01' = 2"` 或 `"set '1.name' = 2"`。
  - 向 `.toml` 文件写入 `null` 会返回 `unsupported_null` 错误。未产生实际变更的文件计入 `unchanged`，绝不写入磁盘。

## 输出契约

- 除 `help` / `--help` 外，每次调用均向 `stdout` 输出单行紧凑 JSON（`"status": "ok"` 对应退出码 `0`，`"status": "failed"` 对应退出码 `1`），且 `stderr` 保持静默（`filebase --version` 输出 `{"status":"ok","version":"..."}`）。务必检查 `status` 与 `errors[].code`。
- 在 `"strict": false` 模式下，若 `query` 或 `update` 期间有任意单文件失败，该命令的 `status` 和顶层 `status` 都会变为 `"failed"`（退出码 `1`），同时仍会返回其余有效文件的 `records`/`total` 或 `matched`/`modified`，并在每条文件级错误的 `errors[].at` 中标注出错文件的 `_path`。

## 参考文档

仅在需要时查阅以下文档：
- [`references/exec-reference.md`](references/exec-reference.md) — 完整 `exec` 响应结构、全部错误码、点分路径转义（`\\.` / `\\\\`）、`where`/`ops`/`sort` 边界情况、`strict` 暂存与失败语义，以及引导缓存与环境变量覆盖。
- [`references/formats-and-discovery.md`](references/formats-and-discovery.md) — 文件发现与 glob 过滤规则，以及各格式（JSON、Markdown、YAML、TOML）的编解码与写回行为。
- [`references/config.md`](references/config.md) — `filebase config` 子命令、`.filebase/config.json` 允许/禁止的键、路径解析与合并优先级。
