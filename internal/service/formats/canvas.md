# Boards (JSON Canvas)

A `.canvas` file is a board of cards and lines (Obsidian's open JSON Canvas format), shown as a board in Metatrash.

```json
{"nodes": [
  {"id": "a1", "type": "text", "text": "# Idea\nWrite **Markdown**", "x": 0, "y": 0, "width": 260, "height": 140},
  {"id": "a2", "type": "file", "file": "Notes/Plan.md", "x": 320, "y": 0, "width": 300, "height": 200},
  {"id": "a3", "type": "link", "url": "https://example.com", "x": 0, "y": 240, "width": 260, "height": 120},
  {"id": "g1", "type": "group", "label": "Week 1", "x": -40, "y": -60, "width": 700, "height": 460, "color": "4"}
], "edges": [
  {"id": "e1", "fromNode": "a1", "fromSide": "right", "toNode": "a2", "toSide": "left", "label": "becomes"}
]}
```

File paths are from the top of the folder holding the board's vault (or the space). Colours are "1" to "6" (red, orange, yellow, green, cyan, purple) or "#rrggbb". Keep keys you don't know: Metatrash and Obsidian keep them. A note shows a board with `![[Board.canvas]]`.
