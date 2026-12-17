# Drawings (Excalidraw)

A drawing is a file Metatrash shows with the Excalidraw editor. Two kinds:

- `Name.excalidraw`: Excalidraw's own JSON (what excalidraw.com saves).
- `Name.excalidraw.md`: the Obsidian Excalidraw plugin's note. Front matter `excalidraw-plugin: parsed`, Markdown above `# Excalidraw Data`, then `## Text Elements` (each `words ^elementId`), `## Embedded Files` (`fileId: [[picture.png]]`), and the JSON under `## Drawing` in a ```` ```json ```` or ```` ```compressed-json ```` fence (LZString base64; you can't read that one: write ```` ```json ```` instead and Metatrash keeps it). A note in a vault folder links pictures by name; elsewhere they sit in the note's `.mt.assets/` folder.

A note shows a drawing with `![[Name.excalidraw]]` (the `.md` may be left off) and `![[Name.excalidraw|400]]` for a 400 px high box.

## The JSON

```json
{"type": "excalidraw", "version": 2, "elements": [], "appState": {"viewBackgroundColor": "#ffffff"}, "files": {}}
```

## Writing elements

You don't need Excalidraw's bookkeeping (seed, version, versionNonce, boundElements...). Write short elements and Metatrash completes them when the drawing opens; they are saved whole the first time a person changes the drawing. Positions are in pixels, x to the right, y down.

- Shapes: `{"type": "rectangle" | "ellipse" | "diamond", "id": "a", "x": 0, "y": 0, "width": 160, "height": 70}`
- Words in a shape: add `"label": {"text": "Order in"}` (also on arrows).
- Words on their own: `{"type": "text", "x": 0, "y": 120, "text": "Pump room", "fontSize": 20}`
- Arrows and lines: `{"type": "arrow" | "line", "x": 170, "y": 35, "width": 120, "height": 0}`; join two shapes with `"start": {"id": "a"}, "end": {"id": "b"}` (x and y say where it starts).
- Colours: `"strokeColor": "#1e1e1e"`, `"backgroundColor": "#b2f2bb"`, `"fillStyle": "solid" | "hachure" | "cross-hatch"`.
- A link on any element: `"link": "[[Note name]]"` or an https address.
- Groups: the same `"groupIds": ["g1"]` on each element.

To change a drawing, read it, change or add elements (keep the ids of those you change), and write it back with `ifInState`. Remove an element by leaving it out. In a `.excalidraw.md` keep the front matter and everything above `# Excalidraw Data`; you may leave `## Text Elements` as it is, since Metatrash writes it again from the drawing.

Example (two boxes joined by an arrow):

```json
{"type": "excalidraw", "version": 2, "elements": [
  {"type": "rectangle", "id": "a", "x": 0, "y": 0, "width": 160, "height": 70, "label": {"text": "Order in"}},
  {"type": "rectangle", "id": "b", "x": 300, "y": 0, "width": 160, "height": 70, "label": {"text": "Job card"}, "backgroundColor": "#b2f2bb", "fillStyle": "solid"},
  {"type": "arrow", "x": 170, "y": 35, "start": {"id": "a"}, "end": {"id": "b"}, "label": {"text": "makes"}}
], "appState": {"viewBackgroundColor": "#ffffff"}, "files": {}}
```
