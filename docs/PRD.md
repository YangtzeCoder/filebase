# filebase 产品需求文档（PRD）

## 文档基本信息

| 项目 | 内容 |
| :--- | :--- |
| 产品名称 | `filebase` |
| 文档版本 | `v0.1` |
| 创建日期 | `2026-12-04` |
| 适用平台 | macOS + Windows |
| 产品形态 | 跨平台命令行工具（CLI，零配置开箱即用，支持可选项目配置；核心业务数据操作统一通过 `exec` JSON 协议调用，配置管理提供独立 CLI 子命令） |

---

## 1. 背景、产品定位与目标

### 1.1 背景与痛点

在面向 AI Agent 协作、知识管理与结构化内容维护的纯文本项目中，越来越多项目选择摒弃重型数据库，直接以本地目录中的纯文本结构化文件（如 JSON、Markdown Front Matter、YAML、TOML）作为数据存储载体。

然而，在实际使用中存在以下核心痛点：

1. **缺乏面向“条目文件集合”的统一查询接口**：通用文本检索工具（如全文搜索）难以精准处理嵌套结构化字段、数值大小比较、日期排序与空值语义；单文件 JSON 处理工具又需要外层脚本反复拼接遍历、容错与聚合逻辑。
2. **批量修改极易破坏格式与正文**：人工脚本或临时命令在跨目录批量改写时，常导致缩进混乱、非 ASCII 字符被转义、Key 顺序抖动，或在修改 Markdown Front Matter 时误伤正文内容与换行风格。
3. **跨平台行为与写入安全性难以保障**：在 macOS 与 Windows 混用场景下，BOM、CRLF/LF 换行、反斜杠路径及并发占用下的非原子写入，容易引发文件损坏或无意义的版本差异噪音。
4. **AI Agent 缺少高确定性的非交互协议入口**：核心数据查询与批量修改若暴露为松散的 CLI 子命令与命令行参数，在跨平台 Shell 下极易受引号剥离、转义差异与弱类型字面量歧义影响；同时交互式确认提示或不稳定输出格式会大幅增加自动化解析失败率。

### 1.2 产品定位

`filebase` 是一款**零配置开箱即用（支持可选项目配置）、跨平台（macOS + Windows）、面向 AI Agent 与自动化脚本优先的纯文本数据 CLI 工具**。它将本地目录中的结构化文本文件直接视为数据源，将核心业务数据操作（`query` 与 `update`）统一收敛于 `exec` 结构化 JSON 协议入口（支持协议版本 `version`、全局共享参数 `global` 与多命令流水线 `commands`），同时提供独立的 `config` 辅助管理子命令，兼顾高确定性的核心数据操作与便捷的项目配置管理能力。

### 1.3 目标用户

- **首要用户：AI Agent 与自动化脚本**：要求严格无交互、强类型 JSON 输入输出契约、可版本化演进的协议封装、明确的参数优先级、清晰的错误诊断输出与简洁的退出码语义。
- **次要用户：终端开发者与内容维护者**：在自动化脚本或终端调用场景下，通过 `filebase exec` 配合 `dry_run` 做数据排查与批量字段治理，并借助独立 `config` 子命令完成项目配置维护。

### 1.4 产品目标与衡量标准

| 目标维度 | 核心要求与衡量标准 |
| :--- | :--- |
| **强确定性** | 相同输入数据与请求参数/JSON，在 macOS 与 Windows 上输出完全一致的记录顺序、结构化 JSON 结果及落盘字节内容。 |
| **无破坏性** | 写入全部采用原子替换；未产生实质数据变化的条目不触碰磁盘；修改 Markdown Front Matter 时正文内容逐字符完整保留。 |
| **零侵入性** | 零配置开箱即用；核心业务命令（`exec` 下的 `query` / `update`）绝不在用户数据目录创建、写入或残留任何配置文件、缓存文件、索引文件或持久锁文件；仅在用户显式执行 `filebase config` 写命令（`set` / `unset`）时，按统一规范创建或更新 `.filebase/config.json`。 |
| **AI 易用性** | 核心业务操作（`query` / `update`）统一收敛至 `exec` 协议入口，原生 JSON 表达强类型值与批量命令列表；通过 `version`、`global`、`commands` 与严格优先级（`命令参数 > 全局参数 > 配置文件 > 默认值`）消除 Shell 引号转义与参数传递歧义；独立 `config` 子命令亦输出稳定结构化 JSON。 |

---

## 2. 需求范围（Scope）与迭代规划

### 2.1 MVP（v0.1，本期范围 In Scope）

1. **核心业务统一执行入口（`exec` 协议）**：核心业务数据操作（`query`、`update`）仅支持通过 `filebase exec` 调用，接收带协议版本号（`version`）、全局共享参数（`global`）与有序命令数组（`commands`）的 JSON 负载；严格遵循 `命令参数 > 全局参数（global） > 配置文件（.filebase/config.json） > 工具内置默认值` 优先级；执行前全量预校验，按顺序执行并返回单一结构化 JSON 响应。
2. **零配置开箱即用的本地目录与文件发现**：支持全局工作目录 CLI 参数（`-C` / `--workdir`，默认为当前目录 `.`），统一作用于 `exec` 与 `config`；支持指定目录（`root`）或单文件，递归扫描、格式过滤（`format`）、POSIX Glob 路径过滤（`include` / `exclude`）、深度限制（`max_depth`）与杂项忽略。
3. **可选项目配置与管理（`.filebase/config.json` + 独立 `config` 命令）**：支持加载目标目录的默认发现与查询参数，提供独立的 `filebase config show`/`get`/`set`/`unset` CLI 子命令安全读写配置（支持 `--config`、`--dry-run` 与 `--verbose`；`exec` 支持 `config` 与 `no_config`），减少重复传参。
4. **多数据源格式支持**：JSON（`.json`）、带合法 Front Matter 的 Markdown（`.md`）、YAML（`.yaml` / `.yml`）与 TOML（`.toml`），解析与序列化通过统一数据模型屏蔽格式差异。
5. **查询能力（`exec` 中的 `query`）**：结构化 JSON 参数配合简洁条件表达式（`where`）、字段投影（`select`）、多字段排序（`sort`）、分页（`limit` / `offset`）与计数（`count`）。
6. **批量修改与字段增删（`exec` 中的 `update`）**：复用 `query` 同款目标定位与筛选条件；针对目录目标未传 `where` 时默认拒绝执行，需显式传入 `"all": true` 才允许全量修改（单文件目标可免 `all`）；通过 `ops` 顺序执行设置/更新字段（`set`，含嵌套路径）、仅缺失时新增字段（`add`）、删除字段（`unset`）、重命名/移动字段（`rename`）；提供 `dry_run` 预览与可选 `verbose` 变更明细（输出结构详见 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md)）。
7. **跨平台读写底线与 AI Agent 契约**：严格非交互、安全原子写入与规范化序列化；输出结构、错误处理与退出码统一以 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md) 为准。

### 2.2 后续规划（Out of Scope for MVP）

- **P1 — 统计聚合与结果导出**：支持按字段分组统计、计数聚合，并支持将查询结果导出为 JSON / CSV / Markdown 汇总表。
- **P1 — 只读规范校验与体检**：扫描目录并检查损坏的 JSON / Front Matter / YAML / TOML、非 UTF-8 编码、BOM、CRLF 换行或平台斜杠不合规情况。
- **P2 — 扩展变更与配置增强**：数组元素级原地增删（如向列表字段追加或移除元素）、条目文件的创建/删除，以及多套命名配置 Profile / 预设查询模板（仍绝不主动写入用户数据目录）；面向历史混写脏数据的显式类型转换函数（如 `num()`、`str()`）亦暂不纳入 MVP，视后续实际需求再行评估。

### 2.3 明确不做（Non-Goals）

- **不引入数据库或守护进程**：无 SQLite/索引库依赖，无后台常驻服务。
- **不隐式污染用户数据目录**：`exec`（`query`、`update`）绝不自动生成或修改用户数据目录中的任何配置、索引、缓存或持久锁文件；仅在显式调用 `config` 写命令（`set` / `unset`）时才按需创建或更新 `.filebase/config.json`。
- **不解析或改写 Markdown 正文**：仅针对 Markdown 文件的 Front Matter 区块进行查询与修改，不解析、筛选或编辑正文内容。
- **不绑定外部版本控制工具**：不内置 Git 提交、回滚或外部备份逻辑，保持纯本地文件系统工具定位。
- **MVP 不包含交互界面与独立核心业务子命令**：不提供 GUI、TUI 或等待用户输入 `y/n` 的阻塞式确认提示；不单独暴露 `query`、`update` 等核心业务 CLI 子命令，核心数据操作统一走 `exec` 协议（仅保留 `config` 作为独立辅助管理子命令）。

---

## 3. 核心概念与数据模型（业务视角）

### 3.1 记录（Record）与文件映射规则

`filebase` 不预设目录组织结构，将目标目录任意层级下的每个受管结构化文件视为一条逻辑记录（Record）：

- **JSON 文件（`.json`）**：
  - 顶层值必须为 JSON 对象（Object），对应一条记录。
  - 顶层为数组、字符串、数字或布尔值的 JSON 文件不作为可查询修改的常规记录；默认静默忽略（`"strict": true` 模式下视为错误并中止）。
- **Markdown 文件（`.md`）**：
  - 仅当文件开头存在合法 YAML Front Matter（首行以 `---` 起始并由独立 `---` 行闭合，且内部解析结果为键值映射对象）时，视作一条记录。
  - 不含 Front Matter 的纯正文 `.md` 文件会被**静默忽略**。
- **YAML 文件（`.yaml` / `.yml`）**：
  - 顶层值必须为键值映射对象（Mapping），对应一条记录。
  - 顶层非对象（数组、标量或空文件）或包含多文档流的文件不作为单条常规记录，默认静默忽略（`"strict": true` 模式下视为错误并中止）。
- **TOML 文件（`.toml`）**：
  - 顶层天然为表（Table / 键值映射对象），对应一条记录；语法损坏时按坏文件规则处理。

### 3.2 容错与忽略规则

- **杂项文件忽略**：除 `.json`、`.md`、`.yaml`、`.yml` 与 `.toml` 外（MVP 阶段），图片、附件、临时文件及其他扩展名文件一律静默忽略。
- **默认排除目录与永久排除目录**：
  - 默认自动跳过 `.git`、`node_modules` 等常见版本控制或依赖目录；若用户通过显式路径（`root`）或 `include` 明确指向被默认排除的路径，则按用户显式意图纳入处理。
  - **`.filebase/` 目录永久排除**：工具配置目录 `.filebase/` 永久排除在业务数据扫描范围之外，绝不会被 `query` 作为数据记录返回，也不会被 `update` 扫描或修改（即使显式传入宽泛 Glob 或 `"format": "json"` 也不纳入业务记录）。

### 3.3 内置只读虚拟字段（Meta Fields）

每条记录在查询时自动附带以下只读系统元字段，用于精准定位记录所在文件路径、目录与来源格式：

| 虚拟字段名 | 含义说明 | 示例值 |
| :--- | :--- | :--- |
| `_path` | 相对目标根目录的 POSIX 路径 | `data/tasks/task-01.json` |
| `_dir` | 所在目录的相对 POSIX 路径（根目录直接文件为 `.`） | `data/tasks` |
| `_name` | 文件名（含扩展名） | `task-01.json` |
| `_format` | 记录来源格式标识 | `json`、`md-frontmatter`、`yaml` 或 `toml` |

**保护约束**：内置虚拟字段仅可用于查询筛选（`where`）、排序（`sort`）与字段投影（`select`）；任何在 `update` 中尝试写入、新增、删除或重命名保留前缀字段（`_path`、`_dir`、`_name`、`_format`）的行为均视为非法操作并直接拒绝。

### 3.4 嵌套路径与数据类型语义

- **点分嵌套路径**：支持以 `.` 分隔的嵌套对象字段访问与修改（如 `author.name`、`meta.review.status`）。当键名本身包含特殊字符或存在歧义时，需提供清晰的错误提示而非静默误解析。
- **统一 6 种 JSON 标量/复合类型**：无论数据源是 JSON、Markdown Front Matter、YAML 还是 TOML，解析后统一映射为 `String`（字符串）、`Number`（数字）、`Boolean`（布尔值）、`Null`（空值 `null`）、`Array`（数组）与 `Object`（对象）。
- **YAML 与 Markdown Front Matter 严格解析边界（消除类型漂移）**：
  - 遵循 YAML 1.2 Core Schema 语义：仅不带引号的 `true` / `false` 解析为布尔值（`yes` / `no` / `on` / `off` 一律视为字符串）；仅不带引号的标准十进制数值解析为数字（拒绝旧版八进制、六十进制等隐式解析）；`null` / `~` / 空值解析为 `null`。
  - **日期统一保持为字符串**：YAML 中无引号的日期或时间戳（如 `2026-12-04`）不转为特殊 Date 对象，统一保留为字符串，与 JSON 中的 ISO-8601 字符串完全一致。
- **TOML 解析与写回边界**：
  - **日期时间统一映射为字符串**：TOML 原生日期/时间字面量（如 `2026-12-04`）在内部模型中统一映射为 ISO-8601 字符串，与 JSON / YAML 保持一致的比较与排序语义。
  - **TOML 无原生 `null` 语义**：TOML 规范不支持 `null` 值；在 `update` 中若向 `.toml` 文件写入 `null`（含嵌套对象或数组内包含 `null`），拒绝隐式丢弃或转字符串，将该文件隔离标记为 `failed` 并明确报错（原文件保持完好不动）。

---

## 4. 功能需求详细说明

### 4.1 核心业务执行入口与协议（`exec`）

#### 4.1.1 唯一核心业务入口与输入方式

- **唯一核心业务入口**：`filebase` 的核心业务数据操作（`query`、`update`）均且仅通过 `filebase exec` 子命令执行；工具不提供独立的 `query` 或 `update` CLI 子命令。非核心辅助功能（`config`）与全局 CLI 参数（`help` / `--help`、`--version` 以及工作目录参数 `-C` / `--workdir <dir>`，默认为当前目录 `.`）在命令行层提供，不纳入 `exec` JSON 协议字段。
- **输入方式**：
  - 支持通过位置参数直接传入 JSON 字符串：`filebase exec '<json>'`。
  - 支持通过标准输入读取长 JSON 负载：`filebase exec -`（推荐在复杂批量调用或大载荷下使用，彻底规避不同平台 Shell 命令行长度与引号限制）。
  - 支持配合全局工作目录参数在不同目录下调用：`filebase -C /path/to/repo exec -`（等价于先切换至目标目录再执行）。
  - 全程严格无交互，不在终端等待任何用户输入。

#### 4.1.2 顶层 JSON 协议结构

`exec` 接收的顶层输入为一个 JSON 对象，包含协议版本号、可选全局参数配置与有序命令列表：

| 顶层字段 | 类型 | 是否必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `version` | `Integer` | **必填** | 协议版本号。MVP（v0.1）固定为 `1`。缺失、类型非整数或传入不支持的版本号时，在执行前校验阶段直接拒绝（零文件落盘，返回退出码 `1`），并在输出中明确指出版本字段的错误原因。 |
| `global` | `Object` | 可选 | 本次 `exec` 调用的全局共享参数配置，对 `commands` 中的所有命令生效。 |
| `commands` | `Array<Object>` | **必填** | 待执行的命令对象数组（非空），按数组顺序依次执行。每条命令通过 `"cmd"` 指定核心业务操作类型（仅支持 `"query"` 或 `"update"`；传入 `"config"` 或其他未知命令名在预校验阶段直接拒绝（零文件落盘，返回退出码 `1`），并在输出中明确指出非法命令名及所在位置）。 |

**`global` 全局参数配置允许与禁止范围**：
- **允许配置在 `global` 中的参数**：
  - 目标发现与执行控制：`root`、`format`、`include`、`exclude`、`max_depth`、`strict`、`config`、`no_config`、`dry_run`、`verbose`。
  - 查询默认配置：`query` 对象（支持 `select`、`sort`、`limit`）。
- **禁止配置在 `global` 中的参数（安全边界）**：
  - 筛选条件与变更载荷字段（`where`、`all`、`ops`、`overwrite`）**严禁**出现在 `global` 中，必须显式声明在具体命令对象上，避免因全局隐式透传条件或变更操作导致跨命令误查、误改。

#### 4.1.3 参数优先级与覆盖规则

所有有效参数严格按以下四级优先级依次合并与生效：

> **优先级链：`命令参数 > 全局参数（global） > 配置文件（.filebase/config.json） > 工具内置默认值`**

- **配置文件定位解析**：对每条命令，先按 `命令参数 > global > 默认值` 解析 `root`、`config` 与 `no_config`（`root` 与 `config` 中的相对路径均基于有效工作目录 `-C` / `--workdir` 解析，默认 `.`；未指定 `root` 时默认指向有效工作目录；绝对路径按原样使用）；若 `no_config` 不为 `true`，则加载对应配置文件（显式 `config` 路径或目标目录的 `.filebase/config.json`），再将四级来源按优先级合并。
- **整体覆盖不做隐式拼接**：列表类参数（如 `include`、`exclude`、`select`、`sort`）一旦在高优先级层级中显式传入，即**完整覆盖**低优先级层级中的对应字段（例如命令中的 `include` 会完整替换 `global.include` 与配置文件中的 `include`），确保 AI Agent 对最终生效范围的完全可预测性。
- **`global.query` 与命令级 `query` 参数映射**：对于 `cmd: "query"` 的命令，其顶层 `select`、`sort`、`limit` 视为“命令参数”，优先级高于 `global.query.select` / `global.query.sort` / `global.query.limit` 及配置文件中对应的 `query.*` 字段。

#### 4.1.4 全量预校验与顺序执行

- **执行前全量预校验**：启动任何目录扫描或文件写入前，先解析整段 JSON 请求并校验顶层字段（`version`、`global`、`commands`）、每条命令的 `cmd`（仅限 `query` / `update`）与参数合法性，以及目标配置文件（若启用）的合法性。任一校验失败（包括协议版本不支持、传入非核心业务命令或未知 `cmd`、`global` 含非法字段、目录级 `update` 缺失 `where` 且未设 `"all": true`、涉及保留虚拟字段修改等）时，整体直接终止（**零文件落盘**）。
- **顺序执行**：严格按照 `commands` 数组顺序依次执行，后续命令可直接观测到前序 `update` 命令已落盘的数据变更结果。
- **异常中断策略**：若某条命令发生致命运行错误，或在 `"strict": true` 下触发中止，立即停止后续未执行命令并标记为未执行状态。
- **响应输出**：具体 JSON 结构、三态 `status`、错误格式与退出码以 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md) 为准。

**`exec` 协议完整调用示例（含 `version`、`global` 与多命令串联）**：

```bash
filebase exec - <<'EOF'
{
  "version": 1,
  "global": {
    "root": "./items",
    "format": "json",
    "exclude": ["**/archive/**"],
    "query": {
      "select": ["_path", "id", "status", "schema_version"],
      "sort": ["_path"]
    }
  },
  "commands": [
    {
      "cmd": "update",
      "where": "status = 'draft'",
      "ops": [
        { "op": "set", "path": "status", "value": "archived" },
        { "op": "add", "path": "schema_version", "value": 2 }
      ]
    },
    {
      "cmd": "query",
      "include": ["data/active/**/*.json"],
      "where": "status = 'active'",
      "limit": 20
    }
  ]
}
EOF
```

### 4.2 零配置目标发现、过滤与可选项目配置

`exec` 下的 `query` / `update` 共用一致的目标发现能力，无需任何初始化或配置声明即可对本地目录执行：

- **工作目录（全局 CLI 参数 `-C` / `--workdir`）**：根命令全局持久化参数，默认值为当前进程工作目录（`.`），统一作用于 `exec` 与 `config` 全部子命令。遵循**等价性原则**：`filebase -C <dir> <subcommand> ...` 与先将当前工作目录切换至 `<dir>` 再执行 `filebase <subcommand> ...` 行为完全一致。所有相对路径形式的 `root` / `--root` 及 `config` / `--config` 均基于有效工作目录解析，绝对路径按原样使用；记录虚拟字段 `_path` 与 `_dir` 仍相对于最终解析后的有效 `root` 计算。执行任何扫描、配置读取或写入前先校验工作目录：若参数格式非法（如空字符串）、路径不存在、非目录或无权访问，均立即中止（零文件改动，返回退出码 `1`），并向 `stdout` 输出明确指出工作目录路径与具体原因的结构化 JSON 错误。
- **目标路径（`root` / `--root`）**：可指定目录或单个文件；未在参数、`global` 或配置文件中指定时，默认使用当前有效工作目录（由全局 `-C` / `--workdir` 指定，默认为当前目录 `.`）；相对路径均基于有效工作目录解析。
- **格式过滤（`format`）**：可选 `"all"`（默认）、`"json"`、`"md"`、`"yaml"`（同时匹配 `.yaml` 与 `.yml`）、`"toml"`，用于限定只扫描指定数据源格式。
- **路径模式过滤（`include` / `exclude`）**：支持传入一个或多个 POSIX 风格 Glob 模式（如 `data/**/*.json`、`**/draft/**`），跨平台统一使用 `/` 匹配相对路径。
- **扫描深度控制（`max_depth`）**：正整数，限制目录递归深度，支持大目录精准扫描。
- **严格模式（`strict`）**：布尔值（默认 `false`），开启时遇任何解析损坏或结构异常文件立即中止当前任务。
- **确定性扫描顺序**：所有扫描命中的文件固定按 `_path` 升序（字典序）排序后进入后续处理。
- **符号链接策略**：默认不跟随目录符号链接，防止目录环路或意外越界修改目标根目录之外的文件。

#### 4.2.1 可选项目配置（`.filebase/config.json`）

为减少在多次调用中重复传递相同的目录发现与查询默认参数（降低 token 消耗），支持在目标数据目录中按需维护可选配置文件：

- **零配置优先与显式管理原则**：目标目录下无 `.filebase/config.json` 时完全按内置默认值（及 `global` / 命令参数）开箱即用；`exec`（`query` / `update`）绝不隐式创建或修改该文件；配置的创建与修改仅通过独立 `filebase config` 子命令（或用户手工编辑）进行。
- **查找路径与显式开关**：
  - 默认查找最终解析后的有效 `root` 根目录下的 `<root>/.filebase/config.json`（当 `root` 为单个文件时，查找该文件所在目录的 `.filebase/config.json`；未显式指定 `root` 时即为有效工作目录下的 `.filebase/config.json`）。
  - 显式指定配置路径：`exec` 中使用 `"config": "<path>"` 字段，独立 `config` 子命令使用 `--config <path>`（覆盖默认路径查找；相对路径基于有效工作目录 `-C` / `--workdir` 解析）。
  - 显式禁用配置加载：`exec` 中使用 `"no_config": true` 字段，仅使用本次传入参数与工具内置默认值。
- **优先级与覆盖语义**：
  - 在 `exec`（`query` / `update`）中，严格遵守 **`命令参数 > 全局参数（global） > 配置文件（.filebase/config.json） > 工具内置默认值`**。
  - 列表类字段（`include`、`exclude`、`select`、`sort`）一旦在高优先级层级显式传入，即按整列表完整覆盖低优先级层级。
- **允许配置的参数范围与安全边界**：
  - 允许预设的高频默认参数：
    - 全局与目标发现：`format`、`include`、`exclude`、`max_depth`、`strict`、`verbose`
    - `query` 默认参数：`select`、`sort`、`limit`
  - **安全边界（禁止配置）**：配置文件不支持预设筛选条件（`where`、`all`）或任何写盘变更操作（`ops`、`overwrite`），避免隐藏条件或写意图在未显式传参时导致误查或误改。
- **严格校验不静默降级**：若检测到的配置文件存在 JSON 语法错误、包含未知字段或字段类型不合法（或显式指定的配置文件路径不存在），工具直接终止（零文件改动，返回退出码 `1`），并在输出中明确指出配置文件路径与具体错误原因，绝不静默跳过配置后继续执行 `query` 或 `update`。

**配置示例（`<root>/.filebase/config.json`）**：

```json
{
  "format": "json",
  "include": ["data/**/*.json"],
  "exclude": ["**/archive/**"],
  "query": {
    "select": ["_path", "id", "title", "status", "updated_at"],
    "sort": ["-updated_at"]
  }
}
```

#### 4.2.2 配置管理命令（独立 `config` 子命令）

提供独立的 `filebase config` CLI 子命令（不在 `exec` 内），用于安全查看、校验和修改项目配置文件，避免人工或 AI Agent 直接手工拼写 JSON 出错：

- **目标配置文件定位**：默认操作 `<root>/.filebase/config.json`（可通过 `--root <dir>` 指定目标目录，未指定时默认为有效工作目录 `-C` / `--workdir`；亦可通过 `--config <path>` 显式指定配置文件路径；相对 `--root` 与 `--config` 路径均基于有效工作目录解析）；全程严格无交互，`stdout` 固定输出结构化 JSON。
- **支持的操作**：
  - `config show`：查看目标配置文件路径、存在状态（`exists`）与当前完整配置内容；文件不存在时正常返回空配置，**不创建文件**。
  - `config get <key>`：读取单个配置项（支持点分路径，如 `format`、`query.sort`）；键或文件不存在时返回明确状态与 `null`，**不创建文件**。
  - `config set <key>=<value> [...]`：设置一个或多个允许白名单内的配置项（支持布尔/数字/字符串及 JSON 数组字面量，如 `include='["data/**/*.json"]'`）；若 `.filebase/` 目录或 `config.json` 尚不存在则按需自动创建；写入前强制执行白名单键名与类型校验，非法键（含禁止配置的 `where`、`all`、`ops` 等）或非法值直接报错（返回退出码 `1` 且**不写盘**），并在输出中明确指出非法键名或值不合法的具体原因。
  - `config unset <key> [...]`：移除指定配置项（支持点分路径），恢复为工具内置默认值；若键或文件原本不存在则安全跳过并记为 `unchanged`；若移除后嵌套区块（如 `query`）变为空对象，自动清理该空对象。
- **安全写入与预览**：
  - `config set` / `config unset` 支持 `--dry-run` 与 `--verbose`（输出结构详见 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md)）；若逻辑配置未发生实质变化则不重写磁盘。
  - 写回磁盘严格遵守第 5.1 节跨平台 JSON 读写底线（UTF-8 无 BOM、LF、2 空格缩进、中文不转义、保留已有 Key 顺序、同目录临时文件原子替换与 Windows 重试）。

**配置管理 CLI 示例**：

```bash
# 示例 1：在 ./items/.filebase/config.json 中设置默认格式与查询投影/排序
filebase config set --root ./items format=json include='["data/**/*.json"]' query.sort='["-updated_at"]'

# 示例 2：查看当前生效的配置文件内容（也可通过全局 -C / --workdir 指定工作目录，与 --root 等价）
filebase config show --root ./items
filebase -C ./items config show

# 示例 3：移除自定义排序，恢复默认排序行为
filebase config unset --root ./items query.sort
```

### 4.3 查询能力（`cmd: "query"`）

#### 4.3.1 条件筛选（`where`）

采用结构化 JSON 字段配合简洁条件表达式：

- **支持运算符**：
  - 比较运算：`=`、`!=`、`>`、`>=`、`<`、`<=`
  - 包含匹配：`contains`（字符串子串包含、或数组是否包含目标元素）
  - 集合判断：`in`（如 `status in ["draft", "review"]`）
  - 存在性判断：`exists`、`not exists`（区分“字段不存在”与“字段存在但值为 `null`”）
  - 逻辑组合：`AND`、`OR`、`NOT` 及圆括号 `(...)` 分组
- **多条件拼接**：`where` 字段既支持传入单个表达式字符串，也支持传入表达式字符串数组（如 `["tags contains 'architecture'", "archived != true"]`），系统自动以逻辑 `AND` 合并，降低 AI Agent 拼接复杂表达式的出错概率。
- **字面量类型规则**：
  - 表达式内双引号或单引号包裹的值严格按字符串处理（如 `"001"`、`"true"`、`""`）。
  - 未加引号的 `true` / `false` 识别为布尔值，`null` 识别为 `null`，合法数值格式识别为数字。
- **缺失字段与严格类型比较语义（禁止隐式强转）**：
  - **严格按类型比较**：数字仅与数字进行数值大小比较（如 `10 > 2`）；字符串仅与字符串按字典序比较（ISO-8601 日期字符串天然等价于时间先后，如 `"2026-12-04" > "2026-11-30"`）；布尔仅与布尔比较。
  - **类型不匹配处理**：当字段实际类型与条件字面量类型不一致时（例如条件 `priority >= 2` 遇到手写成 `"10"` 的记录，或 `"002" = 2`），一律判定为不匹配（`false`），不报错中断整批查询；MVP 阶段暂不提供针对历史脏数据的隐式或显式类型转换机制。
  - **缺失字段语义**：比较运算（`=`、`>` 等）遇到缺失字段时判定为不匹配（`false`），不报错中断整批查询；`!=` 对缺失字段同样默认判定为不匹配（避免筛选 `status != "done"` 时误捞出大量完全没有 `status` 字段的无关文件），需配合 `OR status not exists` 显式表达包含缺失字段。

#### 4.3.2 字段投影（`select`）

- 支持字符串数组形式传入字段列表（含嵌套路径与虚拟字段），如 `["_path", "id", "title", "meta.status"]`。
- 未指定 `select` 时（命令参数、`global.query.select` 与配置文件均未设置），返回每条记录的完整字段数据以及基础定位元字段（`_path`、`_format`）。
- 投影结果使用与 `select` 字符串逐字一致的扁平键，缺失字段值为 `null`（详见 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md)）。

#### 4.3.3 排序（`sort`）

- 支持字符串数组形式传入多字段排序规则，字段前缀 `-` 表示降序，无前缀或 `+` 表示升序（如 `["-updated_at", "title"]`）。
- **同类型自然排序**：数字按数值大小排序（`10 > 2`），字符串按字典序（UTF-8 / Unicode 码点序）排序，布尔按 `false < true` 排序。
- **跨类型确定性排序**：不同文件同一字段混写不同类型时，不做隐式强转，按固定类型优先级分组排序（`Boolean < Number < String < Array < Object`），确保排序结果确定且可预测。
- **空值与缺失值规则**：无论升序还是降序，字段缺失或值为 `null` 的记录统一排在结果末尾。
- **稳定兜底排序**：所有排序字段取值相同时，固定以 `_path` 升序作为最终决胜键（tie-breaker），保证跨平台结果顺序 100% 确定。

#### 4.3.4 分页与计数

- `limit`（非负整数）：限制最大返回记录数。
- `offset`（非负整数）：跳过前 `n` 条命中记录（先过滤排序，再应用 offset/limit）。
- `count`（布尔值）：为 `true` 时仅统计命中条件的总数，不返回完整记录列表（可用于快速探测集合规模）。

#### 4.3.5 `exec` 查询示例

`query` 命令的输出结构详见 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md)。

```bash
# 示例 1：筛选状态为 active 且优先级 >= 2 的条目，按更新时间倒序返回核心字段
filebase exec '{
  "version": 1,
  "commands": [
    {
      "cmd": "query",
      "root": "./items",
      "format": "json",
      "where": "status = '\''active'\'' AND priority >= 2",
      "sort": ["-updated_at"],
      "select": ["_path", "_dir", "id", "title", "status"]
    }
  ]
}'

# 示例 2：组合多个 where 条件数组，统计包含特定标签的 Markdown Front Matter 文档数量
filebase exec '{
  "version": 1,
  "commands": [
    {
      "cmd": "query",
      "root": "./notes",
      "format": "md",
      "where": ["tags contains '\''architecture'\''", "archived != true"],
      "count": true
    }
  ]
}'
```

### 4.4 批量修改与字段增删（`cmd: "update"`）

#### 4.4.1 目标选择一致性与全量修改保护

`update` 完整复用 `query` 的定位与筛选参数（`root`、`format`、`include`、`exclude`、`max_depth`、`where`）。AI Agent 可先用完全相同筛选参数的 `query` 预览命中集，确认无误后直接替换为 `update` 执行变更。

**全量修改保护（`all`）**：
- 当有效目标路径（`root`）为**目录**且未传入 `where` 条件时，`update` 默认拒绝执行（返回退出码 `1`，不触碰任何数据文件），并在输出中明确说明缺少筛选条件以及需提供 `where` 或显式设置 `"all": true`，防止因漏写筛选条件导致整目录文件被意外批量改写。
- 若确需对目录内全部受管文件执行修改，必须在命令对象中显式传入 `"all": true`（`global` 与配置文件均不允许预设 `all`）。
- 当目标路径为**单个文件**时，无需传入 `where` 或 `"all": true` 即可直接执行。

#### 4.4.2 核心字段变更操作（`ops`）

`update` 通过有序操作数组 `ops` 描述变更，单条 `update` 命令可同时组合多个操作；多个变更操作**严格按照 `ops` 数组顺序依次应用**于每条命中记录：

| 操作类型 (`op`) | JSON 操作对象结构 | 语义与边界规则 |
| :--- | :--- | :--- |
| **设置 / 更新字段** | `{"op": "set", "path": "<path>", "value": <json_value>}` | 目标路径存在则覆盖为新值；不存在则创建；嵌套路径中缺失的中间层级对象自动创建。 |
| **仅缺失时新增字段** | `{"op": "add", "path": "<path>", "value": <json_value>}` | 仅当目标路径**不存在**时写入新值；若字段已存在（即使当前值为 `null`、空字符串或 `false`），保持原值不动。适用于安全补齐新字段默认值。 |
| **删除字段** | `{"op": "unset", "path": "<path>"}` | 删除指定字段（含嵌套字段）；若目标字段原本不存在，视作无变化跳过，不报错。 |
| **重命名 / 移动字段** | `{"op": "rename", "from": "<old_path>", "to": "<new_path>", "overwrite": false}` | 将 `from` 的值迁移至 `to`（支持跨层级移动），并移除 `from`。若 `from` 不存在则跳过；若 `to` 已存在，**默认报错拒绝覆盖**以防误丢数据，仅当显式传入 `"overwrite": true` 时才覆盖。 |

**写回字段顺序规则**：
- **仅保留已有 Key 顺序**：更新已有字段保持原位；`set` / `add` 新增字段追加到所属对象末尾；同级 `rename`（如 `old` -> `new`）尽量原地替换键名；跨层级移动（如 `old` -> `nested.new`）移除旧键并追加到目标对象末尾。

**原生 JSON 强类型表达**：
- `set` 与 `add` 中的 `value` 直接采用原生 JSON 值表达（字符串 `"001"` / `"true"`、数字 `2`、布尔 `true`、空值 `null`、数组 `["a", "b"]`、对象 `{"k": "v"}`），不存在弱类型字符串字面量猜测或 Shell 引号剥离歧义。

#### 4.4.3 安全预览与变更输出控制

- **`dry_run` 预览模式（`"dry_run": true`）**：
  - 执行完整的目录扫描、条件筛选、变更计算、类型冲突检测与目标格式校验，但**绝对不执行任何磁盘写入**，默认输出含变更明细的预览结果（详见 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md)）。
- **无实质变化不落盘（No-op Skip）**：
  - 若某条命中记录在应用全部操作后逻辑数据未发生任何改变（例如 `add` 的字段已存在，或 `set` 的值与原值相同且类型一致），**不重写该磁盘文件**并计入 `unchanged`。借此避免无意义刷新文件修改时间（mtime）或破坏已有无关排版（如仅用于兼容的已有 MD 文件）。
- **变更输出控制（`verbose`）**：
  - 实盘执行默认（`"verbose": false`）仅输出统计汇总；显式传 `"verbose": true` 或 `"dry_run": true` 时输出字段级变更明细，具体结构以 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md) 为准。

#### 4.4.4 批量修改示例

```bash
# 示例 1：先干跑预览——归档草稿条目、强类型写入编码与数组、补齐版本号并迁移字段
filebase exec - <<'EOF'
{
  "version": 1,
  "global": {
    "root": "./items",
    "format": "json",
    "dry_run": true
  },
  "commands": [
    {
      "cmd": "update",
      "where": "status = 'draft'",
      "ops": [
        { "op": "set", "path": "status", "value": "archived" },
        { "op": "set", "path": "code", "value": "001" },
        { "op": "add", "path": "schema_version", "value": 2 },
        { "op": "add", "path": "tags", "value": ["v1", "pending"] },
        { "op": "rename", "from": "author_name", "to": "author.name" }
      ]
    }
  ]
}
EOF

# 示例 2：显式传入 all: true 对目录内全部受管文件补齐字段并删除废弃字段（实际落盘）
filebase exec - <<'EOF'
{
  "version": 1,
  "commands": [
    {
      "cmd": "update",
      "root": "./items",
      "format": "json",
      "all": true,
      "ops": [
        { "op": "add", "path": "schema_version", "value": 2 },
        { "op": "unset", "path": "legacy_flag" }
      ]
    }
  ]
}
EOF
```

### 4.5 AI Agent 交互契约与输出规范

- **严格无交互**：任何调用下（`exec`、`config`），绝不向终端弹出交互式输入提示或等待人工交互确认；在无 TTY 的自动化管道环境中保持完全一致的行为。
- **输出规范**：所有命令的输出格式（`stdout` 单行紧凑 JSON、`stderr` 静默）、三态 `status`、错误结构、`verbose` 行为与 `0`/`1` 退出码契约统一以 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md) 为准。

### 4.6 异常与边界场景规则

1. **损坏文件处理**：
   - 默认容错模式：单个 `.json`、`.md` Front Matter、`.yaml`/`.yml` 或 `.toml` 语法损坏时，记录为结构化错误（明确指出损坏文件路径与原因）并继续处理其余有效文件（若设置 `"strict": true`，则在任何坏文件出现时立即终止且在 `update` 写入前拒绝执行）。
2. **嵌套路径类型冲突与格式能力限制**：
   - 当执行 `set` 或 `add` 操作目标路径为 `a.b` 时，若现有数据中 `a` 存在且为标量（如字符串、数字）或数组而非对象，拒绝隐式覆盖 `a`；该文件标记为 `failed` 并明确报告路径冲突细节，原文件保持完整不动。
   - 若尝试向不支持 `null` 的 `.toml` 文件写入 `null` 值（含嵌套对象或数组内包含 `null`），拒绝隐式丢弃或类型转换；该文件隔离标记为 `failed` 并明确报告原因，原文件保持完好不动。
3. **Markdown Front Matter 边界隔离**：
   - 空 Front Matter（文件开头为 `---\n---`）解析为空对象 `{}`。
   - 正文中出现的 `---` Markdown 水平分割线不得被误判为 Front Matter 边界。
   - 文件开头非 `---` 的 `.md` 文件（如直接以 `# 标题` 开头，或前面有空行）视作纯正文文件直接忽略。
   - 内部以 `Document` 表示解析结果：`Data` 是有序结构化对象，`Body` 是仅用于 Markdown Front Matter 的不透明字节切片。`Body` 从闭合 `---` 行的行结束符之后开始；格式标识、路径和分隔符由对应层负责，不属于 `Document`。
   - 写回 `.md` 时仅替换开头的 Front Matter 区块及闭合分隔符，**分隔符之后的正文内容（包括正文内的排版、空格、代码块、末尾换行）逐字符完整保留**。
4. **保留字段修改拦截**：
   - 若 `update` 的 `ops`（`set`、`add`、`unset`、`rename`）涉及 `_path`、`_dir`、`_name`、`_format`，在执行任何文件读写前直接拒绝执行（返回退出码 `1`，零文件改动），并在输出中明确指出涉及的保留字段与出错位置。
5. **批量写入失败隔离**：
   - 单个文件的读写失败仅影响该文件自身状态；不允许因后续某个文件失败而导致先前已成功修改的文件处于损坏或半写入状态。
6. **全量目录修改拦截**：
   - 对目录执行 `update` 时，若未提供 `where` 且未显式指定 `"all": true`，在读写任何文件前直接拒绝执行（返回退出码 `1`，零文件改动），并在输出中明确说明缺少筛选条件及需传入 `where` 或 `"all": true`；目标为单文件时不受此限制。

---

## 5. 非功能性需求（NFRs）

### 5.1 跨平台读写规范

1. **编码与换行规范**：
   - 写入 `.json` / `.yaml` / `.yml` / `.toml` 文件严格采用 **UTF-8（无 BOM）** 与 **LF（`\n`）换行**，文件末尾保留单一换行符。
   - 写入 `.md` 文件的 Front Matter 区块采用 **UTF-8（无 BOM）** 与 **LF（`\n`）**；正文部分保持原有内容不被改写。
   - 读取阶段对带有 UTF-8 BOM 或 CRLF 换行的既有受管文件（`.json` / `.md` / `.yaml` / `.yml` / `.toml`）应兼容解析；当数据文件被实际修改并写回时，自动统一规范为 UTF-8 无 BOM + LF。
2. **序列化格式与 Key 顺序规则**：
   - JSON 与 YAML 固定使用 **2 空格缩进**，各格式均保留中文及所有非 ASCII 字符原样输出，不进行 `\uXXXX` 转义。
   - **保留已有 Key 顺序**：JSON、Markdown Front Matter、YAML 与 TOML 写回时按原文件字段顺序输出——已有字段原地保留位置，新增字段追加到所属对象末尾，同级重命名原地替换，跨层级移动追加到目标对象末尾。
   - **不承诺排版级保真**：仅保证字段（Key）顺序与数据值完整，不承诺保留原有非标准缩进、行内单行排版、YAML/TOML 注释或多余空行。
3. **路径跨平台标准化**：
   - 所有输出记录中的 `_path`、`_dir` 及错误报告中的相对路径，在 macOS 与 Windows 上均统一使用 POSIX 斜杠（`/`）。
   - 命令输入层（含全局 `-C` / `--workdir` 与各子命令路径参数）兼容 Windows 反斜杠路径输入，但在内部匹配与输出前统一规范化。
4. **安全原子写入与 Windows 并发容错**：
   - 任何文件修改均须先写入同目录下的临时文件并确保数据完整落盘，再通过原子替换覆盖目标文件，杜绝进程中断或崩溃造成源文件截断损坏。
   - 在 Windows 环境下，如因杀毒软件扫描或编辑器短暂锁定导致替换操作失败，须自动进行有限次短间隔重试；若重试后仍失败，必须清理临时文件并报错，保留原文件完好无损。

### 5.2 零目录侵入

- `exec`（`query` / `update`）在运行期间与运行结束后，不得在用户指定的数据目录中自动生成、修改或遗留任何临时文件（异常退出时亦应尽力清理）、配置文件、索引文件或状态文件；仅在用户显式执行 `filebase config set` / `config unset` 时按原子写入规范创建或更新 `.filebase/config.json`。

### 5.3 性能与规模预期

- 面向典型纯文本条目库规模（1,000 ～ 10,000 个独立条目文件），单次常规查询（含扫描、解析、过滤与排序）应具备秒级或亚秒级响应表现，满足 AI Agent 多轮交互调用的时效预期。

### 5.4 确定性

- 不依赖操作系统目录遍历的随机文件顺序、本地时区隐式格式化或哈希表随机迭代顺序；确保同一目录数据集与同一 `exec` 请求在 macOS 与 Windows 上产生一致的查询顺序、JSON 字段顺序与退出码。

---

## 6. 验收标准（Acceptance Criteria）与风险

### 6.1 MVP 验收标准

| 验收维度 | 可核验标准 |
| :--- | :--- |
| **`exec` 协议入口、版本校验与参数优先级** | `exec` 作为核心业务操作（`query`、`update`）唯一命令入口，支持位置参数 JSON 与标准输入 `-`；`version` 缺失、非法或不受支持时返回退出码 `1`、零落盘并在输出中明确指出版本错误；在 `exec` 中调用非核心命令（如 `config`）或未知 `cmd` 时预校验拒绝（返回退出码 `1`、零落盘）并指出非法命令位置；`global` 共享参数正确作用于所有命令，且禁止字段（`where`/`all`/`ops` 等）在 `global` 中出现时被预校验拦截并说明原因；参数优先级严格满足 `命令参数 > 全局参数（global） > 配置文件（.filebase/config.json） > 工具内置默认值`（列表字段整列表覆盖）；多命令按数组顺序执行且后续步骤可见前序落盘变更；执行前全量预校验，任一命令非法时整体返回退出码 `1` 且零文件改动，并在输出中精确定位出错命令与字段；原生 JSON 强类型（`"001"`、`"true"`、数组/对象）准确落盘无类型漂移。 |
| **目录发现与安全写入** | 对包含 `.json`、带 Front Matter `.md`、`.yaml`/`.yml`、`.toml`、纯正文 `.md` 及杂项附件的嵌套目录执行 `query` 与 `update`：纯正文 `.md` 与附件杂项被静默忽略，写回严格满足 UTF-8 无 BOM、LF、2 空格缩进（JSON/YAML）、中文不转义、保留已有 Key 顺序（新增追加末尾、同级重命名原地替换）与原子替换。 |
| **全局工作目录（`-C` / `--workdir`）** | 默认使用当前目录（`.`），并统一作用于 `exec` 与 `config`；`filebase -C <dir> <subcommand> ...` 与 `cd <dir> && filebase <subcommand> ...` 行为完全一致；相对路径 `root`/`--root` 与 `config`/`--config` 均基于有效工作目录解析，绝对路径不受影响，`_path` 与 `_dir` 仍相对于有效 `root`；工作目录参数格式非法、不存在、非目录或无权访问时均在扫描写入前中止并返回退出码 `1`（零文件改动且 `stdout` 输出明确指出路径与原因的结构化 JSON 错误）。 |
| **多格式查询能力** | 能对包含 `.json`、带 Front Matter `.md`、`.yaml`/`.yml` 与 `.toml` 的混合目录执行 `where`（含比较、`contains`、`in`、`exists`、`AND`/`OR`/`NOT` 及多条件数组串联）、`select`、`sort`（多字段及 `null`/缺失值置尾）、`limit`/`offset` 与 `count`，返回符合协议约定的结构化 JSON 结果。 |
| **类型语义与跨格式一致性** | JSON、YAML（`.yaml`/`.yml` 与 Front Matter）及 TOML 混合场景下，数字严格按数值大小比较与排序（`10 > 2`）；YAML 中 `yes`/`no` 与无引号日期（`2026-12-04`）保持为字符串，TOML 原生日期时间映射为 ISO-8601 字符串；严格类型比较拒绝隐式强转（`"10"` 不命中 `>= 2`，`"002" = 2` 判定为 `false`）；向 `.toml` 写入 `null` 时隔离报错为 `failed` 且不破坏原文件。 |
| **批量修改与字段增删** | 单条 `update` 命令的 `ops` 组合执行 `set`（含嵌套路径自动建层）、`add`（已有值不覆盖）、`unset`、`rename`（目标存在时默认拒写，`overwrite: true` 可覆盖），按数组顺序生效并准确更新磁盘文件；对目录目标执行 `update` 且未传 `where` 时默认拒绝（返回退出码 `1` 且零落盘，并在输出中明确提示缺失筛选条件及如何指定 `where` 或 `"all": true`），显式传 `"all": true` 后可执行全量修改，单文件目标无需 `all` 即可修改。 |
| **`dry_run`、`verbose` 与幂等跳过** | 传 `"dry_run": true` 后目标目录内所有文件修改时间与字节内容零变化并默认输出变更明细；实盘默认（`verbose: false`）仅输出统计、传 `verbose: true` 时输出变更明细；逻辑数据无变化的命中文件不被重写并计入 `unchanged`。 |
| **MD 正文零破坏** | 对含复杂正文（多级标题、`---` 分割线、代码块、末尾空行、中文排版）的 `.md` 文件执行 Front Matter `update` 后，正文部分字节级一致未改动。 |
| **AI 契约与异常隔离** | 非法表达式或修改保留字段（`_path` 等）返回退出码 `1` 且零文件改动，单文件 JSON 损坏或嵌套路径类型冲突时精确隔离报错且其余正常文件无损坏；所有正常与错误输出严格符合 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md)。 |
| **可选项目配置与管理（独立 `config`）** | 无 `.filebase/config.json` 时完全开箱即用；存在合法 `.filebase/config.json` 时自动生效预设参数，在 `exec` 中严格遵循 `命令参数 > global > 配置文件 > 默认值`（`no_config: true` 可禁用、`config` 可显式指定）；支持通过独立 `config show`/`get`/`set`/`unset`（含 `--dry-run`）安全读取、按需创建与修改配置，写入前严格校验白名单键与值类型（非法配置返回退出码 `1`、不破坏原配置并在输出中明确指出配置文件或非法键值），落盘遵循跨平台 JSON 原子写入规范；`.filebase/` 目录永不作为业务数据被扫描或修改，且 `exec`（`query`/`update`）绝不隐式创建 `.filebase/` 目录。 |
| **跨平台与零污染** | 在 macOS 与 Windows 上针对同一份数据运行相同 `exec` 请求或 `config` 命令，输出的 JSON 报告及落盘文件内容完全一致（路径均为 `/`）；执行前后数据目录内无工具自动新增的配置、缓存或残留临时文件。 |

### 6.2 关键风险与应对策略

| 风险点 | 风险描述 | 应对策略 |
| :--- | :--- | :--- |
| **批量误修改风险** | CLI 无交互确认，若漏传 `where` 或条件写宽可能导致大量文件被意外修改。 | 对目录目标未传 `where` 时默认拒绝执行，必须显式传入 `"all": true` 才允许全量修改；同时保持 `query` 与 `update` 筛选参数 100% 一致，引导“先 `query` / `dry_run: true` 预览，再实盘 `update`”的标准作业习惯；`rename` 默认拒绝覆盖已有目标字段。 |
| **YAML / TOML / Front Matter 注释与排版重排** | 写回 YAML、TOML 或 Markdown Front Matter 时，原有的注释、空行或手工行内风格可能因重新序列化而被重排。 | 在文档与规则中明确约定：仅保障逻辑数据完整、已有 Key 顺序保留与 Markdown 正文逐字符保留，不承诺保留 YAML、TOML 及 Front Matter 区块内部的注释、空行与手工排版样式。 |
| **协议演进与参数优先级误用风险** | `exec` 协议引入 `version`、`global` 与 `.filebase/config.json` 三层参数配置后，可能因字段版本不兼容、列表拼接歧义或全局条件透传导致预期外结果。 | 强制要求并预校验顶层 `version` 字段；明确 `命令参数 > 全局参数（global） > 配置文件 > 默认值` 四级优先级与列表整列表覆盖语义；禁止 `global` 与配置文件预设 `where`、`all` 或 `ops`，确保每条变更命令的作用范围与修改动作清晰可见。 |
| **Windows 文件锁占用** | Windows 下部分编辑器、云盘同步或杀毒软件可能短暂锁定文件，导致原子替换偶发失败。 | 明确规定 Windows 替换失败时的短间隔自动重试策略；重试耗尽后清理临时文件并隔离上报为单文件 `failed`，确保源文件不受破坏。 |
