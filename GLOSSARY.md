# filebase

A zero-configuration, cross-platform CLI tool that treats plain-text structured files within a local directory as queryable and atomically updatable records.

## Language

**Workspace**:
The single project root directory in which **filebase** operates and locates its sole project configuration; all **Record** paths are expressed relative to it.
_Avoid_: Root, target dir, base dir

**Record**:
A single structured text file (JSON, YAML, TOML, or Markdown with **Front Matter**) inside a **Workspace** treated as a typed key-value object.
_Avoid_: Row, item, entry

**Collection**:
A logical subset of **Record** files within a **Workspace** that share a business purpose and schema, addressed by path patterns rather than separate configurations.
_Avoid_: Table, bucket, dataset

**Front Matter**:
The leading YAML metadata block delimited by `---` lines in a Markdown **Record**, editable without altering the Markdown body.
_Avoid_: Header, preamble

**Meta Fields**:
Read-only system-generated attributes attached to every **Record** at query time describing its **Workspace**-relative location and format.
_Avoid_: Virtual columns, system keys
