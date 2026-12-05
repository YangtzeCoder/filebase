# filebase 开发顺序与技术选型规划

本文档基于 [PRD.md](./PRD.md)（v0.1）与 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md)，明确 `filebase`（Go 语言实现）的技术选型与分阶段开发顺序；所有命令输出格式与错误结构均以 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md) 为准。

---

## 1. 技术选型

| 模块 | 选型方案 | 说明 |
| :--- | :--- | :--- |
| **编程语言** | Go | 跨平台单二进制分发（macOS + Windows），零运行时依赖。 |
| **CLI 框架** | `github.com/spf13/cobra` | 承载 `exec`、`config`、`help` 子命令及 `--help`/`--version`。 |
| **`where` 表达式解析** | `github.com/alecthomas/participle/v2` | 声明式定义 `where` 语法树（比较、`contains`、`in`、`exists`、`AND`/`OR`/`NOT`、括号分组），生成强类型 AST 后独立求值。 |
| **Glob 路径匹配** | `github.com/bmatcuk/doublestar/v4` | 原生支持 `**` 与统一 POSIX `/` 相对路径匹配。 |
| **YAML 编解码** | `gopkg.in/yaml.v3` | 基于 `yaml.Node` 手动转换，保留已有 Key 顺序，严格执行 YAML 1.2 Core Schema（`yes`/`no`、无引号日期保持字符串）。 |
| **JSON 编解码** | 自定义保序序列化 + `encoding/json` | 保留已有 Key 顺序，2 空格缩进、UTF-8 无 BOM、LF、禁用 `\uXXXX` 非 ASCII 转义。 |
| **TOML 编解码** | `github.com/BurntSushi/toml`（辅助 `MetaData.Keys()` 保序）或自定义保序编码 | 解析时原生日期时间统一映射为 ISO-8601 字符串；写回时保留 Key 顺序并拒绝 `null` 值。 |

---

## 2. 推荐目录结构

```text
filebase/
├── cmd/filebase/         # 程序入口（main.go）
├── internal/
│   ├── errs/             # 统一 Error 结构（code/at/msg）、强类型 Code 常量集中管理、构造与多错误汇总
│   ├── output/           # 统一响应信封、ChangeOp、单行紧凑 JSON 写出与 0/1 退出码映射
│   ├── cli/              # Cobra 命令定义与 flag 绑定（exec / config）
│   ├── model/            # 保序统一数据模型（OrderedObject / Value / 虚拟元字段）
│   ├── codec/            # JSON / YAML / Markdown Front Matter / TOML 解析与保序序列化
│   ├── fs/               # 跨平台安全 I/O（BOM/CRLF/原子替换/Windows重试）与目录发现
│   ├── config/           # .filebase/config.json 加载、白名单校验与四级优先级合并
│   ├── query/            # participle/v2 where 解析求值、select 投影、sort、分页计数
│   ├── update/           # ops 算子执行、路径冲突与保留字段校验、dry_run 与 diff 摘要
│   └── exec/             # exec 协议解析、全量预校验、顺序执行与响应汇总
├── docs/
│   ├── PRD.md
│   ├── OUTPUT_SPEC.md
│   └── DEV_PLAN.md
├── go.mod
└── AGENTS.md
```

---

## 3. 分阶段开发顺序

采用**自底向上、每层可独立单元测试**的推进节奏：

### Phase 0：工程骨架与基础契约
- **目标**：初始化 `go.mod` 与目录骨架，引入 `cobra`、`participle/v2`、`yaml.v3`、`doublestar/v4` 等核心依赖。
- **交付物**：
  - `errs`：统一 `Error` 结构（`code`/`at`/`msg`，实现 `error` 接口）、强类型 `Code` 及按实现进度渐进维护的常量集中定义、构造函数与批量预校验多错误收集器。
  - `output`：统一响应信封、`ChangeOp`（`update`/`config` 共用）、单行紧凑 JSON 写出（UTF-8 原样非 ASCII、`stderr` 静默）与 `0`/`1` 退出码映射（严格以 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md) 为准）。
  - 可编译运行的最小 Cobra 根命令骨架（`exec`、`config`）。

### Phase 1：保序统一数据模型与四格式编解码
- **目标**：建立不依赖 Go `map` 随机迭代的统一数据底座，屏蔽格式差异。
- **交付物**：
  - `model`：保序对象 `OrderedObject` 与 6 种统一类型（`Null`、`Bool`、`Number`、`String`、`Array`、`Object`），支持点分路径读写、同级原地重命名、跨级移动、深拷贝与逻辑等值比较。
  - `codec`：
    - 各格式编解码器实现统一的 `Codec` 解码/编码接口；解码结果显式区分有效但应忽略的输入，格式选择由调用方负责。
    - **JSON**：顶层非 Object 识别（默认静默忽略、`strict` 下报错）、保序 2 空格输出、中文不转义。
    - **YAML**：基于 `yaml.Node` 严格解析（`yes`/`no`/`on`/`off` 与无引号日期保留为字符串，拒绝旧版八进制），保序 2 空格输出。
    - **Markdown Front Matter**：首行 `---` 至闭合 `---` 边界解析，空 Front Matter 解析为 `{}`，以 `Document` 分离结构化数据与原样 `Body` 字节切片；具体表示和正文边界以 [PRD.md 第 4.6 节](./PRD.md#46-异常与边界场景规则) 为准。
    - **TOML**：原生日期时间转 ISO-8601 字符串，写回保序并拦截 `null` 值。
- **验证重点**：四格式往返（Round-trip）Key 顺序测试、YAML 1.2 边界测试、MD 正文字节级对比测试。

### Phase 2：跨平台安全 I/O 与文件发现
- **目标**：实现零污染、跨平台一致的文件扫描与安全写盘能力。
- **交付物**：
  - 安全读写：读取兼容 UTF-8 BOM 与 CRLF；写入采用“同目录临时文件 + 原子替换”，并在 Windows 下实现短暂文件锁重试及失败清理。
  - 文件发现：递归扫描（不跟随目录符号链接）、POSIX `/` 路径规范化、按 `_path` 字典序稳定排序、`max_depth`、`format` 过滤、`include`/`exclude` Glob 匹配、默认忽略 `.git`/`node_modules`（显式路径除外）、**永久排除 `.filebase/`**。
  - 元字段注入：为每条记录生成只读虚拟字段 `_path`、`_dir`、`_name`、`_format`。
- **验证重点**：BOM/CRLF 兼容、`.filebase/` 永久隔离、POSIX 路径与确定性排序测试。

### Phase 3：配置系统与参数优先级合并
- **目标**：支持可选项目配置与四级参数覆盖语义。
- **交付物**：
  - `.filebase/config.json` 定位（`config` / `--config` / `no_config` / 默认路径）、严格白名单键校验与类型校验（禁止 `where`/`all`/`ops`/`overwrite`）。
  - 四级优先级合并器：`命令参数 > global > 配置文件 > 工具内置默认值`（列表字段整列表覆盖、`global.query` 映射）。
- **验证重点**：非法配置预校验拦截（零落盘、退出码 `1`，错误输出符合 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md)）、四级优先级与列表覆盖单测。

### Phase 4：查询引擎（`query`）
- **目标**：完成结构化查询过滤、投影、排序与分页能力。
- **交付物**：
  - 基于 `github.com/alecthomas/participle/v2` 的 `where` 语法定义与 AST 求值器：支持 `=`、`!=`、`>`、`>=`、`<=`、`<`、`contains`、`in`、`exists`、`not exists`、`AND`/`OR`/`NOT`、`(...)` 及数组条件 `AND` 串联。
  - 严格类型比较（禁止隐式强转；缺失字段对比较运算含 `!=` 返回 `false`）。
  - `select`（扁平键与请求逐字一致，缺失字段补 `null`）、`sort`（多字段 `-`/`+`、跨类型固定顺序 `Boolean < Number < String < Array < Object`、`null`/缺失置尾、`_path` 兜底）、`limit`/`offset`/`count`。
- **验证重点**：表达式优先级与引号字面量测试、严格类型边界测试、多字段排序稳定性测试。

### Phase 5：变更引擎（`update`）
- **目标**：实现安全批量字段改写。
- **交付物**：
  - `update`：按顺序执行 `set`（自动建层与标量/数组路径冲突报错）、`add`、`unset`、`rename`（同级原地/跨级末尾、`overwrite` 控制）。
  - 安全防线：保留虚拟字段拦截、目录未传 `where` 需 `"all": true`、`dry_run` 零落盘、逻辑无变化跳过（`unchanged`）、`verbose` 按需变更明细与单文件错误隔离。
- **验证重点**：`dry_run` 零修改验证、No-op 不刷新 mtime 验证、TOML `null` 隔离报错、MD 正文零破坏验证。

### Phase 6：`exec` 协议编排与 CLI 整合
- **目标**：完成面向 AI Agent 的标准协议入口、辅助子命令接线与端到端验证。
- **交付物**：
  - `exec` 子命令（支持参数 JSON 与 stdin `-`）：**执行前全量预校验**（`version`、`cmd` 白名单、`global` 禁区、各命令合法性，失败即中止且零落盘）、多命令顺序执行、`strict` 中断与 `skipped` 状态，输出严格以 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md) 为准。
  - `config`（`show`/`get`/`set`/`unset` + `--dry-run` / `--verbose`）Cobra 子命令完整接线，输出严格以 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md) 为准。
- **验证重点**：覆盖 [PRD.md](./PRD.md) 第 6.1 节全部 MVP 验收标准与 [OUTPUT_SPEC.md](./OUTPUT_SPEC.md) 输出契约的端到端集成测试（macOS + Windows 行为一致性）。
