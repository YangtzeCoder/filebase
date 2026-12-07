# filebase

> 项目仍在开发中。

面向 AI Agent 的零配置、跨平台（macOS / Linux / Windows）纯文本结构化数据工具，可将本地目录中的 JSON（`.json`）、Markdown Front Matter（`.md`）、YAML（`.yaml` / `.yml`）和 TOML（`.toml`）文件视为逻辑记录进行查询与批量修改。

`filebase` 的 CLI 主要作为底层能力提供给 AI Agent Skill 调用，让 Agent 在不依赖数据库或手写一次性脚本的前提下，安全、确定性地处理本地结构化文本目录。

## 为什么做 filebase

AI Agent 天生擅长阅读和编辑纯文本文件，而传统的数据库管理系统往往需要连接、建表或维护独立服务，不符合 Agent 以文件系统为中心的工作方式，用起来既不自然也不高效。

另一方面，当文件数量增多时，仅靠 Agent 逐个读取和编辑文件来做筛选、统计或批量修改状态，又会消耗大量上下文且容易改坏格式。

`filebase` 是围绕 Agent 特点做的一次尝试——**把本地纯文本文件目录直接当作轻量数据库来用**，用更适合 Agent 的方式管理结构化状态与文本内容：既保留纯文本天然对 Agent 友好、直观可读、易于版本控制的优势，又补齐按条件查询与安全批量更新的能力。

例如，你可以直接向 AI Agent 描述这类查询与批量维护需求：

- 「统计 `docs/` 下所有 `status` 为 `draft` 且包含 `todo` 标签的 Markdown 文件数量」
- 「列出 `posts/` 下最近 20 篇已发布文章的标题、路径和作者，按日期倒序」
- 「把 `configs/` 中 `env = 'staging'` 的 YAML 文件里的 `owner` 字段重命名为 `maintainer`，先预览改动再执行」

## 核心能力

- **统一结构化查询**：支持强类型 `where` 条件表达式（`=`, `!=`, `>`, `>=`, `<`, `<=`, `contains`, `in`, `exists` / `not exists` 与 `AND` / `OR` / `NOT` 组合）、嵌套点分路径、字段投影（`select`）、多字段排序、分页以及仅计数（`count`）。
- **安全批量修改**：支持嵌套字段 `set`、`add`、`unset`、`rename`，可按需使用 `dry_run` 预览匹配数量与字段变更。
- **灵活的目录发现**：按文件格式、`include` / `exclude` glob 规则与扫描深度精准限定范围；默认跳过 `.git`、`node_modules` 与符号链接，且永久忽略 `.filebase/`。
- **零配置开箱即用**：不在数据目录残留缓存、索引或锁文件；如有需要，也支持通过 `.filebase/config.json` 配置默认查询与扫描选项。

## 安装 Skill

可通过 `npx skills` 一并安装本仓库提供的两个配套 Skill：

- **`filebase`**：对已存在的结构化文本目录执行日常查询、统计与安全批量更新。
- **`filebase-init`**：引导用户从零设计、初始化或无损迁移纯文本结构化文档体系（含目录结构、存储模式、命名编码、按状态分段的自动索引、按需沉淀的复用脚本/请求 JSON/新增条目 Skill，以及 `AGENTS.md` 接入）。

- **从 GitHub 安装**：

  ```sh
  npx skills add YangtzeCoder/filebase
  ```

- **从 CNB 安装**：

  ```sh
  npx skills add https://cnb.cool/xiong/filebase.git
  ```

- **安装指定版本**（通过 `#<tag>` 指定，将 `v0.1.0` 替换为目标发布 Tag）：

  ```sh
  # GitHub
  npx skills add "YangtzeCoder/filebase#v0.1.0"

  # CNB
  npx skills add "https://cnb.cool/xiong/filebase.git#v0.1.0"
  ```

> 如需全局安装供所有项目使用，可在命令末尾添加 `-g`（例如 `npx skills add YangtzeCoder/filebase -g`）。

### 二进制缓存与清理

Skill 运行时会按版本缓存对应平台的 `filebase` 可执行文件，默认保存位置如下：

- **macOS / Linux**：`~/.cache/filebase/bin/v<version>/filebase`（若设置了 `XDG_CACHE_HOME`，则为 `$XDG_CACHE_HOME/filebase/bin/v<version>/filebase`）
- **Windows**：`%LOCALAPPDATA%\filebase\bin\v<version>\filebase.exe`

该目录仅存放缓存的可执行文件，不含任何用户数据或项目配置，**可随时放心删除**（直接删除整个 `~/.cache/filebase` 或 `%LOCALAPPDATA%\filebase` 目录即可）；后续再次调用时会自动重新下载。

## 设计与安全保证

- **不破坏原文件**：写操作前进行全量预校验，采用同目录临时文件原子替换；无逻辑变更时不重写磁盘。
- **保留 Markdown 正文**：仅修改 Front Matter 区块，正文逐字节保留。
- **行为可预测**：无交互提示、不引入后台进程或索引库、默认不跟随符号链接；目录级全量修改需显式确认。

## 参考文档

如需了解 Skill 用法、底层 `exec` 协议或配置与格式细节，可查阅：

- [filebase Skill 使用说明与完整协议参考](./skills/filebase/SKILL.md)
- [filebase-init Skill 文档体系初始化引导](./skills/filebase-init/SKILL.md)

## 许可证

[MIT License](./LICENSE)
