# AGENTS.md

## 项目简介

`filebase` 是一款跨平台、面向 AI Agent 的纯文本结构化数据 CLI 工具，支持对本地 JSON、Markdown Front Matter、YAML 和 TOML 文件进行查询与批量修改。

## 现有文档

- `docs/PRD.md`：产品需求文档（v0.1），包含产品定位、需求范围（MVP 与后续规划）、数据模型及核心协议与命令设计。
- `docs/DEV_PLAN.md`：Go 语言技术选型（`spf13/cobra`、`participle/v2` 等）与分阶段开发顺序规划（Phase 0 ~ Phase 6）。

## 文档维护规范

每当新增、修改或删除 `docs/` 下的任何文档时，必须同步检查并更新以下内容，确保全仓库文档一致：

1. **同步关联文档**：根据变更范围联动更新 `docs/` 下所有关联文档（含 `docs/PRD.md`、`docs/DEV_PLAN.md` 及其引用的子规范文档），不得出现互相矛盾的描述或失效引用。
2. **同步目录与引用**：若在 `docs/` 中新增、重命名或删除文件，必须同步更新 `docs/DEV_PLAN.md` 中的目录结构树及 `docs/PRD.md`、`docs/DEV_PLAN.md` 中的相关引用（本文件仅直接引用 `docs/PRD.md` 与 `docs/DEV_PLAN.md`）。
3. **单一事实来源（Single Source of Truth）**：已有独立子规范文档定义的细节以对应子规范为准；其他文档只做引用，不重复或改写相关细节。
