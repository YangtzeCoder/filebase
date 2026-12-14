# AGENTS.md

## 产品定位

`filebase` 是一款跨平台（macOS + Windows）、零配置开箱即用、面向 AI Agent 与自动化脚本的纯文本结构化数据 CLI 工具，将本地目录中的 JSON、Markdown Front Matter、YAML 与 TOML 文件视为逻辑记录进行查询与批量修改。

## 明确不做（Non-Goals）

- **不引入数据库或守护进程**：纯本地文件系统工具，无索引库、缓存库或后台服务。
- **不隐式污染用户数据目录**：核心业务命令（`exec`）绝不在数据目录创建或残留配置、缓存、索引或锁文件；仅在显式执行 `config` 写命令时管理 `.filebase/config.json`，且 `.filebase/` 永久排除在业务数据扫描之外。
- **不改写 Markdown 正文**：仅解析与修改 Front Matter 区块，写回时正文逐字节完整保留。
- **不提供交互界面或内置版本控制**：严格无交互（不弹确认提示、无 GUI/TUI），不内置 Git 提交或外部备份逻辑。
- **不暴露松散的核心业务子命令**：核心数据读写统一收敛于 `exec` 结构化 JSON 协议入口。

## 核心契约与安全底线

- **输出与退出码契约**：除显式帮助请求外，`stdout` 固定输出单行紧凑 JSON（UTF-8 原样保留非 ASCII），`stderr` 静默；顶层状态仅取 `"ok"`（退出码 `0`）或 `"failed"`（退出码 `1`），不设 `warnings`。
- **零破坏原子写入**：写盘一律采用同目录临时文件 + 原子替换（Windows 下含短暂锁重试与失败清理）；逻辑无变化的文件不重写磁盘；单文件失败彼此隔离，不破坏原文件或其他文件。
- **格式与类型语义**：写回文件统一规范为 UTF-8（无 BOM）+ LF，保留已有 Key 顺序与非 ASCII 原样字符（不承诺保留注释、空行或手工排版）；严格类型语义，不做隐式类型强转。
- **防误改与全量预校验**：执行任何文件读写前完成请求与配置全量预校验，任一校验失败即零落盘中止；目录级全量修改须显式确认；全局参数与项目配置禁止预设筛选条件或写操作；内置只读元字段禁止修改；默认不跟随符号链接。
- **跨平台强确定性**：输出与匹配路径统一 POSIX `/`；扫描与排序结果不依赖操作系统目录遍历顺序或哈希随机迭代顺序。

## 目录结构

- `cmd/filebase/`：程序入口（`main.go`），调用 `internal/cli.Execute` 并返回进程退出码。
- `internal/cli/`：CLI 命令定义（`root`、`exec`、`config`）、请求与参数全量预校验及执行编排。
- `internal/config/`：项目配置 `.filebase/config.json` 的读写、字段校验与默认值合并。
- `internal/fs/`：目录扫描与文件发现、内置只读元字段（`_path`/`_dir`/`_name`/`_format`）、文件读取及同目录原子写入。
- `internal/codec/`：JSON、Markdown Front Matter、YAML 与 TOML 四种格式的编解码实现。
- `internal/model/`：核心数据模型，包括有序对象（`OrderedObject`）、强类型值（`Value`）、文档（`Document`）与点分路径解析。
- `internal/query/`：`where` 表达式解析与求值，以及筛选、字段投影、排序、分页和计数逻辑。
- `internal/update/`：字段更新操作执行、变更对比与单文件写回（含 `dry_run`）。
- `internal/output/`：统一单行紧凑 JSON 响应结构、顶层状态与退出码映射。
- `internal/errs/`：统一错误码、错误对象定义与多错误收集器。

## 开发原则

1. **以代码为唯一事实来源**：本文档仅记录产品定位、明确边界（Non-Goals）、核心不变量、目录导航与开发约束；具体命令协议、字段定义、参数校验、输出结构与行为细节一律以当前代码及测试为准。日常功能迭代无需为实现细节同步更新本文档，仅当产品边界、核心底线、顶层包结构或开发规范变更时更新。
2. **只实现当前必要内容**：以当前已要求实现的功能为边界编写代码，不为尚未实现或计划将来实现的功能预留代码、抽象或扩展点。
3. **单元测试适度且有针对性**：单元测试只覆盖关键行为与关键边界情况，不测试显而易见的逻辑、简单访问器、常量或语言/框架本身的行为，也不以追求覆盖率为目的。开发过程中可编写必要的临时测试辅助验证，但需在临时测试函数上方统一添加注释 `// TEMP-TEST-REMOVE: Remove this temporary test before delivery.`，并在交付前清理完毕，仅保留确有必要的测试。
4. **严格控制外部依赖**：保持纯 Go（不引入 CGO），优先使用标准库与现有依赖；如需引入新的第三方库，必须先征得用户明确同意。
5. **版本号专用于二进制发版**：`skills/filebase/VERSION`、`skills/filebase/SKILL.md` 的 `metadata.version` 与 `v*` Git Tag 仅用于管理编译发布的二进制版本，并保持三者同步。仅修改 Skill 文档、参考资料或引导脚本且不涉及未发布的 CLI 代码变更时，直接提交并推送默认分支即可，**严禁**私自改动版本号或触发发版；且默认分支上的 Skill 内容须与当前已发布的二进制版本保持兼容。

## Agent skills

### Issue tracker

Issues and specs are tracked as local markdown files under `.scratch/<feature>/`. See `docs/agents/issue-tracker.md`.

### Triage labels

Default five-role triage label vocabulary (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context repo (`GLOSSARY.md` and `docs/adr/` at the repo root). See `docs/agents/domain.md`.

