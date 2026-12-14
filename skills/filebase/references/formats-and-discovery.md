# 文件发现与格式编解码

## 文件发现与过滤

- **支持的扩展名**（不区分大小写）：`.json`、`.md`、`.yaml`、`.yml`、`.toml`。
- **`format` 过滤条件与 `_format` 字段**：
  - 过滤值 `"all"` 匹配所有受支持的扩展名。
  - 过滤值 `"md"` 匹配 `.md` 文件，其 `_format` 元字段值为 `"md-frontmatter"`。
  - 过滤值 `"json"`、`"yaml"`、`"toml"` 分别匹配 `_format` 为 `"json"`、`"yaml"`、`"toml"` 的文件。
- **排除路径**：
  - `.filebase/`（以及 `.filebase` 内的任何路径）会被永久排除。
  - `.git` 与 `node_modules` 目录默认跳过，除非被 `include` glob 模式显式匹配。
  - 匹配整树 `exclude` 模式（如 `workspace/**`、`**/vendor/**`）的目录会在遍历时直接剪枝跳过；非整树模式（如 `dir/*`、`dir/**/*.json`）仍会进入目录并按文件级规则过滤。
  - 目录扫描会跳过符号链接条目，即使它们匹配 `include` 也会跳过。
- **Glob 匹配**：`include` 与 `exclude` 使用 `doublestar` glob 规则，针对相对 `--workdir` 的 POSIX 相对路径 `_path` 进行匹配。文件必须至少匹配一条 `include` 规则（若非空），且不匹配任何 `exclude` 规则。
- **`max_depth`**：`1` 仅扫描直接位于 `--workdir` 下的文件；`2` 包含一层子目录，以此类推。

## 格式编解码与写回行为

未发生变更的文件（以及 `query` / `dry_run` 运行）绝不会重写磁盘文件。当 `update` 修改了逻辑数据时，文件会以 UTF-8（无 BOM）和 `LF` 换行符原子写回，同时保留原有的键顺序及非 ASCII 原样字符：

| 格式 | 解码行为 | 修改后的编码写回行为 |
| :--- | :--- | :--- |
| **JSON**（`.json`） | 剥离 UTF-8 BOM。当 `strict: false` 时忽略顶层非对象；当 `strict: true` 时以 `non_object_root` 失败。 | 2 空格缩进，多行展开对象/数组（空对象 `{}` 与空数组 `[]` 保持单行内联）。 |
| **Markdown**（`.md`） | 必须以单独的 `---` 行开头并有闭合的 `---` 行，否则忽略该文件。未闭合的 `---` 会失败（`parse_error`）。空 Front Matter 解码为 `{}`。 | Front Matter 以 YAML 形式编码在两行 `---` 之间；**Markdown 正文逐字节完整保留**。 |
| **YAML**（`.yaml`、`.yml`） | 仅支持单文档映射（mapping）。重复键与递归别名会失败（`parse_error`）。空文档、非映射或多文档在 `strict: false` 时忽略，在 `strict: true` 时失败。 | 2 空格缩进；键名与字符串值统一使用双引号编码；移除注释与空行。 |
| **TOML**（`.toml`） | 支持标准 TOML 表、表数组及日期/时间（解码为格式化字符串）。遇到 `null` 与 NaN/Inf 会失败。 | 顶层输出 `key = value`；嵌套对象与数组内联序列化；写入 `null` 会以 `unsupported_null` 被拒绝；移除注释与空行。 |
