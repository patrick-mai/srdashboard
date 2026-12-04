# SCATT MX-02 / MX-W2 — Capture-Notiz für SIDS

Öffentlich. Stand: 30. November 2026. Ziel ist Live-Zielweg in SIDS (UDP `Event`/`Trace`), **keine** Expert-Wertung und **keine** Basic-Befehlsliste.

## Nomenklatur

| Name | Bedeutung |
|---|---|
| **SCATT Basic** | Kleiner USB-Sensor, PID `1F01`, Retail/USBDIAG: **MX-T02V2** („SCATT BASIC sensor“), bereits in SIDS |
| **SCATT MX-02** | Großer kabelgebundener Expert-Sensor |
| **SCATT MX-W2** | Expert-Sensor mit USB und Wi‑Fi (Firmware-Ressourcen unter PID `2017`) |
| **USB MX sensor** | Nur USB-Produktstring / Bus-Kennung — **kein** Modellname |

Identifikation immer über **VID/PID** (und Firmware), nie über den Produktstring.

## Firmware in Scatt Expert 20.05.31

Aus `scattexpert.exe` (gemeinsame App-Familie mit Basic-Software):

| Ressource | Bedeutung |
|---|---|
| `pid1f01hw0002…0005.scattusbfw` | Basic (PID `1F01`), Hardware-Revs 2–5 |
| `pid2017hw0001/0003.wifi` / `.stub` / `.scattfirmware` | MX-W2-Familie (PID `2017`) |
| `MX02_*_FIRMWARE` / `MX02V2_FIRMWARE` | MX-02 USB-Images |

- MCU der USB-Images: **MSP430F5528** (TI); Catalog-Feld `0x1598` (= 5528).
- Container-Magic: `SCATT USB firmware file` bzw. `SCATT firmware4 file` (CRC + Länge).
- WinUSB-Interface-GUID `{6DD29847-8B42-4AB4-AB06-4B9BF751334C}` kommt auch an **MX02V2**-Firmware vor — dieselbe GUID wie Basic; SIDS `listScattUSB` kann Expert-USB damit grundsätzlich sehen, sobald die PID bekannt ist.
- Image-Layout: kurzer Klartext-Kopf (~`0x40` Byte, u. a. Flash-Basis `0x4400`, WDT-Passwort `0x5A00`, gemeinsame 16-Byte-Konstante @`0x30`), danach **Payload mit Entropy ≈ 8,0** (verschlüsselt/komprimiert). A6-Keys, USB-Stringdeskriptoren und Aim-Records sind im Klartext **nicht** lesbar.
- Expert hat **keinen** Live-Trainingsmodus für Basic; Basic-Firmware liegt in der EXE wegen gemeinsamer Codebasis/Update-Pfade.
- **Scatt Basic 20.05.31:** dieselben `pid1f01*.scattusbfw`-Images (bitidentisch zu Expert, z. B. SHA `06dfc0e69ceb…`). Payload weiter verschlüsselt; in der Basic-EXE keine AES-S-Box / kein Firmware-Decrypt-Schlüssel, nur `QCryptographicHash` (Integrität).
- **Sensorik laut Basic-Host (nicht aus der Firmware entzifferbar):** optische Kamera mit Preview-**Gain/Shutter** (`ExposureController`); Schuss über **Mikrofon-/Empfindlichkeits**-Pfad (`microphoneThreshold`, Shot/Min/Max sensitivity, `ultraSensitiveTriggerMode`); Netzfrequenz **50/60 Hz** gegen Lichtflackern. Kein Accel/Gyro/IMU in den Host-Strings. Roh-Preview im USB-Strom: kurze Pixelstücke (siehe ältere Basic-USB-Notiz), kein JPEG.

## Referenzsoftware

- Scatt Expert **20.05.31**: https://www.scatt.ru/files/scattexpert-20.05.31-setup-2020-09-19_16-16.exe
- WinUSB-Treiber: SCATT „Drivers for SCATT Trainers“ (Basic, MX-02, MX-W2)
- USBDIAG von SCATT: VID, PID, Hardware-/Firmware-Version notieren
- SIDS und Scatt Expert sind **exklusiv** am Sensor (ein Client)

## Capture-Checkliste

SIDS schließen. Expert starten. USBPcap/Wireshark mitlaufen lassen.

### MX-02 (USB)

1. Sensor anstecken, in USBDIAG **VID/PID** und Interface-GUID festhalten.
2. In `sids/model.go` → `expertPIDs` eintragen: `0x…. : ModelMX02`.
3. Expert: Kalibrierung → Preview → mindestens ein Schuss.
4. Capture speichern als `sids/testdata/expert/mx02-usb-….pcapng` bzw. Bulk-Blobs `mx02-usb-….bin`.
5. Record-Länge, Aim-Offsets (mm oder Rohpixel), Optikzentrum, Schussmarker dokumentieren.

### MX-W2 USB

Dasselbe wie MX-02, LED gelb. Eigene PID falls abweichend → `ModelMXW2`. Dateien `mxw2-usb-*`.

### MX-W2 Wi‑Fi

1. Direct-AP `SCATT_XXXXXXXX` oder Station im Clubnetz.
2. Diagnostics in Expert: Sensor-IP, Kanal, offene Ports.
3. Gleiche Übungssequenz; Datagramme als `mxw2-wifi-….bin`.
4. Discovery (Broadcast/mDNS) und Framing notieren.

### WinUSB-GUID

Basic und (laut eingebetteter MX02V2-Firmware) MX-02 nutzen `{6DD29847-8B42-4AB4-AB06-4B9BF751334C}`. PID trotzdem in `expertPIDs` eintragen; Basic-Befehlsliste nicht gegen Expert-PIDs fahren.

## Code-Anbindung (nach Captures)

1. `parseExpertUSBStream` / `parseExpertWiFiDatagram` in `sids/expert_proto.go` mit Fixture-Tests füllen.
2. `openExpertUSB` / `openExpertWiFi` in `sids/expert_windows.go` echten Reader starten (nicht Basic-Kette).
3. Android `ExpertSession` spiegeln; Trace-JSON unverändert.

## Verbote

- Kein `OUT 0xFF` (Bus-Reset) und keine Basic-A6-Kette auf Expert-PIDs.
- TOS von SCATT beachten; Captures nur am eigenen Sensor.
