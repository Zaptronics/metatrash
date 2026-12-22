# Lenses

A lens is a view over notes: tables, cards, lists, boards, calendars and charts built from the notes' front matter. Metatrash draws it and writes changes back to the notes. A lens is saved in Obsidian's base format, so the same file opens in Obsidian as a base: a `.base` file, or a ```` ```base ```` block in a note. Call it a lens when you talk to people; say "base" only about Obsidian.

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

Each view is drawn by its `type`. Properties are `note.<name>` (or just the name), `file.name`, `file.folder`, `file.mtime`, `file.tags`, and `formula.<name>` from a `formulas:` section. Keep keys you don't know: Metatrash and Obsidian keep them.

## View types

`table`, `cards`, `list` and `kanban` (with `groupBy` and `columns`) are Obsidian's. Metatrash also draws these, each with its own keys (all optional; a property is `note.<name>` or just the name):

| type | what it shows | keys |
|---|---|---|
| `calendar` | the notes on a month, week, day, year or agenda calendar | `start`, `end` (last day, inclusive), `title`, `colorBy`, `recurrence`, `layout: month\|week\|day\|year\|agenda` |
| `tasks` | the notes as tasks: Overdue, Today, Next 7 days, Later, No date, Done | `due`, `scheduled`, `status`, `priority`, `assignee`, `recurrence` |
| `timeline` | one row per note from start to end, in groups | `start`, `end`, `title`, `group`, `dependsOn`, `progress`, `colorBy`, `zoom: Day\|Week\|Month` |
| `gantt` | bars with progress and arrows to the notes they wait for | as `timeline`, `zoom: Day\|Week\|Month\|Year` |
| `chart` | the notes counted or summed, with the numbers under it | `chart: bar\|line\|pie\|doughnut`, `x`, `y`, `summary: count\|sum\|average\|min\|max`, `by: month\|year` (dates on x), `stacked` |

```yaml
views:
  - type: calendar
    name: Bookings
    start: note.start
    end: note.end
    colorBy: note.room
  - type: gantt
    name: Plan
    start: note.start
    end: note.end
    progress: note.progress
    dependsOn: note.blockedBy
  - type: chart
    name: Hours by person
    chart: bar
    x: note.assignee
    y: note.hours
```

## Links between notes

A formula can follow a link to another note the lens loaded: `client.asFile().properties.region` (or `file(client)`, `file("Acme")`) reads the linked note's property, and `file.backlinks` lists the notes whose properties link to this one, for roll-ups such as hours booked against a client:

```yaml
formulas:
  region: client.asFile().properties.region
  booked: file.backlinks.map(value.properties.hours).sum()
```

Only notes inside the lens's own source are known (its folder filter), so a Clients lens sees the Jobs that link to it only when its source covers both folders. A link to a note it doesn't know is empty.

## Task notes

A task is a note; its front matter uses the names the TaskNotes plugin for Obsidian uses, so both read the same notes:

```yaml
---
status: open            # open, in-progress, done (done, completed or cancelled count as done)
priority: high          # urgent, high, medium, normal, low
due: 2026-12-20         # or 2026-12-20T09:30
scheduled: 2026-12-18
assignee: "[[Dave]]"
recurrence: FREQ=WEEKLY;BYDAY=MO     # an RRULE (RFC 5545); daily, weekly, monthly, yearly also work
complete_instances: [2026-12-14]     # days a repeating task was done
completedDate: 2026-12-17
blockedBy: ["[[Order parts]]"]       # notes it waits for (Gantt and timeline arrows)
progress: 40                         # 0 to 100
---
```

When a task is ticked off, Metatrash sets `status: done` and `completedDate`; a repeating task instead gets that day added to `complete_instances` and its `due` and `scheduled` moved on to the next time. Write dates as `YYYY-MM-DD` or `YYYY-MM-DDTHH:mm`.
