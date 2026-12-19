# 仅用 `--workdir` 指定工作区，移除 `root` 参数

我们移除了 `config --root` 和 `exec` 中的 `root` 字段（`global.root` 和 `commands[i].root`），仅保留 `-C`/`--workdir` 来指定工作区。所有相对路径都以工作区为基准。

我们决定不引入 `collections` 配置结构。对于包含多个集合的仓库，统一在项目根目录的 `.filebase/config.json` 中设置工作区级的 `exclude` 规则和默认值，再通过各条命令的 `include` 路径模式指定集合。

## 考虑过的方案

- **在项目根目录的 `.filebase/config.json` 中通过 `collections` 定义命名集合**。这样可以内置集合名称到路径的映射，但会增加配置结构的复杂度。系统还需同时处理相对于工作区和相对于集合的两套路径，处理配置继承的边界情况，并扩展命令行接口和协议。
- **保留 `exec` 的 `root` 字段，让扫描起点与配置查找位置相互独立**。如果仍从项目根目录加载 `.filebase/config.json`，却从子目录开始扫描，那么以项目根目录为基准的 `include` 和 `exclude` 通配模式就无法正确匹配相对于子目录的路径。为此，需要支持按两种路径基准进行匹配。
- **仅保留 `--workdir`，移除 `root`（已采纳）**。这一方案统一了路径基准，避免了配置分散，也无需新增配置结构。扫描时，系统会跳过匹配 `exclude` 的目录及其全部内容，因此从项目根目录开始扫描也能保持较高效率。

## 决策影响

- 命令行接口和协议均有不兼容变更。预校验会拒绝 `global.root` 和 `commands[i].root`，并返回 `forbidden_field`。使用 `config --root` 会返回 `invalid_arg`。所有 `update` 命令都必须指定 `where` 或显式设置 `"all": true`。
- 更新单个文件时，需将 `include` 与 `where: "_path = '...'"` 配合使用。这样，所有更新操作都遵循同一条安全规则。
- `exec` 的 JSON 协议仍使用 `"version": 1`。当时项目尚未发布 1.0 版，这些不兼容变更已在 `v0.3.0` 的版本说明中记录。
