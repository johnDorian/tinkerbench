# Plan: from a Fritzing circuit to an OpenSCAD case (modules and wires)

Status: done 2026-12-08 (steps 1–5). Left for later: see "Later" and "Follow-ups" at the end.

## Goal

Designing a case for a circuit today means the agent reads the Fritzing sketch, guesses the size of
every module and types the numbers into the `.scad` file by hand (see
`examples/esp32-temperature-sensor/case.scad`: "typical values, not measurements"). Nothing links
the two workbenches, so a changed circuit silently leaves the case behind.

This plan adds a hand-off from the Fritzing workbench to the OpenSCAD workbench for the common
hobby build: **ready-made modules, sensors, holders and switches joined by wires**, no custom PCB.
OpenSCAD gets, per physical object, its size, where its openings are, what it needs (air, distance
from heat, no metal over the antenna) and which numbers are still unknown. Arranging the objects in
the case stays the agent's job.

Out of scope here (later): positions from a PCB layout, board outlines, mounting holes from PCB
art, real 3D models (STEP) of modules, showing references in the 3D viewer.

## Principles

- **One source of truth for the physical parts: the Fritzing project.** Heights, which way a part
  faces, "this sensor sits outside the box": these describe the circuit's parts, so they are stored
  next to the sketch and survive a new case design. The OpenSCAD side only reads them.
- **Unknown stays unknown.** A value nobody measured is `null` in the hand-off and a marked
  typical value in `circuit.scad`, listed so the agent asks for it (as `scad-copy-part` does)
  instead of guessing.
- **Versioned.** The hand-off carries the sketch version; the OpenSCAD project knows which version
  its `circuit.scad` was made from and says when the sketch moved on.
- **Generic.** No host names; `FRITZING_URL` is unset by default (the tool is then not offered), `http://localhost:8030` locally. No new
  dependencies (Go stdlib on both sides).

## The hand-off format

`GET /api/projects/{p}/enclosure` on the Fritzing server (and the `get_enclosure` MCP tool) returns:

```json
{
  "format": 1,
  "sketch": "esp32c3-dht11-sensor",
  "sketch_version": 14,
  "wiring": "dupont",
  "objects": [
    {
      "title": "U1",
      "name": "ESP32-C3 SuperMini",
      "kind": "module",
      "size_mm": { "x": 22.5, "y": 18, "z": null },
      "pcb_thickness_mm": 1.0,
      "source": { "size": "artwork", "z": "unknown", "match": "catalogue:esp32-c3-supermini" },
      "openings": [
        { "kind": "usb-c", "face": "-x", "at_mm": [9, 2.6], "hole_mm": [12.5, 7], "source": "catalogue" }
      ],
      "headers": [{ "pins": 8, "side": "+y", "pitch_mm": 2.54 }],
      "needs": [{ "kind": "antenna-keepout", "face": "+x", "depth_mm": 6 }],
      "outside": false
    },
    {
      "title": "DHT1",
      "name": "DHT11",
      "kind": "sensor",
      "size_mm": { "x": 15.5, "y": 12, "z": 5.5 },
      "source": { "size": "catalogue", "z": "catalogue", "match": "catalogue:dht11" },
      "needs": [{ "kind": "airflow" }, { "kind": "away-from-heat" }],
      "outside": false
    }
  ],
  "excluded": [{ "title": "R1", "reason": "small inline part" }, { "title": "Breadboard1", "reason": "breadboard" }],
  "unknowns": [{ "title": "U1", "field": "size_mm.z", "ask": "height of the ESP32-C3 SuperMini incl. USB-C shell" }]
}
```

**Each object's own axes:** X along its longer side, Y across, Z up from the underside, origin at the
bottom-left-front corner. The breadboard artwork may be drawn rotated, so an artwork size is put in
these axes by taking the longer side as X, never by the view's orientation. Catalogue entries are
written in the same axes, so their openings stay valid when only the size comes from artwork. Faces are `-x +x -y +y -z +z`. An opening's `at_mm` is the centre of the
hole on that face, measured from the face's lower-left corner as seen from outside; `hole_mm` is the
hole to cut (for a port: the plug's overmould, not the socket).

**`source`** says where every size came from: `measured` (the person), `catalogue` (typical value),
`artwork` (Fritzing's breadboard image, roughly 1:1), `unknown`. `source.match` names the catalogue
entry the object was matched to (`catalogue:<id>`, or `null` when none matched), so a wrong match
is visible and can be corrected with `as` (1b).

**Contract details** (the fixture is the authority; these are the rules it follows):

- Objects sorted by title; `excluded` sorted by title; `unknowns` sorted with the sketch-wide ones
  (`title: ""`, e.g. `wiring`) first, then by title and field.
- Lists are always present (`[]`, never `null`); a scalar nobody knows is `null`.
- Every unknown carries `typical`: the value `circuit.scad` uses until it is measured (a number
  for sizes, a string for `wiring`). The object field itself stays `null`.
- `wiring_source` is `decided` or `default`; a default wiring is also listed in `unknowns`.
- `orphans` lists decision titles whose part no longer exists (`{ "title", "reason" }`).
- Every opening has `protrudes_mm`: how far the port's shell sticks out past the face (0 when
  flush; the SuperMini's USB-C shell is 0.8). A case uses it to set the board back from the wall.
- `pcb_thickness_mm` is `null` for parts without a board; that `null` means "not applicable" and is
  not an unknown.
- A size with no catalogue value and no artwork gets `typical` 10 mm in its unknown (placeholder).
- A guessed opening (part matched by family only) has `face: null` and an unknown
  `openings[i]` with `typical` `"+z"`.

**One format, two apps.** The apps have separate `go.mod`s, so the hand-off types are written on
both sides. One JSON fixture (`testdata/enclosure-handoff.json`, the same file in
`fritzing/internal/enclosure` and `openscad_viewer/internal/fritzing`) is the contract: the Fritzing
side tests that `Build` produces it for the example sketch, the OpenSCAD side decodes it and
generates from it. A format change edits both copies in the same commit.

## Phase 1: Fritzing server

### 1a. Parts catalogue (`fritzing/internal/enclosure/catalogue.json`, embedded)

Typical physical data for the parts hobby builds use. Each entry has an `id` (`esp32-c3-supermini`),
size, height, PCB thickness, openings, headers, needs, and `kind`.

**Matching**, first hit wins, and the hit is reported in `source.match`:

1. `as` in the decisions file (1b) names an entry directly.
2. Exact `module_id`s listed in the entry (core library parts).
3. Regular expressions on the part's title / name from the `.fzp` (imported `.fzpz` parts such as
   the SuperMini and DHT11 have arbitrary vendor module ids, so this is the usual path for them).
4. Family plus properties (e.g. family `battery`, `voltage` / cell count).

No match leaves the object with artwork size and unknowns; it is never matched loosely.

v1 ships only the entries the example needs (ESP32-C3 SuperMini, DHT11, 3×AAA holder, slide
switch); the rest of the seed list follows once the format has proved itself. Seed list:

- Boards: ESP32-C3 SuperMini, ESP32 DevKit (30/38 pin), Wemos D1 mini, Arduino Nano, Pro Mini,
  Raspberry Pi Pico.
- Sensors: DHT11, DHT22, BME280/BMP280 breakout, DS18B20 (TO-92 and probe), PIR HC-SR501,
  HC-SR04.
- Power: AA/AAA holders (1–4 cells), 18650 holder, TP4056 charger, LiPo pouch (size asked).
- User parts: slide switch, 6 mm / 12 mm tactile button, 3 mm / 5 mm LED, 0.96" OLED.
- Wiring: Dupont housing height above header pins (about 14 mm incl. bend), soldered wire
  (about 3 mm).

Values are typical and labelled `catalogue`. The catalogue is a JSON file so adding a part is a
data change; a test checks every entry is complete and its openings lie on the object.

### 1b. Decisions file (`enclosure.json` in the project)

The person's and agent's decisions, stored like `notes.md`: a versioned project file that Fritzing
never sees, stamped with the sketch version it was written against.

Today `project.ValidFile` only accepts `.fz` / `.fzp` / `.svg` plus `notes.md`
(`fritzing/internal/project/store.go`), and the `.fzz` bundle skips only `notes.md`
(`fritzing/internal/app/app.go`). Both learn about `enclosure.json` the same way (an
`EnclosureFile` constant next to `NotesFile`): it is a valid project file and never goes into the
`.fzz`.

```json
{
  "wiring": "dupont",
  "objects": {
    "U1":   { "size_mm": { "z": 4.2 }, "source": "measured" },
    "BAT1": { "as": "holder-3xAAA" },
    "DHT1": { "outside": true },
    "R1":   { "include": false }
  }
}
```

Per object it can set any field of the hand-off (overriding catalogue and artwork), `include`,
`outside` (the object hangs outside the case: the case needs a cable exit, not a pocket), and `as`:
use this catalogue entry instead of whatever matched. `as` is for parts drawn with stand-in art,
like the example's stock 2×AA holder that is really a 3×AAA holder; field overrides still apply
on top of it.

Objects are keyed by part title. `rename_part` renames the key in `enclosure.json` in the same
save, so a rename keeps its decisions. A title that no longer exists (the part was removed) is
reported, not dropped.

### 1c. Building the hand-off (`internal/enclosure`, pure function)

`Build(summary, partInfo, catalogue, decisions) Handoff`:

1. Start from `Describe`'s parts. Leave out breadboards, wires, schematic-only symbols and power
   labels; small inline parts (resistors, capacitors, diodes in THT packages) go to `excluded`
   unless `include: true`.
2. Match a catalogue entry (`as`, module id, name pattern, family; see 1a) and record it in
   `source.match`.
3. Size: decisions, else catalogue, else the breadboard artwork's width/height
   (`sketch.ArtworkSize`, longer side as X); Z is never taken from artwork.
4. Openings / needs / headers: decisions, else catalogue, else guessed from the part's family
   (switch, pushbutton, LED, USB, sensor) with `face: null` so the face is asked.
5. Wiring: decisions, else `dupont`, which is also listed in `unknowns` so it gets confirmed.
6. Collect every `null` into `unknowns`, each with a one-line question.

Table tests with the example sketch's parts and with hand-built summaries; the example's result is
the shared fixture.

### 1d. Tools and API

- `GET /api/projects/{p}/enclosure`: the hand-off (above).
- MCP `get_enclosure(project)`: the same, plus a short text summary of the unknowns.
- MCP `set_enclosure(project, objects?, wiring?, by)`: merges decisions into `enclosure.json`
  (a `null` value removes a decision), validates titles and fields, returns the new hand-off.
- `rename_part` also renames the part's key in `enclosure.json` (see 1b).
- `get_project` shows `has_enclosure` / `enclosure_stale` like it does for notes.

## Phase 2: OpenSCAD server

### 2a. Client (`openscad_viewer/internal/fritzing`)

Same shape as `orcaslicer/internal/openscad`: `New(baseURL)`, `Enclosure(ctx, sketch)`,
`ErrNotFound`, a timeout. `FRITZING_URL` env (e.g. `http://localhost:8030`); the tool is
offered only when it is set (like `SLICER_URL` and the Slice button). Fetching the hand-off for
`import_circuit` uses the normal 30 s timeout; the version lookup for staleness (2c) uses its own
short one (about 2 s) so `get_project` never waits on a slow or stopped Fritzing.

### 2b. Generator: hand-off → `circuit.scad` (pure function, golden-file tests)

A generated, overwritten-on-import file that the case pulls in with `include <circuit.scad>`. It
must be `include`, not `use`: `use` brings in modules but not variables, and the case is built
from the `U1_size`-style variables. Golden-file tests generate from the shared fixture.

```scad
// circuit.scad: generated from Fritzing sketch "esp32c3-dht11-sensor" v14. Do not edit:
// change the parts in the Fritzing workbench (set_enclosure) and run import_circuit again.
// circuit_sketch = "esp32c3-dht11-sensor"; circuit_version = 14;

// ---- U1: ESP32-C3 SuperMini (module) ----
U1_size = [22.5, 18, 4.5];   // z: catalogue, measure
U1_pcb = 1.0;
U1_openings = [ ["usb-c", "-x", [9, 3.2], [12.5, 7]] ];
module U1_body()    { ... }  // the object as boxes, at its own origin
module U1_cutters(wall) { ... }  // its openings as solids `wall` deep, to subtract from a wall
```

Plus generic helpers: `circuit_ref(title)` draws an object with `%` (shown in OpenSCAD previews,
never in the STL), `circuit_clearance(title, gap)` grows a pocket by `gap`. Identifiers are the
part titles sanitised (`U1`, `DHT1`); a title that can't be an identifier gets a prefix.

### 2c. MCP `import_circuit(project, sketch, by)`

Fetches the hand-off, writes `circuit.scad` (a normal versioned save, so it renders and shows in
the code view) and returns: objects, unknowns (with the `circuit.scad` line of each value, so the
agent can `add_comment` there), and what changed since the last import (objects added/removed,
sizes changed).

The tool does not add comments itself: every import rewrites the whole file, and comments are
re-anchored on save, so tool-made comments on a regenerated file would drift onto the wrong lines.
Asking about unknowns is the agent's job, guided by the skill.

`get_project` reads the version line of `circuit.scad`, asks Fritzing for the current sketch version
(short timeout, skipped quietly if Fritzing is down or slow) and reports `circuit_stale`.

### 2d. Project file rules

`circuit.scad` is an ordinary `.scad` file (already allowed). A save that edits it by hand is
allowed but warned: the next import overwrites it.

## Phase 3: Skills and docs

- New skill `skills/circuit-enclosure/SKILL.md`: the loop, end to end:
  1. In Fritzing: `get_enclosure`, ask the person which objects go outside, which face each port
     and control faces, Dupont or soldered; record with `set_enclosure`.
  2. In OpenSCAD: `import_circuit`, `add_comment` on each unknown line, design the case around the
     `circuit_*` modules (never retype the numbers), cut openings with `U1_cutters`. Pull the
     file in with `include <circuit.scad>`, never `use` (variables would be missing).
  3. Measurements given later go into Fritzing (`set_enclosure`, `source: measured`), then
     `import_circuit` again; the case follows because it only uses the variables.
  Hands off to `scad-printability` as usual.
- `fritzing-workbench` skill: at the end of a circuit, offer `get_enclosure`.
- `openscad-workbench` skill: point to `circuit-enclosure` for a case around a circuit.
- READMEs of both apps, root README ("how the workbenches fit together"), CLAUDE.md,
  `docker-compose.yaml` (`FRITZING_URL=http://fritzing:8030` for the OpenSCAD service), and the
  MCP server instructions of both apps.

## Phase 4: Prove it on the example

Redo `examples/esp32-temperature-sensor` through the new path: set the decisions for the
sketch (3×AAA holder instead of the 2×AA art, DHT11 inside with vents, Dupont), import, rebuild
`case.scad` on `circuit.scad`. Compare with the hand-typed case: same size or better, every
number traceable to the catalogue or a measurement, unknowns listed in the README. This is the
acceptance test.

## Order

Build a thin slice through both apps first and prove it on the example, then widen it.

| Step | What | Where | Commit |
|---|---|---|---|
| 1 | Fix the format: Go types, shared fixture, axes rule, `source.match`, `as` (update this plan if anything moves) | both | part of 2 |
| 2 | v1 Fritzing: catalogue with the example's four parts + completeness test, `Build` + table tests, `get_enclosure` / API, `enclosure.json` + `set_enclosure` (incl. `as`), `ValidFile` and `.fzz` exclusion | fritzing | `feat(fritzing): get_enclosure hand-off` |
| 3 | v1 OpenSCAD: client, generator + golden tests against the fixture, `import_circuit` (no staleness yet) | openscad_viewer | `feat(openscad): import_circuit` |
| 4 | Phase 4 on the example: the acceptance test | examples | `examples: ...` |
| 5 | Widen: full catalogue seed list, `enclosure_stale` / `circuit_stale`, `rename_part` keeping decisions, `circuit-enclosure` skill and the other skills, READMEs, CLAUDE.md, `FRITZING_URL` in `docker-compose.yaml`, MCP server instructions | all | `feat(...)`, `docs(skills): ...` |

Steps 2 and 3 can run in parallel once step 1 is done (the `go-app-dev` agent for each); there is no
UI work in this plan.

## Decisions (were open questions)

1. **Comments on unknown lines:** left to the agent (skill), not added by `import_circuit`;
   regenerated files would move tool-made comments onto the wrong lines. The tool returns the
   line of each unknown.
2. **Default wiring:** Dupont (taller, so the case errs roomy), listed as an unknown so it is
   confirmed.
3. **Wire lengths:** not in the hand-off; breadboard drawing lengths say nothing about the build.

## Later

- PCB layouts: board outline, part positions and rotation, mounting holes, from the PCB view.
- Reference objects drawn translucent in the 3D viewer (a separate render of the `%` objects).
- STEP models for catalogue parts (see the STEP import idea) replacing the boxes.
- A per-object "measure me" view in the Fritzing UI that writes `set_enclosure` directly.

## Follow-ups (from step 5)

- Catalogue values other than the example's four parts are typical figures, several derived (AA/AAA
  holders from cell size plus wall) or guessed (HC-SR04 transducer and tactile button cap positions).
  Every `protrudes_mm` except the SuperMini's 0.8 is an assumed 0; micro/mini USB sockets often
  stand out. Check entries against real parts as they get used.
- `enclosure_stale` turns true after any sketch save (like `notes_stale`), even a wire move that
  changes nothing physical. Comparing the built hand-off instead of the version would be quieter.
- The hand-edit warning for `circuit.scad` is shown on MCP saves only, not on saves from the web UI.
- An `enclosure.json` written before `protrudes_mm` existed with opening overrides no longer loads.
