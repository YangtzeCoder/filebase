# filebase

> 项目仍在开发中。

面向 AI Agent 的零配置、跨平台（macOS / Windows）纯文本结构化数据工具，可将本地目录中的 JSON、Markdown Front Matter（`.md` / `.markdown`）、YAML 和 TOML 文件视为逻辑记录进行查询与批量修改。

## 设计与安全保证

- **不破坏原文件**：写操作前进行全量预校验，采用同目录临时文件原子替换；无逻辑变更时不重写磁盘。
- **保留 Markdown 正文**：仅修改 Front Matter 区块，正文逐字节保留。
- **行为可预测**：无交互提示、不引入后台进程或索引库、默认不跟随符号链接；目录级全量修改需显式确认。

## 许可证

[MIT License](./LICENSE)
