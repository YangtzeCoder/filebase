# filebase 输出规范（OUTPUT_SPEC）

本文档定义 `filebase`（v0.1）面向 AI Agent 的标准输出契约，覆盖成功、失败与未执行场景。对 [PRD.md](./PRD.md) 中偏冗长的响应结构做了刻意精简，以降低解析复杂度与 token 消耗；所有规则以本文档为准。

---

## 1. 核心原则（Agent-First 精简契约）

1. **运行时单行紧凑 JSON（`stdout`）**：程序运行时 `stdout` 固定输出单行紧凑 JSON（无缩进、无多余空格、UTF-8 原样保留非 ASCII 不做 `\uXXXX` 转义、末尾单 `\n`），最大化节省 token。唯一例外：显式帮助请求（`--help` / `-h` 与合法主题的 `help` 子命令）输出精简纯文本。*（本文档所有 JSON 示例为便于阅读采用 2 空格格式化展示。）*
2. **`stderr` 静默**：所有可预期错误全部进入 `stdout` JSON，`stderr` 不输出任何内容，避免 `2>&1` 合并捕获破坏 JSON 解析（仅进程未捕获 panic/crash 时写 `stderr`）。
3. **三态模型，无 `warnings`**：
   - 每个操作只有三种终态：**成功（`"ok"`）**、**失败（`"failed"`）**、**未执行（`"skipped"`）**。
   - 顶层 `status` 仅取 `"ok"` 或 `"failed"`，与退出码严格一一对应：
     - Exit `0` ⇔ 顶层 `"status": "ok"`
     - Exit `1` ⇔ 顶层 `"status": "failed"`（此时必存在非空 `errors`，位于顶层或失败的 `results[i]` 中）
   - `exec` 流水线中每条命令的 `status` 取 `"ok"` | `"failed"` | `"skipped"`（仅前序命令因致命错误或 `strict: true` 中止时，后续未执行命令标记 `"skipped"`）。
   - **不设 `warnings`**：顶层非对象 JSON/YAML、多文档 YAML 在默认（非 `strict`）模式下与无 Front Matter 的 `.md` 及杂项文件一致，静默忽略；在 `strict: true` 模式下直接记入 `errors` 使命令 `failed` 并中止。
4. **省略默认值与空集合（`omitempty`）**：
   - 空数组一律省略：`errors`、`changes`
   - 默认布尔值一律省略：`dry_run: false`
   - 非主统计项为 `0` 时省略：`unchanged: 0`、`failed: 0`
5. **默认仅输出统计，明细按需开启（`verbose`）**：
   - 变更类操作（`exec` 下的 `update`、`config set`/`unset`）支持可选参数 `verbose` / `--verbose`（`exec` 中支持 `global` 与命令级配置，遵循既有优先级），**默认 `false`**，且不在响应 JSON 中回显。
   - 默认（`verbose: false`）实盘执行时**仅返回统计/汇总字段**，省略成功明细（`changes`）。
   - 显式开启 `verbose: true` / `--verbose`，或预览模式 `dry_run: true` / `--dry-run` 时，输出变更明细（`changes`）；所有失败项始终输出在 `errors`。
   - 即使开启 `verbose: true`，`update` 仍不列出 `unchanged` 文件明细，`update` 的 `ops` 仍跳过 no-op 操作。
6. **执行前拦截与执行期隔离一眼可辨**：
   - CLI 参数、`-C`/`--workdir`、配置文件、`exec` 全量预校验失败时，顶层仅输出 `{"status": "failed", "errors": [...]}`（无 `results` 或变更统计），明确保证**全部未执行、零文件落盘**。
   - 执行期单文件错误或 `strict` 中止时，保留命令结果结构（含统计计数，开启 `verbose`/`dry_run` 时含 `changes`）与 `errors`，未执行的后续命令明确标为 `"status": "skipped"`。
7. **路径统一 POSIX `/`**：所有 `_path`、`_dir`、`path`、`at` 中的相对路径跨平台统一使用 `/`。

---

## 2. 通用数据结构

### 2.1 `Error`（统一错误结构）

每条错误固定包含 2~3 个字段：

```json
{
  "code": "<snake_case>",
  "at": "<locator>",
  "msg": "<single-line reason>"
}
```

- `code`（`string`，必填）：`snake_case` 格式的机器可读错误标识；当前阶段不预定义标准码表，具体取值由实现按需决定（下文错误示例中的 `code` 仅作参考）。
- `at`（`string`，可选）：精确定位符：
  - 数据文件错误：严格为文件相对 POSIX 路径（如 `"data/a.toml"`），不拼接后缀，便于 Agent 直接复用路径。
  - `exec` 协议预校验错误：JSON 路径（如 `"version"`、`"global.where"`、`"commands[0].ops[1].path"`、`"commands[1]"`）。
  - 配置文件错误：配置路径（如 `".filebase/config.json"`）。
  - CLI 参数/工作目录错误：标志名或参数位（如 `"--workdir"`、`"--config"`、`"args"`）。
- `msg`（`string`，必填）：单行精简说明（违背的规则 + 期望/实际差异或修正指引）。

### 2.2 `ChangeOp`（字段级变更明细，`update` 与 `config set`/`unset` 共用）

仅输出实际生效的变更操作（no-op 操作不输出）：

- `set`（覆盖已有字段）：`{"op": "set", "path": "<p>", "old": <v>, "new": <v>}`
- `set`（新增字段，省略 `old`）：`{"op": "set", "path": "<p>", "new": <v>}`
- `add`（仅缺失时新增）：`{"op": "add", "path": "<p>", "new": <v>}`
- `unset`（删除已有字段）：`{"op": "unset", "path": "<p>", "old": <v>}`
- `rename`（目标不存在）：`{"op": "rename", "from": "<p1>", "to": "<p2>"}`
- `rename`（`overwrite: true` 覆盖已有目标值）：`{"op": "rename", "from": "<p1>", "to": "<p2>", "old": <v>}`

---

## 3. 各命令输出结构定义

### 3.1 全局 / 预校验失败（所有命令通用）

```json
{
  "status": "failed",
  "errors": [
    {
      "code": "...",
      "at": "...",
      "msg": "..."
    }
  ]
}
```

- 触发时机：CLI 参数非法、`-C`/`--workdir` 非法、配置文件损坏、`exec` JSON 解析失败或全量预校验失败（**一次性汇总全部预校验错误**，减少 Agent 往返次数）。
- 保证全部未执行、零文件改动。

### 3.2 `filebase exec`

顶层结构：`{"status": "ok" | "failed", "results": [<CmdResult>, ...]}`

- `results` 与请求 `commands` 数组严格按索引 1:1 对应。
- 顶层 `status` 为 `"ok"` 当且仅当所有 `results[i].status === "ok"`。

**子项类型 A：`cmd: "query"`**

| 字段 | 类型 | 出现条件 | 说明 |
| :--- | :--- | :--- | :--- |
| `cmd` | `string` | 必填 | 固定 `"query"` |
| `status` | `string` | 必填 | `"ok"` \| `"failed"` |
| `total` | `int` | 必填 | 分页前总命中数 |
| `returned` | `int` | 分页截断时 | 仅当 `len(records) != total` 且非 `count` 模式时输出 |
| `records` | `Array<Object>` | 非 `count` 模式 | 未传 `select` 返回完整字段 + `_path` + `_format`；传入 `select` 按请求顺序返回扁平键（键名与 `select` 字符串逐字一致，缺失字段值为 `null`） |
| `errors` | `Array<Error>` | `status: "failed"` 时 | 失败原因列表 |

**子项类型 B：`cmd: "update"`**

| 字段 | 类型 | 出现条件 | 说明 |
| :--- | :--- | :--- | :--- |
| `cmd` | `string` | 必填 | 固定 `"update"` |
| `status` | `string` | 必填 | `"ok"` \| `"failed"` |
| `dry_run` | `bool` | `true` 时 | `false` 时省略 |
| `matched` | `int` | 必填 | 通过目录发现与 `where` 筛选的记录数 |
| `modified` | `int` | 必填 | 实际修改数（`dry_run` 下为预计修改数） |
| `unchanged` | `int` | `> 0` 时 | 逻辑无变化跳过数 |
| `failed` | `int` | `> 0` 时 | 含解析失败、算子冲突与写入失败 |
| `changes` | `Array<Object>` | `verbose: true` 或 `dry_run: true` 且非空时 | 默认实盘省略；开启 `verbose: true` 或 `dry_run: true` 时仅输出 `modified` 文件：`{"path": "<posix>", "ops": [ChangeOp, ...]}` |
| `errors` | `Array<Error>` | `status: "failed"` 时 | 失败原因列表 |

**子项类型 C：未执行（前序命令因致命错误或 `strict: true` 中止）**

```json
{
  "cmd": "query",
  "status": "skipped"
}
```

### 3.3 `filebase config`

- `config show`：`{"status": "ok", "path": "<posix>", "exists": <bool>, "config": {...}}`（不存在时 `exists: false`、`config: {}`）
- `config get <key>`：`{"status": "ok", "path": "<posix>", "key": "<k>", "exists": <bool>, "value": <v|null>}`
- `config set` / `config unset`：
  - `status`（`string`）：成功为 `"ok"`
  - `dry_run`（`bool`）：仅 `true` 时输出
  - `path`（`string`）：配置文件 POSIX 路径
  - `changed`（`bool`）：配置是否发生实质变更
  - `changes`（`Array<ChangeOp>`）：仅 `(--verbose 或 --dry-run) 且 changed: true` 时输出

### 3.4 元信息命令

- `filebase --version`（exit `0`）：

```json
{
  "status": "ok",
  "version": "0.1.0"
}
```

- `filebase --help`（含 `-h` 及合法主题的 `filebase help [command]`）：精简纯文本（exit `0`，唯一非 JSON 例外；裸调用及未知帮助主题按 CLI 参数错误返回单行 JSON 并退出 `1`）

---

## 4. 相对 `PRD.md` 参考草案的精简调整

| 调整项 | `PRD.md` 参考草案 | 本文档最终规范 | 精简原因 |
| :--- | :--- | :--- | :--- |
| 输出格式与流分离 | 存在 `stderr` 日志可能；JSON 缩进未固定 | 运行时 `stdout` 固定单行紧凑 JSON；`stderr` 静默 | 防止 `2>&1` 污染 JSON；省 30%~50% token |
| 三态模型与无 `warnings` | 含 `warnings` 数组，成功/告警/失败边界模糊 | 移除 `warnings`；统一三态 `status`（`ok`/`failed`/`skipped`），非对象 JSON/YAML 与多文档 YAML 默认静默、`strict: true` 报错 | 消除重复 token 噪音，状态语义与 `0`/`1` 退出码完全对齐 |
| `exec` 响应包装 | 顶层含 `version`/`total`/`succeeded`/`failed`，子项含 `index`/`data` | 顶层仅 `{status, results}`，子项扁平化且与 `commands` 1:1 对应 | 去除可通过长度/索引推算的冗余包装 |
| 成功明细按需输出（`verbose`） | `update` 每次均输出逐文件变更明细与无变化状态 | 新增可选 `verbose`（默认 `false`），实盘仅输出统计计数；仅 `verbose: true` 或 `dry_run: true` 输出明细（且始终不列 `unchanged`） | 大幅降低批量写入时的 token 消耗，同时保留预览与按需排查能力 |
| 零值与空数组处理 | 保留 `errors: []`、`failed: 0`、`dry_run: false` 等默认值 | 统一 `omitempty`，省略空数组、`false` 标志与 `0` 值计数 | 保持紧凑结构，无冗余占位字段 |
| `query` 投影与计数 | `select` 嵌套或扁平未定；`returned` 始终输出 | `select` 固定扁平键（与请求逐字一致）；`returned` 仅分页截断输出 | 避免路径冲突或额外嵌套解析；消除重复计数 |

---

## 5. 常见场景示例

> **提示**：运行时 `stdout` 输出单行紧凑 JSON；以下示例为便于阅读均按 2 空格缩进格式化，且严格遵守 `omitempty` 与三态 `status` 约定；错误示例中的 `code` 取值仅作参考，不构成预定义码表。

### 5.1 正确场景（Exit `0`，顶层 `"status": "ok"`）

#### 1. `exec query`：投影（含嵌套扁平键与缺失字段 `null`）、排序与分页截断

```json
{
  "status": "ok",
  "results": [
    {
      "cmd": "query",
      "status": "ok",
      "total": 12,
      "returned": 2,
      "records": [
        {
          "_path": "tasks/02.json",
          "author.name": "Ada",
          "note": null
        },
        {
          "_path": "tasks/05.md",
          "author.name": "Lin",
          "note": "urgent"
        }
      ]
    }
  ]
}
```

#### 2. `exec query`：`count: true`

```json
{
  "status": "ok",
  "results": [
    {
      "cmd": "query",
      "status": "ok",
      "total": 42
    }
  ]
}
```

#### 3. `exec query`：命中 0 条记录

```json
{
  "status": "ok",
  "results": [
    {
      "cmd": "query",
      "status": "ok",
      "total": 0,
      "records": []
    }
  ]
}
```

#### 4. `exec update`：批量修改（含默认统计与 `verbose: true` 明细）

默认（`verbose: false`，仅输出统计）：
```json
{
  "status": "ok",
  "results": [
    {
      "cmd": "update",
      "status": "ok",
      "matched": 3,
      "modified": 1,
      "unchanged": 2
    }
  ]
}
```

开启 `verbose: true`（含 `set`/`add`/`unset`/`rename` 变更明细）：
```json
{
  "status": "ok",
  "results": [
    {
      "cmd": "update",
      "status": "ok",
      "matched": 3,
      "modified": 1,
      "unchanged": 2,
      "changes": [
        {
          "path": "tasks/01.json",
          "ops": [
            {
              "op": "set",
              "path": "status",
              "old": "draft",
              "new": "archived"
            },
            {
              "op": "add",
              "path": "schema_version",
              "new": 2
            },
            {
              "op": "unset",
              "path": "legacy",
              "old": true
            },
            {
              "op": "rename",
              "from": "author_name",
              "to": "author.name"
            }
          ]
        }
      ]
    }
  ]
}
```

#### 5. `exec update`：`dry_run: true` 预览（默认含 `changes` 明细）

```json
{
  "status": "ok",
  "results": [
    {
      "cmd": "update",
      "status": "ok",
      "dry_run": true,
      "matched": 2,
      "modified": 1,
      "unchanged": 1,
      "changes": [
        {
          "path": "tasks/01.json",
          "ops": [
            {
              "op": "set",
              "path": "status",
              "old": "draft",
              "new": "active"
            }
          ]
        }
      ]
    }
  ]
}
```

#### 6. `exec update`：全部命中记录逻辑无变化（No-op skip）

```json
{
  "status": "ok",
  "results": [
    {
      "cmd": "update",
      "status": "ok",
      "matched": 5,
      "modified": 0,
      "unchanged": 5
    }
  ]
}
```

#### 7. `exec` 多命令串联（`update` + `query` 全部成功，默认 `verbose: false`）

```json
{
  "status": "ok",
  "results": [
    {
      "cmd": "update",
      "status": "ok",
      "matched": 2,
      "modified": 2
    },
    {
      "cmd": "query",
      "status": "ok",
      "total": 2,
      "records": [
        {
          "_path": "tasks/01.json",
          "status": "active"
        },
        {
          "_path": "tasks/02.json",
          "status": "active"
        }
      ]
    }
  ]
}
```

#### 8. `config`：`show` / `get` / `set` / `unset`

`config show`（存在）：
```json
{
  "status": "ok",
  "path": ".filebase/config.json",
  "exists": true,
  "config": {
    "format": "json",
    "query": {
      "sort": [
        "-updated_at"
      ]
    }
  }
}
```

`config show`（不存在）：
```json
{
  "status": "ok",
  "path": ".filebase/config.json",
  "exists": false,
  "config": {}
}
```

`config get`（命中 / 缺失）：
```json
{
  "status": "ok",
  "path": ".filebase/config.json",
  "key": "query.sort",
  "exists": true,
  "value": [
    "-updated_at"
  ]
}
```
```json
{
  "status": "ok",
  "path": ".filebase/config.json",
  "key": "max_depth",
  "exists": false,
  "value": null
}
```

`config set`（默认有变更 / 无变化 / `--verbose` / `--dry-run`）：
```json
{
  "status": "ok",
  "path": ".filebase/config.json",
  "changed": true
}
```
```json
{
  "status": "ok",
  "path": ".filebase/config.json",
  "changed": false
}
```
```json
{
  "status": "ok",
  "path": ".filebase/config.json",
  "changed": true,
  "changes": [
    {
      "op": "set",
      "path": "format",
      "new": "json"
    },
    {
      "op": "set",
      "path": "query.sort",
      "old": [
        "title"
      ],
      "new": [
        "-updated_at"
      ]
    }
  ]
}
```
```json
{
  "status": "ok",
  "dry_run": true,
  "path": ".filebase/config.json",
  "changed": true,
  "changes": [
    {
      "op": "set",
      "path": "format",
      "new": "json"
    }
  ]
}
```

`config unset`（默认 / `--verbose`）：
```json
{
  "status": "ok",
  "path": ".filebase/config.json",
  "changed": true
}
```
```json
{
  "status": "ok",
  "path": ".filebase/config.json",
  "changed": true,
  "changes": [
    {
      "op": "unset",
      "path": "query.sort",
      "old": [
        "-updated_at"
      ]
    }
  ]
}
```

---

### 5.2 错误场景（Exit `1`，顶层 `"status": "failed"`）

#### 9. 启动 / 工作目录错误：`-C` 路径不存在（全部未执行，零落盘）

```json
{
  "status": "failed",
  "errors": [
    {
      "code": "invalid_workdir",
      "at": "--workdir",
      "msg": "workdir \"./missing\" does not exist"
    }
  ]
}
```

#### 10. CLI 参数错误：未知子命令（全部未执行，零落盘）

```json
{
  "status": "failed",
  "errors": [
    {
      "code": "invalid_arg",
      "at": "args",
      "msg": "unknown subcommand \"foo\", expected one of: exec, config"
    }
  ]
}
```

#### 11. `exec` JSON 语法错误（全部未执行，零落盘）

```json
{
  "status": "failed",
  "errors": [
    {
      "code": "invalid_json",
      "at": "stdin",
      "msg": "unexpected EOF at byte 48"
    }
  ]
}
```

#### 12. `exec` 协议全量预校验失败（无 `results`，全部未执行，零落盘）

版本不支持：
```json
{
  "status": "failed",
  "errors": [
    {
      "code": "unsupported_version",
      "at": "version",
      "msg": "unsupported protocol version 2, expected 1"
    }
  ]
}
```

多命令预校验一次性汇总拦截：
```json
{
  "status": "failed",
  "errors": [
    {
      "code": "forbidden_field",
      "at": "global.where",
      "msg": "\"where\" is not allowed in global"
    },
    {
      "code": "missing_filter",
      "at": "commands[0]",
      "msg": "directory update requires \"where\" or \"all\":true"
    },
    {
      "code": "reserved_field",
      "at": "commands[0].ops[0].path",
      "msg": "cannot modify reserved meta field \"_path\""
    },
    {
      "code": "invalid_where",
      "at": "commands[1].where",
      "msg": "unexpected token \"=\" near offset 7"
    }
  ]
}
```

#### 13. 配置文件含禁止字段或损坏（全部未执行，零落盘）

```json
{
  "status": "failed",
  "errors": [
    {
      "code": "forbidden_field",
      "at": ".filebase/config.json",
      "msg": "\"where\" is not allowed in config"
    }
  ]
}
```

#### 14. `exec query` 执行期坏文件（非严格模式：返回有效记录 + `errors`）

```json
{
  "status": "failed",
  "results": [
    {
      "cmd": "query",
      "status": "failed",
      "total": 1,
      "records": [
        {
          "_path": "tasks/01.json",
          "_format": "json",
          "id": "01"
        }
      ],
      "errors": [
        {
          "code": "parse_error",
          "at": "tasks/bad.yaml",
          "msg": "yaml line 3: mapping values are not allowed in this context"
        }
      ]
    }
  ]
}
```

#### 15. `exec update` 执行期单文件隔离失败（其余有效文件成功写入，默认 `verbose: false`）

```json
{
  "status": "failed",
  "results": [
    {
      "cmd": "update",
      "status": "failed",
      "matched": 4,
      "modified": 1,
      "failed": 3,
      "errors": [
        {
          "code": "unsupported_null",
          "at": "tasks/02.toml",
          "msg": "TOML does not support null at \"note\""
        },
        {
          "code": "path_conflict",
          "at": "tasks/03.json",
          "msg": "cannot traverse non-object at \"author\" for \"author.name\""
        },
        {
          "code": "rename_conflict",
          "at": "tasks/04.json",
          "msg": "target \"title\" already exists; set overwrite:true to replace"
        }
      ]
    }
  ]
}
```

> 注：开启 `verbose: true` 时，同时附带已成功文件 `tasks/01.json` 的 `changes`。

#### 16. `exec` 多命令 `strict: true` 中止（命令 0 失败，命令 1 `"status": "skipped"`）

```json
{
  "status": "failed",
  "results": [
    {
      "cmd": "query",
      "status": "failed",
      "total": 0,
      "records": [],
      "errors": [
        {
          "code": "non_object_root",
          "at": "tasks/index.json",
          "msg": "top-level JSON value must be object in strict mode"
        }
      ]
    },
    {
      "cmd": "update",
      "status": "skipped"
    }
  ]
}
```

#### 17. `config set` 非法键或非法值（零写盘）

```json
{
  "status": "failed",
  "errors": [
    {
      "code": "forbidden_field",
      "at": "where",
      "msg": "\"where\" cannot be saved in config"
    },
    {
      "code": "invalid_field",
      "at": "max_depth",
      "msg": "expected positive integer, got \"abc\""
    }
  ]
}
```
