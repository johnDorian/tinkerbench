# ESP32-C3 SuperMini + DHT11 temperature and humidity sensor on 3 × AAA

> **Disclaimer:** an AI agent (the builder) designed all of this in one go from the prompt below. Nothing here has been built, measured, flashed or printed. The part sizes are catalogue or typical values, and the pinout of the board comes from a community Fritzing part. Check both against your own parts before you solder or print.

This is a **blind run**, made with `task blind:run` ([scripts/blind-run.sh](../../scripts/blind-run.sh)). The builder started from empty workbenches (Fritzing, OpenSCAD, OrcaSlicer) and had no access to the tinkerbench repo or to an earlier example. This README was written afterwards from the files the workbenches produced, the builder's final answers and read-only checks with the workbench tools. I could not ask the builder follow-up questions in this session, so anything the builder did not write down is marked as unknown below.

## The prompt

> I want to use a supermicro esp board with a DHT11 to create a temperature hudmitdy sensor. Design the circuit for me in fritzing including using aaa batteries. After the circuit is finished and the amount of batteries is determined design a case for it.

Follow-up prompt:

> Now slice the case in OrcaSlicer so it is ready to print: PETG, 0.20mm Standard, with a brim and supports.

How the builder read the parts that were unclear or left open:

- **"supermicro esp board"**: read as the **ESP32-C3 SuperMini**.
- **"temperature hudmitdy"**: read as temperature and humidity, which is what the DHT11 measures.
- **"the amount of batteries"**: the prompt left this to the builder. It chose **3 × AAA** (see [Power](#power-3--aaa)).
- **Things the prompt did not mention, which the builder decided without asking:** soldered wires instead of Dupont jumpers, the sensor inside the case in its own vented chamber instead of outside on a cable, a push-fit lid with no screws, an on/off slide switch, and a battery-voltage divider so the firmware can read the battery level.
- **"with a brim and supports"**: brim set to *outer only* and supports turned on, even though the case was designed to print without them (see [Slice](#slice-orcaslicer-workbench)).

## Files

| File | What it is |
|---|---|
| [esp32c3-dht11-sensor.fzz](esp32c3-dht11-sensor.fzz) | Fritzing sketch (breadboard and schematic views). It contains the two imported community parts. |
| [wiring.md](wiring.md) | The circuit as text: the builder's notes (power, connections, firmware pins, checks before power-up), followed by the connection list, pins in use and parts list from the Fritzing workbench. |
| [fritzing-workbench.png](fritzing-workbench.png) | Screenshot of the Fritzing workbench, breadboard view |
| [fritzing-schematic.png](fritzing-schematic.png) | Schematic view |
| [enclosure.json](enclosure.json) | The case decisions recorded in Fritzing: soldered wiring, and BAT1 treated as a 3 × AAA holder |
| [circuit.scad](circuit.scad) | Generated from the Fritzing sketch: sizes, openings and needs of the parts that go in the case |
| [case.scad](case.scad) | The case: box and lid. This was `main.scad` in the OpenSCAD workbench. |
| [case.stl](case.stl) | Box and lid as one STL, laid out side by side in print orientation (206.4 × 49 × 20 mm) |
| [openscad-workbench.png](openscad-workbench.png) | Screenshot of the OpenSCAD workbench |
| [orcaslicer-plate.png](orcaslicer-plate.png) | Screenshot of the sliced plate in the OrcaSlicer workbench (preview) |

`case.scad` starts with `use <workbench.scad>` and `include <circuit.scad>`. To open it outside the workbench, put [workbench.scad](../../openscad_viewer/internal/render/library/workbench.scad) next to it; `circuit.scad` is already in this folder.

## Circuit (Fritzing workbench)

![Breadboard view in the Fritzing workbench](fritzing-workbench.png)

![Schematic](fritzing-schematic.png)

### Parts

| Title | Part | Fritzing part used |
|---|---|---|
| U1 | ESP32-C3 SuperMini | community part `esp32-c3-super-mini-tht`, imported from the [Fritzing forum](https://forum.fritzing.org/t/need-esp32-c3-super-mini-board-model/20561) |
| DHT1 | DHT11, bare 4-pin sensor | community part, imported from the [Fritzing forum](https://forum.fritzing.org/t/humidity-and-temperature-sensor-dht11/6307) |
| BAT1 (3xAAA) | 3 × AAA holder | Fritzing's **4 × AAA** battery mount, used as stand-in art because the library has no 3 × AAA holder |
| SW1 | Slide switch (SS12D00 size in the case) | SparkFun SPDT switch from the core library, wired as on/off with pin S left free. The parts list in wiring.md shows its title as "SPST Switch". |
| R1 | 10 kΩ | DHT11 data pull-up |
| R2, R3 | 100 kΩ each | battery voltage divider |

The builder named the forum threads as its sources. It did not record the exact `.fzpz` file names.

### Power: 3 × AAA

The pack goes through SW1 to the SuperMini's **5V pin**, and the board's own regulator makes 3.3 V. The builder's reasoning, from its notes:

- **3 × AAA alkaline** gives 4.5 V fresh and about 3.3 V when empty. The onboard LDO (assumed ME6211-type, about 0.1 V dropout at low load) works down to a pack voltage of about 3.4 V, near the end of the cells' useful life.
- **Not 2 × AAA:** 3.0 V fresh is too low for the 3.3 V rail once the cells sag and the radio transmits.
- **Not 4 × AAA:** fresh alkalines give over 6 V, which the builder says is at the LDO's absolute maximum input. 4 × NiMH (4.8 V) would be fine.
- Never connect the pack to the 3V3 pin.

The regulator type and its limits are the builder's assumption about a typical board. They were not checked against your board.

### Pins

| Connection | Board pin (Fritzing U1 pin) |
|---|---|
| Switched battery + | 5V (pin 16) |
| Battery − | GND (pin 15) |
| DHT11 Vcc, R1 | 3.3V (pin 14) |
| DHT11 Data, other end of R1 | GPIO4 (pin 13) |
| Divider midpoint (R2 to switched +, R3 to GND) | GPIO0 / ADC1_CH0 (pin 9) |

The GPIO numbers come from the labels on the imported part's schematic symbol (see the schematic). For firmware, the builder's notes give `DHT_PIN = 4` (DHT11 type) and `VBAT_PIN = 0`. The battery voltage is 2 × the ADC reading (use `analogReadMilliVolts` with 11 dB attenuation); sleep or warn below about 3.4 V. Strapping pins GPIO2, GPIO8 and GPIO9 are left free on purpose. The notes suggest deep sleep between readings (every 5–10 min, for example) with Wi-Fi on as briefly as possible. While SW1 is on, the divider draws about 22 µA all the time. No firmware was written.

### Before powering up

- **Compare the SuperMini pinout** with the silkscreen on your board. It comes from a community part.
- **Switch SW1 off, or take the cells out, before plugging in USB** to flash. On many SuperMini boards the 5V pin is connected straight to USB VBUS.
- Measure the pack voltage at the 5V pin. It should be under 5 V.
- If you use a **3-pin DHT11 module** on a small PCB instead of the bare sensor, leave out R1 (these modules usually have a pull-up already) and read its pin labels, because the order differs between sellers.
- Build with a real 3 × AAA holder, not the 4 × AAA one in the drawing.

### What the checks reported

- `check_circuit`: **0 errors, 0 warnings** in the breadboard and schematic views (re-run for this README).
- `check_layout`: no errors or warnings, only info notes, in either view. Breadboard: 12 wires, 3 crossings (one between different nets, which is harmless because wires only join at their ends), one long wire, a few wires passing close to pins on other nets, tidiness 84.5/100. Schematic: 6 crossings, 2 long wires, tidiness 84.5/100.
- The builder reports that its first draft did not connect the battery minus to the board's GND. It found this in the connection list and fixed it.
- Only the breadboard and schematic views are wired. The PCB view has no traces.

## Case (OpenSCAD workbench)

![OpenSCAD workbench with the box and lid](openscad-workbench.png)

### Size and features

- **Outside:** 98.2 × 49 × 22 mm with the lid on (box 20 mm high plus a 2 mm lid). **Inside:** 94.2 × 45 × 18 mm. Walls, floor and lid are 2 mm.
- **Battery bay** on the left: four low corner guides (4 mm high) around a 48 × 36 × 14 mm holder lying flat. Fix the holder with double-sided tape.
- **SuperMini** turned so its USB-C port faces the front wall. It sits on two 2 mm ribs (so solder joints underneath clear the floor), with corner guides and a back stop that takes the push of a USB plug. The **USB-C opening** in the front wall has a 45° gable roof, leaving a 6 mm flat bridge. The antenna end faces an empty column with at least 6 mm clear.
- **Switch** in a pocket against the front wall, its lever through a 7 × 3 mm slot.
- **DHT11 chamber** on the right, behind a 2 mm partition that shields it from the ESP's heat. The partition has a 6 × 4 mm wire pass at the bottom. The DHT11 lies flat, grille up, between two rails. Vent slots, 2 mm wide, are cut in the side wall, the front and back walls, the floor and the lid above the chamber.
- **Lid:** push-fit, with a 3 mm deep, 1.2 mm thick lip and 0.2 mm clearance per side. No screws. The builder warns that it may loosen and need a drop of glue or a tighter fit.

### How it prints

The box stands on its floor. The lid is modelled already flipped, with its flat top on the bed and the lip pointing up. When you assemble, turn the lid over left to right so its vents end up over the sensor. The builder designed it to print **without supports**.

### Printability checks

`case.scad` holds `assert()` checks, and the model rendered with all of them passing:

- The USB opening stays above the floor (centre at z = 6.6 mm), and its roof is a gable with a 6 mm bridge that stays below the top of the box.
- The switch slot is at most 10 mm wide (a short bridge), and the vent slots bridge 2 mm.
- The partition is taller than the DHT11 and stops below the lid lip.
- The antenna keep-out (6 mm behind U1) fits.
- The lid lip is at least 0.8 mm thick and has clearance.
- Mounts start 0.5 mm inside the floor, so none of them floats.

### How the case was built from the circuit

1. In Fritzing, the builder recorded the case decisions with `set_enclosure` ([enclosure.json](enclosure.json)): wiring **soldered**, and BAT1 is a **3 × AAA holder** (not the 4 × AAA in the art).
2. `import_circuit` turned this into [circuit.scad](circuit.scad): each part's size, the USB-C and switch-lever openings, and the needs (DHT11: airflow and away from heat; U1: 6 mm antenna keep-out on its +x face).
3. [case.scad](case.scad) includes `circuit.scad` and derives every part dimension from its variables (`BAT1__3xAAA__size`, `U1_size`, `U1_openings`, `SW1_size`, `DHT1_size`, `circuit_wiring`). The height above the tallest part is 3 mm for soldered wires; with Dupont wiring it would be 14 mm. When a measurement changes in Fritzing and is re-imported, the case resizes itself.

### Measure before printing

The builder left a comment in the workbench on `circuit.scad` asking for these readings. None has been measured.

| What | Value the case uses | Source |
|---|---|---|
| SuperMini height, underside of board to top of USB-C shell | 4.5 mm | typical (the only open question in `get_enclosure`) |
| SuperMini board size | 22.5 × 18 mm, 1 mm PCB | catalogue |
| USB-C opening on the SuperMini | centre 9 mm along, 2.6 mm up; hole 12.5 × 7 mm; shell sticks out 0.8 mm | catalogue |
| 3 × AAA holder | 48 × 36 × 14 mm | catalogue (holders differ between sellers) |
| DHT11 | 15.5 × 12 × 5.5 mm | catalogue |
| Slide switch | 8.6 × 4.4 × 4.5 mm, lever slot 7 × 3 mm | catalogue |

In the workbench, enter measured values in Fritzing (`set_enclosure`, source "measured") and run `import_circuit` again. With only the files in this folder, change the values in `circuit.scad`.

## Slice (OrcaSlicer workbench)

![Sliced plate in OrcaSlicer](orcaslicer-plate.png)

- **Printer:** Anycubic Kobra 3, 0.4 mm nozzle
- **Process:** 0.20mm Standard @Anycubic Kobra 3 0.4 nozzle
- **Filament:** Anycubic PETG @Anycubic Kobra 3 0.4 nozzle (the builder picked it over "Generic PETG")
- **Overrides:** `brim_type = outer_only` (preset: auto_brim) and `enable_support = 1` (preset: off). Support type stays at the preset's tree(auto). Everything else is the preset: 15 % crosshatch infill, 2 walls, 5 mm brim, nozzle 230 °C, bed 70 °C on the High Temp Plate.
- **Plate:** one object, the STL with box and lid side by side, already in print orientation.

**Result:** about **1 h 17 min** (4634 s), **34.4 g / 11.24 m** of filament, **100 layers** up to 20 mm. G-code: `esp32c3-dht11-case-petg_PETG_0.20_1h17m.gcode` (not in this folder). OrcaSlicer gave no warnings. Its log has three lines reading "Not precalculated Placeable areas requested"; the builder reads these as normal for tree supports, and the slice finished.

Supports were turned on because the prompt asked for them, but the case does not need them. The preview shows tree supports at the USB-C opening and the switch slot. The builder expects support may also end up in the partition's wire pass and the vent slots, and you will have to pick it out. To avoid that, turn supports off and slice again.

## Cost

What the builder agent used, as Claude Code reported it (API prices; on a subscription plan this is usage, not a bill). Models: claude-haiku-5-5, claude-opus-5-5.

| Step | Turns | Time | Tokens in (of which cached) | Tokens out | Cost |
|---|---|---|---|---|---|
| Circuit and case (the prompt) | 100 | 7 min | 3.3 M (3.2 M) | 44 k | $2.68 |
| Slicing (the follow-up) | 11 | <1 min | 1.1 M (1.1 M) | 2 k | $0.32 |
| **Total** | 111 | 8 min | 4.4 M (4.2 M) | 46 k | **$3.00** |

Writing this README (a second agent asking the builder about its decisions) is not included.

## Not done

- **Nothing was built, measured, flashed or printed.** The print was not started: the printer showed as offline ("Printing off").
- **No firmware.** Only the pins and suggestions in [wiring.md](wiring.md).
- **No part sizes measured.** See the table above. The SuperMini's height is a typical value.
- **SuperMini pinout and regulator not checked** against a real board.
- **Battery drawing:** the Fritzing art shows a 4 × AAA holder. No 3 × AAA part was imported or made.
- **No PCB layout.** Only the breadboard and schematic are wired.
- **Battery life** was not estimated. Only the divider's quiescent current (about 22 µA) is stated.
- **Not covered by the files:** how the holder's leads and the wires are routed inside the box, how the board is held down beyond its guides, and whether the push-fit lid holds in PETG.
- **The builder was not asked follow-up questions** for this README. The exact `.fzpz` files imported and any reasoning beyond its summary and notes are unknown.
