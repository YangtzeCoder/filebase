# filebase exec 参考文档

## 响应结构

### 执行响应

```json
{
  "status": "ok",
  "results": [ ... ]
}
```

- `query` 结果对象：
  - `cmd`：`"query"`
  - `status`：`"ok"` | `"failed"`
  - `total`：整数（分页前的总匹配数）
  - `returned`：整数（与 `total` 相等或 `count: true` 时省略）
  - `records`：对象数组（`count: true` 时省略）
  - `errors`：`Error` 对象数组（当发生非 strict 模式下的单文件错误，或 strict 模式 / 文件发现失败时出现）
- `update` 结果对象：
  - `cmd`：`"update"`
  - `status`：`"ok"` | `"failed"`
  - `dry_run`：`true`（为 `false` 时省略）
  - `matched`：整数
  - `modified`：整数
  - `unchanged`：整数（为 `0` 时省略）
  - `failed`：整数（为 `0` 时省略）
  - `changes`：`[{"path":"...","ops":[{"op":"...","path":"...","from":"...","to":"...","old":...,"new":...}]}]`（当 `dry_run` 或 `verbose` 为 `true` 且存在变更时包含）
  - `errors`：`Error` 对象数组（为空时省略）
- 已跳过的命令对象（位于此前已触发中止的失败之后）：
  - `{"cmd":"query|update","status":"skipped"}`

### 预校验 / 引导错误响应

```json
{
  "status": "failed",
  "errors": [{"code":"...","at":"...","msg":"..."}]
}
```

## 错误码

| 错误码 | 含义 |
| :--- | :--- |
| `invalid_arg` | 无效的 CLI 参数或选项、缺少必填字段、字段类型错误（包括非字符串类型的 `ops` 项，定位在 `"commands[i].ops[j]"`），或 `root` 不存在、不可访问、为符号链接或既非普通文件也非目录（`at`：`"commands[i].root"`） |
| `invalid_workdir` | `--workdir` / `-C` 不存在、不可读或不是目录 |
| `invalid_json` | 请求载荷不是合法的严格 JSON |
| `forbidden_field` | 顶层请求、`global` 或命令中存在不允许的键 |
| `unsupported_version` | 请求 `version` 不等于 `1` |
| `invalid_command` | 命令 `cmd` 既不是 `"query"` 也不是 `"update"` |
| `invalid_config` | 配置文件不存在（显式指定时）、JSON 无效或违反配置模式校验 |
| `invalid_where` | `where` 表达式为空或无法解析 |
| `invalid_query` | 无效的 `select`、`sort`、`limit` 或 `offset` |
| `invalid_ops` | 操作 DSL 语法/值/选项无效，或 `rename` 路径存在包含重叠（语法错误会包含从 1 开始计数的 Unicode 字符列号） |
| `reserved_field` | 试图修改 `_path`、`_dir`、`_name` 或 `_format` |
| `missing_filter` | 目录级 `update` 同时缺少 `where` 与 `"all": true` |
| `io_error` | 文件/目录发现、读取或原子写入失败 |
| `parse_error` | 目标文件按其所属格式解码失败 |
| `non_object_root` | 目标文件顶层值不是对象（仅在 `strict: true` 模式下报错） |
| `unsupported_null` | 试图向 TOML 文件写入 `null` |
| `rename_conflict` | `rename` 目标路径已存在且未指定 `with overwrite` |
| `path_conflict` | 在 `update` 期间穿透了非对象类型的中间路径段 |
| `file_error` | 其他单文件更新准备阶段的失败 |
| `bootstrap_failed` | 引导脚本在调用 `filebase` 之前失败（下载、校验和或系统/架构不支持） |

## 点分路径转义与冲突

- 键名中的字面点号或反斜杠须使用 `\.` 和 `\\` 转义。在 JSON 请求体中，反斜杠必须按 JSON 规则进一步转义为 `\\.` 和 `\\\\`（例如 `"annotations.example\\.com/tag"`）。
- 在 `query` 的 `select` 中，点分路径会输出与所请求路径字符串完全一致的扁平顶层键（保留转义反斜杠，例如 `"example\\.com/tag"`），而非嵌套对象。
- 其他 `\x` 转义及空路径段（如 `a..b`、`.a`、`a.`）均无效。
- 在 `set`、`add` 或 `rename` 期间，若某个中间路径段已经是非对象值（例如字符串、数组、数字、布尔值、null），该文件的操作将以 `path_conflict` 失败。

## `ops` DSL

`update.ops` 是必填的字符串数组（允许传入空数组 `[]` 作为空操作）。每个字符串包含单行内的单个操作（内嵌 `\r` 或 `\n` 会导致 `invalid_ops`），并按数组顺序依次执行：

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

四种操作分别是 `set <path> = <value>`、`add <path> = <value>`、`unset <path>` 与 `rename <source> to <target>`。操作关键字（`set`、`add`、`unset`、`rename`、`to`、`with`）及 `overwrite` 均为小写且区分大小写，并与相邻的路径、值或选项之间必须以水平空白符（空格或制表符）分隔（例如 `set 'a' = 1`，不能写成 `set'a' = 1`）。`with overwrite` 是唯一受支持的选项且仅可用于 `rename`；选项不可重复，也不接受参数值。`rename` 禁止源路径与目标路径存在祖先/后代包含关系；默认情况下，若目标路径已存在（包括其值为 `null`），将返回 `rename_conflict` 错误。

值采用严格 JSON 十进制数字语法（不允许前导零如 `01`，保留原始精度）、小写 `true`/`false`/`null`、单引号或双引号字符串、嵌套数组，以及使用单引号或双引号字符串键和 `:` 分隔符的有序对象。尾随逗号、解码后重复的对象键以及未加引号的裸词值（`true`、`false`、`null` 除外）均无效。字符串支持 `\\`、`\'`、`\"`、`\/`、`\b`、`\f`、`\n`、`\r`、`\t` 与 `\uXXXX`；未转义的控制字符（`< 0x20`）和不成对的 Unicode 代理项会被拒绝。

裸路径支持 Unicode 字母、组合标记、数字、`_`、`.`、`-` 与 `\`（在 JSON 字符串中写作 `\\`）。若路径包含空格或标点符号，或以 ASCII 数字（`0`–`9`）或 `-` 后接 ASCII 数字开头（例如 `'01'`、`'1.name'`），则必须为整个路径加上引号。带引号的路径会先按字符串字面量解码，再进行点分路径解析，因此引号路径中的字面点号在 DSL 字符串中需写作 `\\.`（例如 `'meta.example\\.com'`，在 JSON 中则写作 `"set 'meta.example\\\\.com' = 1"`）。`to` 和 `with` 等动作关键字在路径位置上可用作字段名。若 `ops` 非数组，在 `commands[i].ops` 处返回 `invalid_arg`；若数组项非字符串，在 `commands[i].ops[j]` 处返回 `invalid_arg`；空字符串以及 DSL 语法、值或选项错误会在 `commands[i].ops[j]` 处返回 `invalid_ops`，并附带从 1 开始计数的 Unicode 字符列号。保留元字段路径会在 `commands[i].ops[j].path`（或 `rename` 的 `.from`/`.to`）处返回 `reserved_field`。在写入任何文件之前会对所有命令进行全量预校验，即使后续命令中包含无效 DSL 也会中止并零落盘。

## 进阶求值与执行语义

### `sort` 混合类型排序

- 混合类型按 `bool < number < string < array < object` 顺序排列。
- 缺失值与 `null` 始终排在最后。
- 省略 `sort` 时默认按 `_path` 升序排列（同时作为多字段并列时的兜底排序依据）。

### `where` 字面量与谓词细节

- **存在性谓词（区分大小写，全小写）**：
  - `<field> exists`：当字段路径存在时为真（即使其值为 `null`）。
  - `<field> not exists`：当字段路径不存在时为真（或中间路径值不是对象）。
- **字面量**：
  - 字符串：`'...'` 或 `"..."`（支持 `\"`、`\'`、`\\`、`\n`、`\t` 等）
  - 数字：JSON 风格的整数、小数、科学计数法（使用任意精度有理数 `big.Rat` 进行比较）
  - 布尔值：`true`、`false`（`false < true`）
  - Null：`null`
  - 数组（用于 `in`）：`[literal, ...]`
- **比较规则**：
  - `>`、`>=`、`<`、`<=`：要求两侧为相同的可比较类型（`bool`、`number` 或 `string`）。
  - `contains`：若字段为字符串，检查右侧字符串是否为其子串；若字段为数组，检查是否存在类型与值完全一致（`kind` + `equal`）的元素匹配右侧字面量。
  - `in`：右侧必须为数组字面量 `[...]`；检查字段值是否与数组中任一元素类型与值完全一致（`kind` + `equal`）。

### `ops` 边界情况

- `set`：若 `<path>` 的当前值已等于 `<value>`，则不记录变更。
- `add`：若 `<path>` 已存在（包括其值为 `null`），则为空操作。
- `rename`：
  - 若 `<source>` 与 `<target>` 解析为同一路径，或 `<source>` 不存在，则为空操作。
  - 在校验阶段即拒绝嵌套重叠路径（`<source>` 是 `<target>` 的祖先或反之），返回 `invalid_ops`。
  - 同级父对象内的重命名会保留原有键位置；跨对象移动则追加到目标对象末尾。

### `update` 暂存与 `strict` 失败语义

- 在 `"strict": true` 模式下，所有匹配文件会先在内存中完成解码与更新准备，再执行写盘；若任意文件在读取、解码或更新准备阶段失败，则零文件写入磁盘（仅当原子写入本身失败时才可能发生部分写入）。
- 在 `"strict": false` 模式下，失败的文件会被跳过，其余有效匹配文件继续执行。

## 引导缓存与环境变量覆盖

首次引导需要网络连接，除非二进制文件已提前缓存在 `$XDG_CACHE_HOME/filebase/bin/v<ver>`、`~/.cache/filebase/bin/v<ver>` 或 `%LOCALAPPDATA%\filebase\bin\v<ver>`。`ensure.sh` 与 `ensure.ps1` 均支持设置 `FILEBASE_BIN`（在离线或沙盒环境中直接指向预安装的本地可执行文件）和 `FILEBASE_DOWNLOAD_BASE_URL`（覆盖下载镜像基础 URL）。
