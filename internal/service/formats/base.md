# Bases and lenses

A `.base` file (or a ```` ```base ```` block in a note) is Obsidian's YAML for views over notes: tables, cards, lists and boards built from the notes' front matter. Collumii draws them and writes changes back to the notes.

```yaml
filters:
  and:
    - file.inFolder("Jobs")
    - status != "cancelled"
views:
  - type: table
    name: Open jobs
    order: [file.name, status, due, assignee]
    sort:
      - property: due
        direction: ASC
```

Each view is drawn by its `type`. Properties are `note.<name>` (or just the name), `file.name`, `file.folder`, `file.mtime`, `file.tags`, and `formula.<name>` from a `formulas:` section. Keep keys you don't know: Collumii and Obsidian keep them.
