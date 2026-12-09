// Case for ESP32-C3 SuperMini + DHT11 on 3 x AAA (Fritzing sketch esp32c3-dht11-sensor)
// Part sizes come ONLY from circuit.scad (generated). Case numbers are below.
//
// Layout (top view, -y = front):
//   [ battery bay (holder flat on floor) ][ U1 column ][|][ DHT11 chamber ]
//   [ switch strip along front wall      ]   USB-C out front     vents all round
// Orientation of parts:
//   BAT1: lying flat, its x along case x.
//   U1:   rotated 90 deg about z: its -x face (USB-C) faces the case FRONT (-y) wall,
//         its +x face (antenna, 6 mm keep-out) faces the back, into an empty column.
//   SW1:  lying on its side, its +z face (lever) faces the FRONT wall.
//   DHT1: lying flat, grille up, under the lid vents, in its own chamber behind a partition.
// Print: box on its floor; lid upside down (top plate on the bed, lip up). No supports.

use <workbench.scad>
include <circuit.scad>

/* [Case] */
wall    = 2;     // side walls
floor_t = 2;     // floor
lid_t   = 2;     // lid plate
gap     = 1;     // clearance around parts
fit     = 0.2;   // lid lip clearance per side
lip_h   = 3;     // lid lip depth
lip_t   = 1.2;   // lid lip thickness
wire_room = (circuit_wiring == "dupont") ? 14 : 3;   // above the tallest part

/* [Mounts] */
u1_lift   = 2;   // board raised on ribs so solder joints underneath clear the floor
guide_t   = 1.2;
part_h    = 0;   // (unused placeholder)
vent_w    = 2;   // vent slot width (vertical slots: bridge = vent_w)
vent_len  = 10;

$fn = 48;

// ---------- derived layout (inner coordinates, origin at inner front-left-floor) ----------
bat = BAT1__3xAAA__size;
sw_strip = SW1_size[2] + 2.5;                 // switch body depth + room for its lugs
bat_x0 = gap;           bat_y0 = sw_strip + gap;
u1_col_x0 = bat_x0 + bat[0] + gap + 1;        // U1 column start
u1_col_w  = U1_size[1] + 2*(guide_t + fit) + 2;
part_x0   = u1_col_x0 + u1_col_w;             // partition
part_t    = 2;
dht_x0    = part_x0 + part_t;                 // DHT chamber start
dht_w     = DHT1_size[1] + 2*(guide_t + gap) + 2;

in_x = dht_x0 + dht_w;
in_y = max(bat_y0 + bat[1] + gap, U1_size[0] + 6 + 4);
in_h = max(bat[2], U1_size[2] + u1_lift, DHT1_size[2]) + wire_room + 1;

out_x = in_x + 2*wall;
out_y = in_y + 2*wall;
box_h = floor_t + in_h;

// U1 placement (inner coords): board footprint after rotation is U1_size[1] (x) by U1_size[0] (y)
u1_x0 = u1_col_x0 + (u1_col_w - U1_size[1]) / 2;
u1_y0 = U1_openings[0][4] + 0.3;              // USB shell protrudes past the board face
// DHT placement
dht_px0 = dht_x0 + (dht_w - DHT1_size[1]) / 2;
dht_py0 = (in_y - DHT1_size[0]) / 2;
// SW1 placement: centre of switch along x
sw_cx = bat_x0 + bat[0] / 2;

// ---------- checks the case relies on ----------
assert(U1_openings[0][0] == "usb-c" && U1_openings[0][1] == "-x", "U1 USB-C expected on its -x face");
assert(SW1_openings[0][0] == "lever" && SW1_openings[0][1] == "+z", "SW1 lever expected on its +z face");
usb_hole = U1_openings[0][3];
usb_at   = U1_openings[0][2];
usb_cz   = floor_t + u1_lift + usb_at[1];     // absolute z of USB centre
assert(usb_cz - usb_hole[1]/2 > floor_t + 0.5, "USB hole would cut into the floor");
sw_hole  = SW1_openings[0][3];
assert(sw_hole[0] <= 10, "switch slot top would be a bridge over 10 mm");
assert(vent_w <= 10, "vent bridge too long");
part_top = in_h - lip_h - 0.5;                // partition stops below the lid lip
assert(part_top > DHT1_size[2] + 1, "partition too low to shield the DHT11");
assert(u1_y0 + U1_size[0] + 6 <= in_y, "antenna keep-out: need 6 mm free behind U1");
echo(outer_size = [out_x, out_y, box_h + lid_t], inner = [in_x, in_y, in_h]);
usb_bridge = 6;   // flat top of the USB opening after the 45 deg chamfers
assert(usb_bridge <= 10 && usb_cz + usb_hole[1]/2 + (usb_hole[0] - usb_bridge)/2 < box_h - 1, "USB opening roof");
echo(usb_centre_z = usb_cz, usb_roof_bridge = usb_bridge);

// ---------- helpers ----------
module inner() { translate([wall, wall, floor_t]) children(); }

// USB opening through the front wall: rectangle with a 45 deg gable roof (no flat bridge)
module usb_cut() {
    w = usb_hole[0]; h = usb_hole[1];
    cx = wall + u1_x0 + usb_at[0];
    translate([cx, wall + 0.5, usb_cz]) rotate([90, 0, 0])
        linear_extrude(wall + 1)
            polygon([[-w/2, -h/2], [w/2, -h/2], [w/2, h/2],
                     [usb_bridge/2, h/2 + (w - usb_bridge)/2], [-usb_bridge/2, h/2 + (w - usb_bridge)/2], [-w/2, h/2]]);
}

module vent_slots_y(x0, n, y, z0) {   // vertical slots through a +-y wall
    for (i = [0:n-1]) translate([x0 + i*(vent_w*2), y - 0.5, z0]) cube([vent_w, wall + 1, vent_len]);
}
module vent_slots_x(y0, n, x, z0) {   // vertical slots through a +-x wall
    for (i = [0:n-1]) translate([x - 0.5, y0 + i*(vent_w*2), z0]) cube([wall + 1, vent_w, vent_len]);
}

// ---------- box ----------
module box() {
    difference() {
        cube([out_x, out_y, box_h]);
        translate([wall, wall, floor_t]) cube([in_x, in_y, in_h + 1]);
        usb_cut();
        // switch lever slot in the front wall (7 x 3: short bridge)
        translate([wall + sw_cx - sw_hole[0]/2, -0.5, floor_t + SW1_size[1]/2 - sw_hole[1]/2])
            cube([sw_hole[0], wall + 1, sw_hole[1]]);
        // DHT chamber vents: outer +x wall, front and back walls, floor
        vz = floor_t + 2;
        vent_slots_x(wall + 4, floor((in_y - 8) / (vent_w*2)), wall + in_x, vz);
        vent_slots_y(wall + dht_x0 + 2, floor((dht_w - 2) / (vent_w*2)), 0, vz);
        vent_slots_y(wall + dht_x0 + 2, floor((dht_w - 2) / (vent_w*2)), wall + in_y, vz);
        // floor vents in front of and behind the DHT11 (never under its rails)
        for (y = [for (yy = [4 : vent_w*2 : dht_py0 - 2 - vent_w]) yy,
                  for (yy = [dht_py0 + DHT1_size[0] + 2 : vent_w*2 : in_y - 4 - vent_w]) yy])
            translate([wall + dht_x0 + 2, wall + y, -0.5]) cube([dht_w - 4, vent_w, floor_t + 1]);
    }
    // everything below starts inside the floor (z = floor_t - 0.5): 0.5 mm overlap, stands on the floor
    sink = 0.5;
    inner() {
        // battery bay: low corner guides (holder fixed with double-sided tape)
        for (p = [[bat_x0 - guide_t, bat_y0 - guide_t], [bat_x0 + bat[0], bat_y0 - guide_t],
                  [bat_x0 - guide_t, bat_y0 + bat[1] - 4], [bat_x0 + bat[0], bat_y0 + bat[1] - 4]])
            translate([p[0], p[1], -sink]) cube([guide_t, 4 + guide_t, 4 + sink]);
        // U1 cradle: two ribs across the board (USB end and antenna end), raise it u1_lift
        for (yy = [u1_y0 + 1, u1_y0 + U1_size[0] - 3])
            translate([u1_x0 + 2, yy, -sink]) cube([U1_size[1] - 4, 2, u1_lift + sink]);
        // side guides at the four corners, up to board top + 0.5
        g_h = u1_lift + U1_pcb + 0.5;
        for (xx = [u1_x0 - fit - guide_t, u1_x0 + U1_size[1] + fit])
            for (yy = [u1_y0 + 1, u1_y0 + U1_size[0] - 5])
                translate([xx, yy, -sink]) cube([guide_t, 4, g_h + sink]);
        // back stop behind the antenna end (USB plug pushes the board backwards)
        translate([u1_x0 + U1_size[1]/2 - 3, u1_y0 + U1_size[0] + fit, -sink]) cube([6, guide_t, g_h + sink]);
        // switch pocket: side cheeks + back tabs against the front wall
        sw_x0 = sw_cx - SW1_size[0]/2;
        for (xx = [sw_x0 - fit - guide_t, sw_x0 + SW1_size[0] + fit])
            translate([xx, -sink, -sink]) cube([guide_t, SW1_size[2] + fit + guide_t + sink, SW1_size[1] - 0.5 + sink]);
        for (xx = [sw_x0 - fit - guide_t, sw_x0 + SW1_size[0] + fit - 1.5])
            translate([xx, SW1_size[2] + fit, -sink]) cube([guide_t + 1.5, guide_t, SW1_size[1] - 0.5 + sink]);
        // partition between U1 column and DHT chamber, with a wire pass at the bottom
        difference() {
            translate([part_x0, -sink, -sink]) cube([part_t, in_y + 2*sink, part_top + sink]);
            translate([part_x0 - 0.5, in_y/2 - 3, 1]) cube([part_t + 1, 6, 4]);   // 6 mm bridge
        }
        // DHT cradle: two side rails
        for (xx = [dht_px0 - fit - guide_t, dht_px0 + DHT1_size[1] + fit])
            translate([xx, dht_py0, -sink]) cube([guide_t, DHT1_size[0], 2.5 + sink]);
    }
}

// ---------- lid (modelled in print orientation next to the box: plate on the bed, lip up) ----------
lid_off = out_x + 10;
module lid() {
    translate([lid_off, 0, 0]) {
        difference() {
            cube([out_x, out_y, lid_t]);
            // vents above the DHT chamber (mirrored: lid is flipped, so x runs the other way)
            for (i = [0:floor((in_y - 10) / (vent_w*2)) - 1])
                translate([out_x - wall - dht_x0 - dht_w + 2, wall + 5 + i*vent_w*2, -0.5])
                    cube([dht_w - 4, vent_w, lid_t + 1]);
        }
        // lip: a ring standing fully on the plate (overlap 0.5 into the plate)
        translate([wall + fit, wall + fit, lid_t - 0.5])
            difference() {
                cube([in_x - 2*fit, in_y - 2*fit, lip_h + 0.5]);
                translate([lip_t, lip_t, -1]) cube([in_x - 2*fit - 2*lip_t, in_y - 2*fit - 2*lip_t, lip_h + 2]);
            }
    }
}
assert(fit > 0 && lip_t >= 0.8, "lid lip too thin to print");
echo(lid_lip_on_plate_overlap = 0.5);

part("box") box();
part("lid") lid();

// reference shapes (preview only)
translate([wall, wall, floor_t]) {
    translate([bat_x0, bat_y0, 0]) circuit_ref("BAT1 (3xAAA)");
    translate([u1_x0 + U1_size[1], u1_y0, u1_lift]) rotate([0, 0, 90]) circuit_ref("U1");
    translate([dht_px0 + DHT1_size[1], dht_py0, 0]) rotate([0, 0, 90]) circuit_ref("DHT1");
    translate([sw_cx - SW1_size[0]/2, SW1_size[2], 0]) rotate([90, 0, 0]) circuit_ref("SW1");
}
feature("USB-C", [wall + u1_x0 + usb_at[0], 0, usb_cz]);
feature("power switch", [wall + sw_cx, 0, floor_t + SW1_size[1]/2]);
