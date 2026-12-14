---
name: release
description: >-
  Prepare and execute a filebase release (check git state, ask the user to
  choose a SemVer version, run tests, update CHANGELOG.md release notes, sync
  VERSION and SKILL.md metadata.version, create release commit and tag,
  optionally push the tag, and push the branch after confirming all release
  assets are published). Manual invocation only; never trigger automatically.
disable-model-invocation: true
metadata:
  internal: true
---

# filebase 发版流程（仅手动触发）

> 本技能仅在用户手动显式指定或调用时执行；严禁在日常开发中自动触发。

## 交互原则（兼容任意 Agent）

- 凡涉及让用户选择或确认的步骤，优先使用当前环境的交互式提问/选择工具发起单选提问（无需绑定特定工具名）；若当前环境未提供交互式提问工具，则在对话中清晰列出编号候选项并等待用户回复确认。
- 涉及版本号选择时，除给出标准 SemVer 候选项外，始终允许用户自定义输入合法的 SemVer 版本号（如 `0.2.0-rc.1`）。

## Step 1: 发版前只读检查

在仓库根目录（`git rev-parse --show-toplevel`）依次执行只读检查：

1. **检查工作区状态**：运行 `git status --porcelain`。
   - 若存在未提交的已跟踪文件改动（`git diff --quiet` 或 `git diff --cached --quiet` 返回非零），立即中止并提示用户先提交或暂存，不自动提交无关变更。
   - 若仅存在未跟踪文件，向用户明确列出并确认是否继续（后续仅暂存版本文件，不会提交未跟踪文件）。
2. **收集版本与 Git 上下文**：
   - 读取 `skills/filebase/VERSION`（当前版本）以及 `skills/filebase/SKILL.md` frontmatter 中的 `metadata.version`（检查是否与 `VERSION` 一致）。
   - 查看当前分支（`git branch --show-current`）、已有 Tag（`git tag --sort=-v:refname | head -n 5`）与已配置远程（`git remote -v`）。
   - 查看待发布提交记录（存在历史 Tag 时运行 `git log <latest-tag>..HEAD --oneline`，尚无 Tag 时运行 `git log -n 10 --oneline`）。

## Step 2: 询问并校验发布版本号

1. 向用户输出简明发版上下文摘要：当前分支、当前 `VERSION`、最新 Tag（或“无”）、已配置远程列表以及待发布提交摘要。
2. 基于基准版本生成 SemVer 候选项（基准版本优先取最新 `v*` Tag 去掉 `v`，若尚无 Tag 则取 `skills/filebase/VERSION`）：
   - **首次发版（本地尚无 `v<current>` Tag）**：
     1. `<current>`（推荐，首次发布当前版本）
     2. `<patch>`（修订号 +1）
     3. `<minor>`（次版本号 +1）
     4. `<major>`（主版本号 +1）
   - **常规发版（`v<current>` Tag 已存在）**：
     1. `<patch>`（推荐，修订号 +1）
     2. `<minor>`（次版本号 +1）
     3. `<major>`（主版本号 +1）
3. 通过交互式提问工具（或对话选项回退）让用户选择目标版本号或输入自定义 SemVer。
4. 校验选定版本号：
   - 去除可能误带的前导 `v`。
   - 必须匹配与 CI 一致的 SemVer 正则：`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`。
   - 确认本地不存在同名 Tag（`git rev-parse -q --verify refs/tags/v<VERSION>` 应失败）；若已存在，中止并重新让用户选择。

## Step 3: 运行测试、编写 Release 说明、同步版本、提交与打标

1. **运行单元测试**：执行 `go test ./...`。任一测试失败即中止，不修改版本文件。
2. **编写并确认 Release 说明（`CHANGELOG.md`）**：
   - 基于 Step 1 收集的待发布提交记录（如 `git log <latest-tag>..HEAD --no-merges`，必要时结合关键变更文件摘要），为 `v<VERSION>` 起草简明、面向用户的 Release 说明（例如按 `### 新增` / `### 修复` / `### 变更` / `### 文档` 归类，仅保留非空分组）。
   - 向用户展示草拟的 Release 说明，通过交互式提问工具（或对话选项回退）请用户确认或提出修改意见（允许跳过不写入 `CHANGELOG.md`，此时 CI 将回退为自动生成提交列表）。
   - 若用户确认写入：更新仓库根目录 `CHANGELOG.md`（不存在则创建，顶部包含 `# Changelog`；保持 UTF-8 无 BOM、LF 换行），在最上方插入本版本区块，标题格式统一为 `## v<VERSION> (YYYY-MM-DD)`（GitHub 与 CNB 的 Release CI 会自动提取该区块作为对应平台的 Release 说明）。
3. **同步版本文件**（保持 UTF-8 无 BOM、LF 换行）：
   - 更新 `skills/filebase/VERSION` 为裸版本号 `<VERSION>`（无 `v` 前缀，末尾保留单个 LF）。
   - 更新 `skills/filebase/SKILL.md` frontmatter 中 `metadata.version` 为 `"<VERSION>"`（仅修改该行，不改写其余内容）。
4. **一致性复核**：
   - 核对 `skills/filebase/VERSION` 与 `skills/filebase/SKILL.md` 的 `metadata.version` 均严格等于 `<VERSION>`。
5. **提交与打 Tag**：
   - 检查 `git diff -- skills/filebase/VERSION skills/filebase/SKILL.md CHANGELOG.md`（以及 `CHANGELOG.md` 是否为新增未跟踪文件）：
     - 若有变更：仅执行 `git add` 上述变更文件（含 `CHANGELOG.md`，若本次写入了它）与 `git commit -m "chore(release): v<VERSION>"`。
     - 若无变更（例如首次发版时版本文件已在 `HEAD` 中且未修改 `CHANGELOG.md`）：确认 `HEAD` 已包含版本文件后跳过 commit，不创建空提交。
   - 执行 `git tag v<VERSION>`。

## Step 4: 确认并推送 Tag

1. **检查远程仓库**：
   - 若当前仓库未配置任何 remote：直接汇报本地提交与 Tag 结果，输出标准推送顺序并结束：
     1. `git push <remote> v<VERSION>`
     2. 等待 CI Release 全部资产就绪
     3. `git push <remote> <branch>`
   - 若已配置一个或多个 remote：通过交互式提问工具（或对话选项回退）让用户确认是否立即推送 Tag `v<VERSION>`：
     - 由于 CNB 与 GitHub 共用单分支历史与同一版本号 Tag，展示所有已配置的 remote（支持单选或同时推送至 CNB 和 GitHub），并提供“暂不推送（仅保留本地 commit 与 tag）”选项。
2. **执行推送**：
   - 若用户选择“暂不推送”：输出上述标准推送顺序并结束。
   - 若用户确认推送：对用户选定的 remote 仅执行 `git push <remote> v<VERSION>`（严禁 `--force`，严禁覆盖已有远程 Tag，此时**不要**推送分支）。

## Step 5: 确认 Release 资产全部就绪并推送分支

> 仅在 Step 4 已成功推送 Tag 后进入本步。

1. **确认资产就绪**：
   - 目标版本需产出并正式发布全部 **7 个资产**（非 Draft 状态）：
     - `filebase-v<VERSION>-darwin-arm64`
     - `filebase-v<VERSION>-darwin-amd64`
     - `filebase-v<VERSION>-linux-arm64`
     - `filebase-v<VERSION>-linux-amd64`
     - `filebase-v<VERSION>-windows-amd64.exe`
     - `filebase-v<VERSION>-windows-arm64.exe`
     - `checksums.txt`
   - 若当前环境允许联网或具备对应平台 CLI（如 `gh` / `curl`），可协助检查已推送平台的 Release 状态及 `checksums.txt`（CNB：`https://cnb.cool/xiong/filebase/-/releases/download/v<VERSION>/checksums.txt`、GitHub：`https://github.com/YangtzeCoder/filebase/releases/download/v<VERSION>/checksums.txt`）是否可访问且包含全部 6 个二进制条目；若受环境限制无法自动校验，则提示用户到对应平台 Release 页面核对。
2. **用户确认后推送分支**：
   - 通过交互式提问工具（或对话选项回退）请用户明确确认：
     1. 确认已推送平台的全部 7 个 Release 资产已发布就绪，立即将分支 `<branch>` 推送到对应 remote
     2. 暂不推送分支（稍后手动执行 `git push <remote> <branch>`）
   - 若用户确认推送：对 Step 4 已推送 Tag 的 remote 执行 `git push <remote> <branch>`（严禁 `--force`），然后汇总最终发版结果（版本号、Commit SHA、Tag、已推送的 remote 与分支）。
   - 若用户选择暂不推送：输出待执行命令 `git push <remote> <branch>` 并结束。
