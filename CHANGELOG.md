# Changelog

## v0.3.0 (2026-12-14)

### 不兼容变更
- **移除 `root` 参数，统一 `-C` / `--workdir` 单一工作区锚点**：
  - `config --root` 已移除，传入将返回 `invalid_arg`；`exec` 请求中的 `global.root` 与 `commands[i].root` 已移除，传入将在预校验阶段返回 `forbidden_field`。
  - **迁移方案**：统一使用 `-C` / `--workdir` 指定工作区根目录；多集合仓库请在项目根使用 `.filebase/config.json`，并配合命令级 `include` 模式筛选目标子目录或文件。
- **统一 `update` 命令范围校验**：
  - 所有 `update` 命令现在均无条件要求显式指定 `where` 条件或 `"all": true`；单文件更新请配合 `include` 与 `where: "_path = '...'"` 使用。

### 新增
- 新增 `filebase-design` Skill，用于辅助规划目录结构、Front Matter 字段模型与 `.filebase/config.json` 边界。

### 变更
- 改进 `exclude` 目录剪枝逻辑，提升根目录扫描性能，并完善 GitHub 与 CNB 双平台 Release CI 流程。

### 文档
- 将 `skills/filebase` 主文档与参考文档中文化，并同步 `ops` DSL 及单工作区锚点规范。
