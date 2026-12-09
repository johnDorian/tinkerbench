---
name: circuit-enclosure
description: Use when designing a printed case, box or housing around a circuit that was built in the tinkerbench Fritzing workbench - ready-made modules, sensors, battery holders and switches joined by wires. Covers the hand-off from Fritzing (get_enclosure, set_enclosure, enclosure.json) to OpenSCAD (import_circuit, circuit.scad), asking for the sizes nobody measured instead of guessing them, building the case only from the circuit_* variables, and updating it when the circuit or a measurement changes. Hands off to scad-printability. Trigger on - case for the circuit, enclosure, housing, box for the electronics, "put it in a case", import_circuit, circuit.scad, get_enclosure, "the circuit changed, update the case".
---

# Case around a Fritzing circuit

The Fritzing sketch is the one place the physical parts are described: their sizes, openings (USB, switch lever), what they need (air, distance from heat, no metal over the antenna) and which values were measured. The OpenSCAD case only reads them through a generated `circuit.scad`. **Never retype a part's dimension into the case**: a number typed by hand silently goes stale when the circuit or a measurement changes.

The case's own numbers (wall, floor, fit clearances, lid lip) belong in `main.scad` as usual.

## 1. In Fritzing: describe the parts

1. `get_enclosure(project)` returns every physical part with its size, openings, headers and needs, the parts left out (resistors and other small inline parts, breadboards) and the **open questions** (`unknowns`). Each value carries its `source`: `measured`, `catalogue` (typical value), `artwork` (Fritzing's drawing, roughly 1:1, never a height) or `unknown`; `source.match` names the catalogue entry a part was matched to.
2. Check the matches. A part drawn with stand-in art (Fritzing's 2 x AA pack for a 3 x AAA holder) or matched to the wrong entry: `set_enclosure(objects: {BAT1: {as: "holder-3xAAA"}})`. A part with `match: null` has artwork sizes and more questions.
3. Ask the person, in one message, what only they know, and record each answer with `set_enclosure` (`by: "claude"`):
   - which parts sit **outside** the case (a probe on a cable, a sensor in the air): `outside: true`; the case then needs a cable exit, not a pocket.
   - **wiring**: Dupont connectors on the headers (taller, the default) or soldered wires: `wiring: "dupont" | "soldered"`. Look at the notes' build steps first; they may already say.
   - parts that should be in the case after all (`include: true`) or left out (`include: false`).
   - any measurement they already have: `{U1: {size_mm: {z: 4.2}, source: "measured"}}`.
4. Don't invent a measurement to make a question go away. An unknown stays unknown; the case uses its `typical` value until someone measures it.

`get_project` shows `enclosure_stale` when the sketch changed after the decisions were written: check them against the new sketch.

## 2. In OpenSCAD: import and build on it

1. `import_circuit(project, sketch)` writes `circuit.scad` (a normal versioned save) and returns the parts, each unknown with its line in `circuit.scad`, and what changed since the last import.
2. Pin each unknown as a question for the person: `add_comment` on that line of `circuit.scad`, saying what to measure and with what (caliper, from the underside to the top of the USB shell). The tool doesn't do this itself, because every import rewrites the file.
3. In `main.scad`: `include <circuit.scad>` (**not `use`**: `use` brings modules but no variables). Read every part dimension from it:
   - `<ID>_size` is `[x, y, z]` in the part's own axes: X along its longer side, Y across, Z up from its underside.
   - `<ID>_openings` entries are `[kind, face, at, hole, protrudes]`: `face` is one of `-x +x -y +y -z +z`, `at` is the centre of the hole on that face measured from the face's lower-left corner **as seen from outside**, `hole` is the hole to cut (for a port the plug's overmould, not the socket), `protrudes` how far the port's shell sticks out past the face.
   - `<ID>_pcb` board thickness, `<ID>_outside`, `circuit_wiring`.
   - `<ID>_body()` is the part as boxes at its own origin, `<ID>_cutters(wall)` its openings as solids to subtract from a wall, `circuit_ref("U1")` shows a part as a `%` background shape (preview only, never in the STL), `circuit_clearance("U1", gap)` its box grown by `gap`.
4. Name the orientation you give each part in a comment (which of its faces points at which wall) and `assert` what the case relies on, e.g. `assert(U1_openings[0][0] == "usb-c" && U1_openings[0][1] == "-x")`. A re-import that moves the opening then fails loudly instead of cutting a hole in the wrong place.
5. Leave room for the wiring: Dupont housings stand about 14 mm above the header pins including the bend; soldered wires about 3 mm.
6. Respect the needs: `airflow` vents near that part, `away-from-heat` a wall or distance from the board and regulator, `antenna-keepout` no wall material thicker than a skin and nothing metal within the given depth of that face.
   - A LiPo pouch cell (`lipo-pouch`) gets a bay a few mm larger than the cell, because cells swell as they age. Nothing sharp should press on it, and it should sit away from the board's regulator and the charger.
   - A charger module (`tp4056`) brings its own USB opening: cut it like the board's. When both board and charger have a USB port, label in the case or the notes which one charges.
7. Then follow **scad-printability** as for any printed part.

## 3. When something changes

- A measurement arrives: record it in Fritzing (`set_enclosure`, `source: "measured"`), then `import_circuit` again. Never edit `circuit.scad` by hand: the next import overwrites it (the tools warn). Resolve the comment that asked for it.
- The circuit changed: `get_project` on the OpenSCAD side shows `circuit_stale: true` when the hand-off no longer matches `circuit.scad` (sketch or decisions moved on). Re-import and read `changes`: added and removed parts and changed sizes; every assert re-runs on the render.
- A part was renamed in Fritzing: its decisions follow it, but the case's `<ID>_` names change with the title; update `main.scad`.
