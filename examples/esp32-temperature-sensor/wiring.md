# esp32c3-dht11-sensor: wiring

# ESP32-C3 SuperMini + DHT11 battery sensor

## Purpose
Battery-powered temperature and humidity sensor. The ESP32-C3 SuperMini wakes from deep sleep, reads the DHT11, sends the reading over Wi-Fi or BLE, and goes back to sleep.

## Power: 3 x AAA (decided)
- **3 x AAA alkaline in series = 4.5 V fresh, about 3.3 V when empty.** The pack goes through SW1 to the SuperMini's **5V pin**. The onboard LDO (ME6211-type, about 0.1 V dropout at low load) then makes 3.3 V. This works down to a pack voltage of about 3.4 V, which is close to the end of an alkaline cell's useful life.
- Why not 2 x AAA: 3.0 V fresh is below what the 3.3 V rail needs once the cells sag, and the radio brown-outs.
- Why not 4 x AAA: 6.0 V+ from fresh alkalines is at the LDO's absolute maximum input. (4 x NiMH at 4.8 V would be fine.)
- **The drawing uses Fritzing's 4 x AAA mount as stand-in art, because the library has no 3 x AAA holder.** Build it with a real 3 x AAA holder; the case is designed for a 3 x AAA holder.
- Never connect the pack to the 3V3 pin.
- **USB + batteries:** on many SuperMini boards the 5V pin connects straight to USB VBUS. Switch SW1 **off** (or take the cells out) before plugging in USB to flash.

## Connections
| From | To | Note |
|---|---|---|
| BAT+ | SW1 common (P) | |
| SW1 O | U1 5V, R2 top | switched supply |
| BAT- | R3 bottom, U1 GND, DHT11 GND | ground |
| U1 3V3 | DHT11 Vcc, R1 | sensor powered from 3.3 V |
| U1 GPIO4 | DHT11 Data | R1 10k pull-up to 3V3 |
| R2/R3 midpoint | U1 GPIO0 (A0) | battery divider 100k/100k |

## Firmware
- `DHT_PIN = 4` (GPIO4), `DHT11` type.
- `VBAT_PIN = 0` (GPIO0/ADC1_CH0). Vbat = 2 x ADC reading (use `analogReadMilliVolts`, 11 dB attenuation). Go into long sleep or warn below about 3.4 V.
- Strapping pins GPIO2/8/9 are left free on purpose.
- Use deep sleep between readings (for example every 5-10 min) and keep Wi-Fi on for as short a time as possible. The divider draws about 22 uA all the time while SW1 is on.

## Check before powering up
- If you use a **3-pin DHT11 module** (on a small PCB) instead of the bare 4-pin sensor: it usually has its pull-up already, so leave out R1. Its pin order differs between sellers, so read the labels.
- Measure the pack voltage at the 5V pin: it should be under 5 V.
- The SuperMini pinout comes from an imported community part: compare it with the silkscreen of your board.

## Connections (breadboard view)

| Net | From | To | Wire |
|---|---|---|---|
| GND | BAT1 (3xAAA).- (negative side) | DHT1.GND (ground connection) | black |
| GND | BAT1 (3xAAA).- (negative side) | R3.Pin 1 | black |
| GND | BAT1 (3xAAA).- (negative side) | U1.Pin 15 | black |
| Net 1 | BAT1 (3xAAA).+ (positive side) | SW1.P | red |
| Net 2 | DHT1.Vcc (3.3 V - 5.5V DC) | R1.Pin 0 | red |
| Net 2 | DHT1.Vcc (3.3 V - 5.5V DC) | U1.Pin 14 | red |
| Net 3 | DHT1.Data (it goes directly connect to the digital signal and also it connects by a 1k ohm resistor with Vcc, It's something like this:  Data-signal -> Digital Signal                     -> 1K ohm -> Vcc) | R1.Pin 1 | orange |
| Net 3 | DHT1.Data (it goes directly connect to the digital signal and also it connects by a 1k ohm resistor with Vcc, It's something like this:  Data-signal -> Digital Signal                     -> 1K ohm -> Vcc) | U1.Pin 13 | orange |
| Net 4 | R2.Pin 0 | SW1.O | red |
| Net 4 | R2.Pin 0 | U1.Pin 16 | red |
| Net 5 | R2.Pin 1 | R3.Pin 0 | orange |
| Net 5 | R2.Pin 1 | U1.Pin 9 | orange |

Layout: 12 wires, 433 mm of wire, 3 crossings.

## Pins in use

**U1**

- Pin 13, net Net 3 → DHT1.Data (it goes directly connect to the digital signal and also it connects by a 1k ohm resistor with Vcc, It's something like this:

Data-signal -> Digital Signal

                   -> 1K ohm -> Vcc), R1.Pin 1
- Pin 14, net Net 2 → DHT1.Vcc (3.3 V - 5.5V DC), R1.Pin 0
- Pin 15, net GND → BAT1 (3xAAA).- (negative side), DHT1.GND (ground connection), R3.Pin 1
- Pin 16, net Net 4 → R2.Pin 0, SW1.O
- Pin 9, net Net 5 → R2.Pin 1, R3.Pin 0

**DHT1**

- Vcc (3.3 V - 5.5V DC), net Net 2 → R1.Pin 0, U1.Pin 14
- Data (it goes directly connect to the digital signal and also it connects by a 1k ohm resistor with Vcc, It's something like this:

Data-signal -> Digital Signal

                   -> 1K ohm -> Vcc), net Net 3 → R1.Pin 1, U1.Pin 13
- GND (ground connection), net GND → BAT1 (3xAAA).- (negative side), R3.Pin 1, U1.Pin 15

**BAT1 (3xAAA)**

- - (negative side), net GND → DHT1.GND (ground connection), R3.Pin 1, U1.Pin 15
- + (positive side), net Net 1 → SW1.P

**SW1**

- O, net Net 4 → R2.Pin 0, U1.Pin 16
- P, net Net 1 → BAT1 (3xAAA).+ (positive side)

**R1**

- Pin 0, net Net 2 → DHT1.Vcc (3.3 V - 5.5V DC), U1.Pin 14
- Pin 1, net Net 3 → DHT1.Data (it goes directly connect to the digital signal and also it connects by a 1k ohm resistor with Vcc, It's something like this:

Data-signal -> Digital Signal

                   -> 1K ohm -> Vcc), U1.Pin 13

**R2**

- Pin 0, net Net 4 → SW1.O, U1.Pin 16
- Pin 1, net Net 5 → R3.Pin 0, U1.Pin 9

**R3**

- Pin 0, net Net 5 → R2.Pin 1, U1.Pin 9
- Pin 1, net GND → BAT1 (3xAAA).- (negative side), DHT1.GND (ground connection), U1.Pin 15

## Parts

| Qty | Part | Value | Package | Titles |
|---|---|---|---|---|
| 1 | 220 Ω Resistor | 10 kΩ |  | R1 |
| 2 | 220 Ω Resistor | 100 kΩ |  | R2, R3 |
| 1 | 4 x AAA Battery Mount |  |  | BAT1 (3xAAA) |
| 1 | Esp32-c3 super mini |  |  | U1 |
| 1 | Humidity and Temperature Sensor DHT11 |  |  | DHT1 |
| 1 | SPST Switch |  |  | SW1 |
