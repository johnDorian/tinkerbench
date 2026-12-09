---
name: fritzing-workbench
description: Use when designing, wiring, checking or tidying a circuit in the tinkerbench Fritzing workbench (fritzing MCP) - breadboard, schematic or PCB sketches, often for a microcontroller firmware project. Covers keeping pins in sync with the firmware, placing before wiring, the check loop (check_circuit, check_layout, diff_versions, zoomed snapshots instead of a screenshot after every edit), how to read the findings, broken part art (art-mismatch) and notes. Trigger on - fritzing, breadboard, schematic, PCB, wiring diagram, circuit, pinout, "how do I connect", transistor/relay/sensor/LED wiring.
---

# Fritzing workbench

The fritzing MCP edits Fritzing 0.9.6 sketches on the workbench server and renders them. The person watches the web UI while you work. Every write is a version (`list_versions` / `restore_version` undo), so pass `by: "claude"`.

## Conventions

- `list_projects` first and extend an existing sketch rather than starting a new one. If the circuit belongs to a firmware project, give the sketch the same name.
- **The firmware is the source of truth for pins.** Read the pin constants in the firmware before wiring and wire the pins the code uses. If a signal has to move to another pin, change the firmware constant too and say so. Don't wire from memory of the board.
- Check the board's boot-strapping pins before using them for outputs that can float or be pulled low at power-up (ESP8266: GPIO0, GPIO2, GPIO15; `check_circuit` flags these). Mind the logic level (ESP boards are 3.3 V) and what the board's 5 V pin actually is (often USB 5 V through a diode, not a regulated output).
- A wiring job never needs flashing or the serial port.
- **Batteries: draw the pack, not the cells.** Several cells in series are one battery holder in a real build, so draw one pack part, not single-cell holders chained with wires. `search_parts text="battery"` lists the packs: 2 x AA (`1000AFDF10011leg`), 2 x AAA (`Electromechanical-BATTERY-2-AAA`) and 4 x AAA (`c7c8e292b3beec531de0c51f2576d329`). For a count the library has no pack for (3 x AAA, 3 or 4 x AA), use the nearest pack as stand-in art, say so in its title or the notes, and record the real holder for the case with `set_enclosure` (`{BAT1: {as: "holder-3xAAA"}}`, see the circuit-enclosure skill). Chained single holders also reach the case hand-off as separate parts instead of one holder.
- **LiPo / Li-ion (one cell, 3.0–4.2 V): use the board's charger if it has one.** Check first, with `get_part`, the board's description or by asking. Boards with a battery connector or BAT pads and a charger on board (many Feather, XIAO, LOLIN D32, FireBeetle and LilyGO boards) take the cell on those pins and charge it over their own USB: add no charger.
  - Boards without one (ESP32-C3 SuperMini, ESP32 DevKit, D1 mini) need a charger module. Use a TP4056 board with protection (pins B+/B- and OUT+/OUT-; not in the library, so `import_part` it, or draw the library's `USB LiPoly Charger` as stand-in), or the library's `PowerCell`. The cell goes on B+/B-; OUT+ goes through the switch to the board's 5V/VIN pin, so the board's regulator makes the 3.3 V.
  - Never put a cell on the 3V3 pin: a full cell's 4.2 V is above what the chip takes.
  - With USB plugged into the board, its USB 5 V lands on the charger's output and the cell. Say in the notes to charge through the charger's port only, or add a diode.
  - Draw the cell as `LIPO-110mAh`, `LIPO-1000mAh` or `LIPO-2000mAh`, so the case hand-off sees a pouch cell and asks for its size.
  - In the notes: use a protected cell (most pouch cells have a protection board, bare 18650s often don't), check the JST plug's polarity before connecting (it differs between sellers), and add a battery divider on an ADC pin so the firmware can sleep below about 3.3 V.

## Workflow

1. `search_parts` -> `get_part` (connector ids, names, properties, which views exist) -> `add_part`. Use connector ids (`connector0`) when names repeat. A common part number the library lacks (2N2222, BC547, 1N4001, LM7805) finds the generic part with an `alias` note: check the pin order it states and set the part number property. A missing part: `import_part` a `.fzpz`.
2. **Place parts first, wires second.** `move_part` / `place_near` / `align_parts` (grid 2.54 mm in breadboard and schematic), then `connect`. Align the pins a wire joins so the wire has no jog.
   - **Plan the pin order before placing.** Compare the order of a module's pins with the order of the board pins they go to: if they run opposite ways, every wire after the first crosses the others. Put the module where the orders agree, or rotate it, before drawing anything. Pins that point down are reached from below; a wire coming from above runs over the part.
   - **Positions** are the top-left of the part as drawn, after rotation: the box `check_layout` reports. A rotation alone keeps that corner where it was.
   - **Line pins up by the pin, not the box:** `move_part part=R2 connector=connector1 x=.. y=..` puts that pin's wire point on (x, y) (rotation first, if given). Take the target from the other pin's `end_x_mm` / `end_y_mm` in `check_layout`.
3. Draw in **every view you care about**: a wire exists only in the view it was drawn in. `get_wiring` warns when a connection is in one view and not the other.
4. `connect style=orthogonal` for horizontal/vertical wires; pass `via` waypoints when the router fails or you want a specific path. The router tries lanes beside existing wires and routes around groups of parts, and avoids running alongside other nets, but it still routes one wire at a time: for many wires out of one side of a board, connect the outermost pin first, or give `via` one lane (2.54 mm) apart. When it refuses, the error lists its best try's waypoints: adjust those and pass them as `via`. `connect` only joins parts, not wires: to join a run, end the new wire on a pin of that net.
5. `render=false` on intermediate edits, render on the last one: every render costs a few seconds.
6. Check, in this order, and only then look at a picture:
   - `check_circuit`: electrical sense by pin names (supply shorted to ground, 5 V joined to 3.3 V, part with no ground, LED straight across the supply, boot pins in use).
   - `describe_sketch` (nets) and `check_layout` per view (geometry).
   - The render result's `warnings`: `art-mismatch` means Fritzing draws that part's pins somewhere other than where they are (see below).
   - `snapshot` **once at the end**, not after every edit. To look at one spot, zoom: `snapshot around="Q1" margin_mm=12` (a part title, or a wire title for its whole run) or `region={x,y,w,h}` in mm.
   - After an edit, `diff_versions` (defaults to the last two versions; `from`/`to` from `list_versions` to compare further apart) says in words what changed. Use it instead of a before/after picture.
   - If `check_circuit` / `diff_versions` are missing from the tool list, the MCP client has not refreshed since the server was updated: start a new session.
7. When it works: `set_notes` (purpose, power, build steps, what to verify on the real parts, firmware pins), then `get_wiring` to read it back. Notes go stale when the sketch changes (`get_wiring` says so); refresh them.
8. If the circuit will go in a printed case, offer it: the **circuit-enclosure** skill takes it from `get_enclosure` to an OpenSCAD case.

## Perfboards

For a hand-built prototype on perfboard, don't place the parts by hand: agents are poor at it.

1. `add_part` module `30.20PerfboardModuleID` with properties `{"size": "12.8"}` (12 columns by 8 rows; 5 to 199 each). Breadboard view only.
2. Add the parts and the wires between their pins in the breadboard view (`connect`; the wires may run from pin to pin, the parts' positions don't matter yet).
3. `place_on_perfboard` with the default dry run. Read the before/after numbers, the `skipped` list and the notes. A part skipped for "not on a 2.54 mm grid" (2 mm modules) cannot go on the board: say so to the person. "No room" or a suggested size means the board is too small: `set_property size` on it (refused if something is plugged in the holes it would drop).
4. Keep parts that are already right with `fixed`, and place only some with `parts`.
5. Apply with `dry_run=false`. Then `tidy_view` and `check_layout`, and `check_circuit` on the nets. Pins in adjacent holes are not connected; only the wires and parts in the same hole are.

A placed part's whole body lies on the board, and a part with bendable legs (pins drawn off its body, like a ceramic capacitor) keeps the holes under its legs free.

Stripboards are refused by `place_on_perfboard`: place their parts with `move_part` and connect them by hand.

## Breadboards

For a solderless breadboard, use `place_on_breadboard` the same way as the perfboard: add the breadboard part (`BreadboardModuleID`, `HalfBreadboardModuleID`, `MiniBreadboardModuleID`), connect the parts in the schematic, then dry run. Read the jumpers: each is a wire the layout still needs, with its net and two holes. Then `dry_run=false` with `wires=true` to plug the parts in and draw the jumpers. A supply or ground pin may go on a rail of its own polarity (ground on W and Y, supply on X and Z); a signal never does. With `wires=true` each power strip gets a jumper to its rail (black for ground, red for supply) and the rails of a net are joined. A part skipped for "not on a 2.54 mm grid" cannot go on the board. The result's `wires_refused` counts jumpers the router refused even after up to 8 layouts; the notes give each reason (usually a part in the way: move that part, or give the wire waypoints with `connect`). `tries` is how many layouts were run. Check the result with `describe_sketch` (no net merged or split against the schematic) and `check_layout`.

## Reading the findings

- `check_layout` **error** (pin-contact: pins of different nets touch): fix always.
- **warn** (wire-over-part, parts-overlap; on a PCB also crossings): fix or justify.
- **info crossing** in breadboard/schematic is **not a problem**: Fritzing wires only connect at their ends, never where they pass over each other. Avoid *ambiguous* crossings (same colour) and cross at a right angle, not along each other.
- **warn parallel-close**: wires of different nets run side by side under 1 mm for more than 3 mm and read as one wire. Move one.
- **warn crossing, same colour** (breadboard): looks joined; recolour one.
- `check_circuit` levels: `error` (power-short, rail-short) must be fixed; `warn` (no-ground, led-no-resistor) probably wrong; `info` (no-power, boot-pin) worth knowing. It goes by pin names, so a part with odd names (`V+`, `Vin`) may need a look.
- The tidiness score (1 per crossing, 0.5 per bend, 3 per diagonal, 10 per warning, 20 per error) is for comparing before/after, not a goal.
- Wire colours: signal orange, ground black, power red.

## Layout lessons

- `reroute_wire` / `tidy_view` keep old bends: after moving parts a lot, `remove` the wire chain and `connect` again rather than rerouting on top of stale waypoints.
- Waypoints next to a pin take its `end_x_mm` / `end_y_mm` from `check_layout` (where the wire attaches), not the pin area's `x_mm` / `y_mm`, or the last segment comes out a hair diagonal (`orthogonal_pct` below 100).
- A three-leg part (transistor) forces one crossing for its middle pin: drop the middle pin's wire below the legs first and cross the neighbour once at 90 degrees.
- Schematic supplies: when 5V / 3V3 / GND all leave from one side of a board symbol, route them around the outside in separate lanes (one above the board, one below), connecting the outermost pin first or giving `via`, rather than through the middle where the signals run.
- Ground symbols, power symbols and net labels can't be placed with `add_part` (Fritzing draws them itself). In a sketch that already has them (drawn in Fritzing desktop), symbols of the same kind and name count as one net in `describe_sketch`, `check_circuit` and `get_wiring`.
- Breadboard view without a breadboard (hand-wired builds): give each board pin its own row out to the side, and run verticals from those rows to the module pins; crossings at right angles between different colours are fine.
- A part's physical size (for an enclosure): use `get_enclosure` (see **circuit-enclosure**); it adds catalogue sizes, openings and heights. For one part's drawing, `get_part` gives `sizes` per view in mm and, for pcb, `outline_mm` with `outline_from` (where it was found; a `silkscreen` outline is a best guess, check it against the real board).
- `part_image` takes a `module_id`, not a part title, to see a part on its own.

## Parts with broken art

Fritzing 0.9.6's SVG exporter drops `rotate(...)` groups in some part SVGs, so their pin rings and labels are drawn away from the real pins (a row of floating holes beside the board). The render warning `art-mismatch: B1 (...): 14 of 16 connectors are drawn away from where the part puts them` reports exactly this, for breadboard and schematic views. Fritzing's stock WeMos D1 mini is one such part.

Fix: take the part's `.fzp` and SVGs, rewrite every `transform="translate(...) rotate(a cx cy) ..."` in the affected SVG into a single `matrix(...)`, give it a new `moduleId` and image name, zip it as `.fzpz` (fzp plus `svg.<view>.<name>.svg`) and import it (`import_part`, or `POST <workbench>/api/userparts?overwrite=1` for a file too big to send base64). Then swap the instance in `sketch.fz` with `edit_file` (change `moduleIdRef` and `path`; connector ids must match). Check `search_parts source=user` first: a fixed copy may already be imported.
