# Testplan: SCATT Basic USB-Captures (physischer PC)

Ziel: Auf einem **normalen Windows-PC mit USB** Mitschnitte erzeugen, die in der VM / im Repo weiter ausgewertet werden können. Die Cursor-Session läuft in einer VM — Captures dort sind unpraktisch.

Bezug: SIDS Basic-Pfad (`sids/`), bestehende Notiz/Capture `sids/scatt.pcapng`. Offen: Preview-Pixel, Schussempfindlichkeit/Mikrofon, Gain/Shutter, 50/60 Hz, ggf. unbekannte Record-Felder.

---

## 0. Gerät und PC

| Item | Vorgabe |
|---|---|
| Sensor | **SCATT Basic** (MX-T02V2), USB |
| PC | Windows 10/11, **nativer USB** (kein VM-Passthrough nötig für den Capture-Rechner) |
| Software | **Scatt Basic 20.05.31** — [Setup](https://www.scatt.ru/files/scattbasic-20.05.31-setup-2020-09-19_16-16.exe) |
| Treiber | SCATT WinUSB „Drivers for SCATT Trainers“ |
| Diagnose | USBDIAG (SCATT Downloads) |
| Capture | Wireshark + **USBPcap** (als Admin) |
| Parallel | **SIDS / `sids.exe` / Stand-APK zu** — Basic öffnet den Sensor exklusiv |

Ordner auf dem Capture-PC, z. B. `D:\scatt-captures\YYYY-MM-DD\` — alles später nach `sids/testdata/basic/captures/` kopieren.

---

## 1. Einmalig vorbereiten

1. Scatt Basic + Treiber + USBDIAG installieren.
2. Wireshark + USBPcap installieren; Rechner neu starten falls USBPcap das verlangt.
3. Sensor anstecken. In **Geräte-Manager**: WinUSB-Gerät, kein gelbes Ausrufezeichen.
4. **USBDIAG** öffnen ([usbdiag.exe](https://www.scatt.ru/files/usbdiag.exe)) und notieren (Screenshot **ganzes Fenster** + Text):
   - Anzeigezeile „Hardware version %d, firmware version %d“
   - Modelltext (intern z. B. **MX-T02V2** / „SCATT BASIC sensor“ — nicht nur Bus-String)
   - Seriennummer
   - VID / PID falls sichtbar (erwartet `1224` / `1F01`)
   - Ob „Device locked“ / Unlock-Key erscheint
   - Alles unter Log/Monitor, falls Shock/Signal/LED-Werte auftauchen
5. Datei speichern: `00-usbdiag.txt` bzw. `00-usbdiag.png`.

USBDIAG kennt intern u. a. MX-T01/T02/T02V1–V3 (±`-B`, `MX-A*` Archery), MX-02*, Wireless WS-*, Trigger/Pulse/Target — und APIs wie `GetShockDetectionMode` / `ShockValue` (Schussweg), nicht „Accelerometer“.

---

## 2. Capture-Technik (jedes Szenario gleich)

1. **Scatt Basic und SIDS schließen.**
2. Wireshark als Admin → Capture-Interface **USBPcap** (den Bus wählen, an dem der Sensor hängt; zur Not kurz ab-/anstecken und in der Geräteliste sehen).
3. Optionaler Display-Filter nach dem Start: `usb.idVendor == 0x1224` (manchmal erst nach Reload zuverlässig).
4. Capture starten.
5. Szenario aus §3 durchspielen (kein Parallel-Capture von zwei Tools am Sensor).
6. Capture stoppen, speichern als `NN-kurzname.pcapng`.
7. Sofort daneben `NN-kurzname-notes.txt` mit Uhrzeit, was du getan hast, Empfindlichkeit/Hz-Werte.

**Tipp:** Lieber mehrere kurze Captures (30–90 s) als ein 20-Minuten-File.

---

## 3. Szenarien (Priorität)

### P0 — Pflicht (ohne die geht wenig weiter)

#### A — Kaltstart + Kalibrierungsschuss

- Capture an, dann Scatt Basic starten.
- Disziplin wählen (z. B. LG 10 m), Hardware verbinden.
- Kalibrierung: 1–3 Schüsse auf Scheibenmitte, dann weiter.
- Speichern: `01-coldstart-calib.pcapng`
- Notes: Disziplin, Distanz, Anzahl Kalibrierschüsse.

#### B — Vorschau / Preview (Kamera)

- Nach Kalibrierung **Preview** einschalten (Bild vom Sensor-FOV).
- 10–15 s auf die Scheibe halten, dann Waffe wegbewegen (Preview-Hinweis in der App).
- Speichern: `02-preview.pcapng`
- Notes: Ob Gain/Shutter/Preview-Regler sichtbar und welche Stellung.

#### C — Wertungsschuss (trocken oder scharf)

- Match/Übung starten, 3–5 Schüsse mit klarer Pause dazwischen.
- Speichern: `03-match-shots.pcapng`
- Notes: Trocken/scharf, ungefähre Schusszeiten.

#### D — Empfindlichkeit / Trigger

- In der Kalibrierung oder Settings: **Shot sensitivity** einmal auf **Min**, Capture kurz (2 Schüsse), stoppen.
- Neues Capture: Sensitivity auf **Max** (oder Ultra, falls vorhanden), 2 Schüsse.
- Speichern: `04a-sens-min.pcapng`, `04b-sens-max.pcapng`
- Notes: exakte UI-Bezeichnungen und Werte.

### P1 — Stark erwünscht

#### E — Netzfrequenz 50 vs 60 Hz

- Settings: Power supply frequency **50 Hz**, kurzes Preview+1 Schuss → `05a-hz50.pcapng`
- Dann **60 Hz**, dasselbe → `05b-hz60.pcapng`
- Notes: Auto-Detect-Meldung falls angezeigt.

#### F — Nur Verbinden ohne Schuss

- Capture an → Basic starten → Sensor erkannt → 10 s warten → Basic beenden.
- Speichern: `06-connect-idle.pcapng`  
  (saubere Arm-Sequenz / A6 ohne Bahn)

#### G — USBDIAG parallel lesen (ohne Capture)

- Kein längerer USBPcap nötig: nochmals Firmware-/HW-Stand nach einem Firmware-Hinweis der App notieren → `07-usbdiag-after.txt`

### P2 — Optional

#### H — Fremdgeräusche / Fehltrigger

- Sensitivity hoch, absichtlich Klopfen neben der Waffe ohne Abzug → `08-false-trigger.pcapng`

#### I — SIDS-Referenz (nur wenn Capture-PC SIDS bauen kann)

- Basic **zu**, `sids.exe -out 127.0.0.1:5000 -range 1 -sensor basic`, 1 Kalibrierung + 1 Schuss.
- Parallel USBPcap → `09-sids-own.pcapng`  
  (Vergleich Host-Verhalten SIDS vs Scatt Basic; nicht für „neues“ Protokoll nötig)

---

## 4. Was du **nicht** tun sollst

- Kein `OUT 0xFF` / Bus-Reset experimentell aus anderen Tools.
- Scatt Basic und SIDS nicht gleichzeitig am Sensor.
- Captures nicht in der VM erzwingen (USB-Passthrough ist fehleranfällig und Zeitfresser).
- Keine Riesen-Captures mit unbeteiligtem USB-Traffic (andere Sticks abziehen).

---

## 5. Checkliste „Capture ist brauchbar“

Pro `NN-*.pcapng` sollte gelten:

- [ ] Datei öffnet in Wireshark ohne Fehler
- [ ] Es gibt Transfers mit Vendor `0x1224` / Product `0x1F01`
- [ ] Control-Transfers (Vendor OUT/IN) und Bulk IN (`0x81`) sind sichtbar
- [ ] Notes-Datei beschreibt das Szenario
- [ ] Bei A/C: erkennbar Phasen Kalibrierung vs. Schuss (Zeitlinie in Notes reicht)
- [ ] Bei B: mehr Traffic / andere Paketlängen als bei reinem Zielweg (Preview)
- [ ] Bei D: zwei getrennte Files mit dokumentiertem Sens-Unterschied

Zusätzlich einmalig:

- [ ] `00-usbdiag` mit PID `1F01` und Firmware-Version

---

## 6. Ablage im Repo (nach dem Capture-Abend)

Auf dem Capture-PC packen, z. B. ZIP, dann in die VM / den Arbeitsbaum:

```text
sids/testdata/basic/captures/
  00-usbdiag.txt
  00-usbdiag.png          (optional)
  01-coldstart-calib.pcapng
  01-coldstart-calib-notes.txt
  02-preview.pcapng
  ...
  README.txt              (PC-Name, Windows-Version, Scatt-Basic-Build, Datum)
```

Große `.pcapng` sind oft git-ignored (`*.pcapng`) — dann ZIP/Nextcloud und nur die Notes + USBDIAG committen, Captures separat legen.

---

## 7. Was wir in der VM danach auswerten

| Capture | Frage |
|---|---|
| A, C, F | Arm-Sequenz, A6, Subtyp 2/5, Byte 12, Aim-Floats — Abgleich mit `sids/` |
| B | 38-Byte-Pixelstücke, Befehle `0x82` / `0x8B` / `0x9D`, Gain/Shutter-Control |
| D | Welche OUT-Werte ändern sich mit Sensitivity / Mikrofon-Schwelle |
| E | Ob 50/60 Hz als Register-OUT sichtbar wird |
| USBDIAG | `expertPIDs` bleibt leer für Basic; HW-Rev ↔ `pid1f01hw000N` |

---

## 8. Minimalpaket (wenn wenig Zeit)

Wenn nur 15 Minuten am Stand möglich sind:

1. USBDIAG-Screenshot  
2. `01-coldstart-calib.pcapng`  
3. `02-preview.pcapng`  
4. `03-match-shots.pcapng`  
5. `04a` + `04b` Sensitivity  

Damit sind Zielweg, Preview und Trigger-Pfad abgedeckt.

---

## 9. Kurzprotokoll (zum Ausdrucken)

```text
Datum: ________  PC: ________  Scatt Basic: 20.05.31
Sensor PID: 1F01   HW: ________   FW: ________

[ ] 00 USBDIAG
[ ] 01 Kaltstart+Kalibrierung
[ ] 02 Preview
[ ] 03 Match-Schüsse
[ ] 04a Sens min   [ ] 04b Sens max
[ ] 05a 50 Hz      [ ] 05b 60 Hz     (optional)
[ ] 06 Connect-idle (optional)

ZIP-Name: __________________  wohin kopiert: __________________
```
