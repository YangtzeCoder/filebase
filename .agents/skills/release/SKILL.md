---
name: release
description: 准备并执行 filebase 发版流程（发版前 Git 只读检查、选择并校验 SemVer 版本号、运行测试、更新 CHANGELOG.md、同步 VERSION 与 SKILL.md 元数据、提交并打 Tag，以及在确认 Release 资产就绪后推送 Tag 与分支）。仅限用户手动显式调用，严禁自动触发。
disable-model-invocation: true
metadata:
  internal: true
---

# filebase 发版流程

严格按顺序完成以下 5 步，每步必须通过前置校验或用户确认后才能进入下一步：

- [ ] 1. 发版前只读检查（工作区、版本与 Git 上下文）
- [ ] 2. 确定并校验 SemVer 版本号
- [ ] 3. 运行测试、更新 `CHANGELOG.md`、同步版本文件、提交并打 Tag
- [ ] 4. 仅推送 Tag（此时**严禁**推送分支）
- [ ] 5. 确认 7 个 Release 资产全部就绪后，推送分支

> **核心红线**：默认分支上的 `skills/filebase/VERSION` 必须始终指向**已正式发布二进制资产**的版本。因此必须先推 Tag 等 CI 产出全部资产，确认就绪后再推分支；全程严禁 `git push --force`、覆盖已有 Tag 或自动暂存/提交无关改动。

## 1. 发版前只读检查

在仓库根目录（`git rev-parse --show-toplevel`）执行：

1. **检查工作区**：运行 `git status --porcelain`。
   - 若 `git diff --quiet` 或 `git diff --cached --quiet` 返回非零：立即中止，提示用户先处理已跟踪文件的未提交改动。
   - 若仅存在未跟踪文件：列出文件并向用户确认是否继续（后续仅暂存发版相关文件）。
2. **收集上下文**：
   - 读取 `skills/filebase/VERSION` 与 `skills/filebase/SKILL.md` 的 `metadata.version`（检查二者是否一致）。
   - 获取 `git branch --show-current`、`git tag --sort=-v:refname | head -n 5`、`git remote -v`。
   - 获取待发布提交：有历史 Tag 时运行 `git log <latest-tag>..HEAD --oneline`，无 Tag 时运行 `git log -n 10 --oneline`。

## 2. 确定并校验版本号

1. 向用户输出简明摘要：当前分支、当前 `VERSION`、最新 Tag（或“无”）、已配置 remote 与待发布提交。
2. 基准版本取最新 `v*` Tag（去掉 `v`），无 Tag 时取 `skills/filebase/VERSION`。按固定顺序列出候选项（**不要把推荐项调到第一位**），仅在唯一推荐项后标注 `（推荐：<原因>）`，并始终允许用户输入自定义 SemVer：

   | 场景 | 固定选项顺序 | 推荐规则 |
   | --- | --- | --- |
   | 首次发版（无 `v<current>` Tag） | 1. `<current>` 2. `<patch>` 3. `<minor>` 4. `<major>` | 默认推荐 `<current>` |
   | 常规发版（已有 `v<current>` Tag） | 1. `<patch>` 2. `<minor>` 3. `<major>` | `0.x` 含新功能/破坏性变更推 `<minor>`；仅修复/文档推 `<patch>`；`1.0+` 破坏性变更推 `<major>` |

3. 校验选定版本：去除可能的前导 `v`，必须匹配 `^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`，且 `git rev-parse -q --verify refs/tags/v<VERSION>` 必须失败（若本地 Tag 已存在则中止重选）。

## 3. 测试、Release 说明、版本同步与打标

1. **运行测试**：执行 `go test ./...`。任一失败即中止，不修改任何文件。
2. **更新 `CHANGELOG.md`（可选）**：
   - 基于 `git log <latest-tag>..HEAD --no-merges`（必要时结合关键文件变更）草拟面向用户的说明，按 `### 不兼容变更` / `### 新增` / `### 修复` / `### 变更` / `### 文档` 归类（仅保留非空分组）；若存在不兼容更新，必须在 `### 不兼容变更` 中明确说明受影响的参数/行为及迁移或替代方案。
   - 请用户确认、修改或跳过（跳过时 CI 将自动生成提交列表）。
   - 确认写入时：更新根目录 `CHANGELOG.md`（不存在则创建，首行为 `# Changelog`，UTF-8 无 BOM + LF），在最上方插入 `## v<VERSION> (YYYY-MM-DD)` 区块（GitHub 与 CNB CI 会自动提取该区块）。
3. **同步并复核版本文件**（UTF-8 无 BOM + LF）：
   - 将 `skills/filebase/VERSION` 写为 `<VERSION>`（无 `v` 前缀，末尾单个 LF）。
   - 仅更新 `skills/filebase/SKILL.md` frontmatter 中的 `metadata.version` 为 `"<VERSION>"`。
   - 复核两处版本值均严格等于 `<VERSION>`。
4. **提交与打 Tag**：
   - 检查 `git diff -- skills/filebase/VERSION skills/filebase/SKILL.md CHANGELOG.md` 及 `CHANGELOG.md` 是否为新增文件：
     - 有变更：仅 `git add` 上述变更文件，执行 `git commit -m "chore(release): v<VERSION>"`。
     - 无变更（如首次发版且未写 `CHANGELOG.md`）：确认 `HEAD` 已包含版本文件后跳过 commit。
   - 执行 `git tag v<VERSION>`。

## 4. 推送 Tag（暂不推分支）

1. **无 remote**：输出标准后续顺序并结束：`1. git push <remote> v<VERSION>` → `2. 等待 CI Release 资产全部就绪` → `3. git push <remote> <branch>`。
2. **有 remote**：CNB 与 GitHub 共用单分支历史与同一 Tag。询问用户立即推送 `v<VERSION>` 到哪些 remote（支持单选或多选），或选择“暂不推送”。
   - 暂不推送：输出上述标准顺序并结束。
   - 确认推送：对选定 remote 仅执行 `git push <remote> v<VERSION>`。

## 5. 核验资产并推送分支

> 仅在 Step 4 已推送 Tag 后执行。

1. **核验全部 7 个 Release 资产（非 Draft）**：
   - `filebase-v<VERSION>-darwin-arm64`、`filebase-v<VERSION>-darwin-amd64`、`filebase-v<VERSION>-linux-arm64`、`filebase-v<VERSION>-linux-amd64`、`filebase-v<VERSION>-windows-amd64.exe`、`filebase-v<VERSION>-windows-arm64.exe`、`checksums.txt`。
   - 若环境支持联网或平台 CLI（`gh` / `curl`），检查已推送平台的 `checksums.txt`（CNB：`https://cnb.cool/xiong/filebase/-/releases/download/v<VERSION>/checksums.txt`；GitHub：`https://github.com/YangtzeCoder/filebase/releases/download/v<VERSION>/checksums.txt`）是否可访问且包含全部 6 个二进制条目；否则提示用户到 Release 页面核对。
2. **确认后推送分支**：请用户明确确认全部 7 个资产已就绪并同意推送分支，或选择暂不推送。
   - 确认推送：对 Step 4 已推送 Tag 的 remote 执行 `git push <remote> <branch>`，汇总版本号、Commit SHA、Tag、已推送 remote 与分支。
   - 暂不推送：输出 `git push <remote> <branch>` 并结束。
