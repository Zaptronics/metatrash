# Data sources

Core 0.112.0. Tool schema 0.23.0.

A **data source** is structured data in a space: rows with named fields.
Agents and people find them without browsing every folder, and see what
fields each one has before they write a dashboard card or a query. Three
kinds are found automatically, at the space's head, every time they are
asked for, so a new, moved or renamed file is found at its new place:

| Kind | What it is | Rows |
| --- | --- | --- |
| `csv` | A `.csv` file whose first line names the fields. | One per line. |
| `forms` | A folder holding filed form copies (front matter with `form` and `submittedAt`). | One per file; the answers are fields. |
| `notes` | A folder of two or more Markdown files that all have front matter and share at least one field besides common page keys (title, description, tags, date and the like). | One per file; front matter keys are fields. |

Files and folders whose names start with a dot are never sources, nor are
folders with more files than a dashboard reads (5,000). A folder that is
none of these kinds can still be described by its path.

Each source has a **name**: its path in lower case with every other
character as `_`, without `.csv` or the trailing `/` (`Sales 2026.csv` is
`sales_2026`, `service/jobs/` is `service_jobs`; a name starting with a digit
gets `t_` in front). Names are unique in a space: when two paths make the
same name, the later path (A to Z) gets `_2`, `_3` and so on.

## Tools

**list_data_sources** (`space`, optional `prefix`): every source, or those in
one folder, with its name, kind, path, a short description (a forms folder
names its forms) and capabilities. `query` means dashboard cards and the
`query` tool can read it.

**get_schema** (`space`, `source`): one source, by name or by path (a `.csv`
file or a folder ending in `/`). Returns the source, its number of rows, and
each field's name, type, how many rows fill it and up to three example
values. Types are guessed from the values: `date` (YYYY-MM-DD, with or
without a time), `time` (HH:MM), `number`, `boolean` (true/false, yes/no),
`list` (a field with several values in a row) or `text`. `file` and `folder`
give no examples.

REST, on a space's API (key, OAuth or site session):

- `GET .../data-sources?prefix=<folder/>`
- `GET .../schema?source=<name or path>`

## Folder actions

An agent running a folder action is pinned to its folder: it sees only the
sources in that folder and below, with paths from its folder, and
`get_schema` refuses a name or path outside it (`not_found`). The two tools
are offered only to actions that list them in `tools`, as `submit` is, so
other jobs don't pay for their definitions:

```json
{"actions": [{"name": "summarise", "on": "inbound/*.md", "do": "summary.md", "tools": ["read", "list", "list_data_sources", "get_schema", "write"]}]}
```
