// circuit.scad: generated from Fritzing sketch "esp32c3-dht11-sensor" v49. Do not edit:
// change the parts in the Fritzing workbench (set_enclosure) and run import_circuit again.
// circuit_sketch = "esp32c3-dht11-sensor"; circuit_version = 49;
// <ID>_openings entries: [kind, face, at_mm, hole_mm, protrudes_mm]. at_mm is the hole centre from the
// face's lower-left corner seen from outside; hole_mm is the hole to cut; protrudes_mm is how far the
// shell sticks out past the face (0 when flush). Append-only: a case reads the elements by index.

circuit_wiring = "soldered";   // wiring: decided

// ---- BAT1 (3xAAA): 3 x AAA battery holder (power) ----
BAT1__3xAAA__size = [48, 36, 14];   // x, y: catalogue, measure; z: catalogue, measure
BAT1__3xAAA__openings = [];
BAT1__3xAAA__outside = false;

module BAT1__3xAAA__body() {
    cube(BAT1__3xAAA__size);
}

module BAT1__3xAAA__cutters(wall) {
    // no openings
}

// ---- DHT1: DHT11 (sensor) ----
DHT1_size = [15.5, 12, 5.5];   // x, y: catalogue, measure; z: catalogue, measure
DHT1_openings = [];
DHT1_outside = false;
// needs: airflow
// needs: away-from-heat

module DHT1_body() {
    cube(DHT1_size);
}

module DHT1_cutters(wall) {
    // no openings
}

// ---- SW1: Slide switch SPDT (SS12D00) (switch) ----
SW1_size = [8.6, 4.4, 4.5];   // x, y: catalogue, measure; z: catalogue, measure
SW1_openings = [["lever", "+z", [4.3, 2.2], [7, 3], 0]];   // openings: catalogue, measure
SW1_outside = false;

module SW1_body() {
    cube(SW1_size);
}

module SW1_cutters(wall) {
    // lever on the +z face (catalogue, measure)
    translate([4.3, 2.2, SW1_size[2] + wall / 2]) cube([7, 3, wall], center = true);
}

// ---- U1: ESP32-C3 SuperMini (module) ----
U1_size = [22.5, 18, 4.5];   // x, y: catalogue, measure; z: typical, measure
U1_pcb = 1;   // board under the part
U1_openings = [["usb-c", "-x", [9, 2.6], [12.5, 7], 0.8]];   // openings: catalogue, measure
U1_outside = false;
// needs: antenna-keepout (face +x, 6 mm deep)
// header: 8 pins, on +y, pitch 2.54 mm
// header: 8 pins, on -y, pitch 2.54 mm

module U1_body() {
    cube([U1_size[0], U1_size[1], U1_pcb]);
    translate([0, 0, U1_pcb]) cube([U1_size[0], U1_size[1], U1_size[2] - U1_pcb]);
}

module U1_cutters(wall) {
    // usb-c on the -x face (catalogue, measure)
    translate([-wall / 2, U1_size[1] - 9, 2.6]) cube([wall, 12.5, 7], center = true);
}

// Helpers selected by title. circuit_ref(title) shows a part as a background (%) shape;
// circuit_clearance(title, gap) is the part's box grown by gap on every side.
module circuit_ref(title) {
    if (title == "BAT1 (3xAAA)") { % BAT1__3xAAA__body(); }
    else if (title == "DHT1") { % DHT1_body(); }
    else if (title == "SW1") { % SW1_body(); }
    else if (title == "U1") { % U1_body(); }
    else echo(str("circuit_ref: no part titled ", title));
}

module circuit_clearance(title, gap) {
    if (title == "BAT1 (3xAAA)") { translate([-gap, -gap, -gap]) cube([BAT1__3xAAA__size[0] + 2 * gap, BAT1__3xAAA__size[1] + 2 * gap, BAT1__3xAAA__size[2] + 2 * gap]); }
    else if (title == "DHT1") { translate([-gap, -gap, -gap]) cube([DHT1_size[0] + 2 * gap, DHT1_size[1] + 2 * gap, DHT1_size[2] + 2 * gap]); }
    else if (title == "SW1") { translate([-gap, -gap, -gap]) cube([SW1_size[0] + 2 * gap, SW1_size[1] + 2 * gap, SW1_size[2] + 2 * gap]); }
    else if (title == "U1") { translate([-gap, -gap, -gap]) cube([U1_size[0] + 2 * gap, U1_size[1] + 2 * gap, U1_size[2] + 2 * gap]); }
    else echo(str("circuit_clearance: no part titled ", title));
}
