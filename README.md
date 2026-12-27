# SRDashboard

Live Masterdisplay for **DISAG OpticScore** and **Meyton Shootmaster**. It shows every stand on a large screen (or one stand on a tablet), plots shots on the target, and can switch from the classic range view into game plugins. OpticScore sends JSON Live straight to the dashboard. A Meyton range runs `meyton-poll` once; that process reads SSMDB2 and sends the same UDP. An experimental **Zielweg** can be sent by **SIDS** (Scatt in der Scheibe).

**Stack:** Go HTTP/WebSocket server + vanilla JS frontend. **License:** [AGPL-3.0](LICENSE). **Release:** [v0.7](CHANGELOG.md).

Comments at the [meisterschuetzen.org](https://meisterschuetzen.org) forum or here.

---

## Classic Range

The default plugin is **Classic Range View** — a competition display for air rifle, air pistol and 50 m smallbore.

![Classic Range master display with six stands](./screenshots/classic-range-master.png)

Each lane shows:

- ISSF-style **target** with live pellet holes (last shot highlighted)
- Shooter name, discipline and stand number
- **Current shot** value (large chip in the header)
- Footer stats: Wert, **Teiler** (and best Teiler), Summe (integer + decimal), **Prognose** for the remaining programme, Schuss number
- **Serien** columns — click a series to put those shots back on the scheibe
- **Last-10** bar chart under the target
- Idle stands can be hidden so active lanes get more space
- Mixed disciplines per range (LG / LP / KK faces from OpticScore). Tap the discipline label to override **Automatisch / LG / LG Auflage / LP / LP Auflage / KK** if the lane programme is wrong — Scheibe and integer vs decimal follow that choice until the shooter or programme changes

The same view on a stand tablet (`/1`, `/2`, …):

![Classic Range shooter tablet](./screenshots/classic-range-shooter.png)

**Classic Range Condensed** especially for Daniel, who has ears like a bat but the eyes of a mole, is the same live Masterdisplay without the last-10 chart or the full stats table — header, target, last shot, Teiler, **HR** (Hochrechnung), Summe and Serien only. Chips show LG40 / LPA30 / KK60 from the OpticScore programme. Switch to it from **Menü**.

On Condensed, a **Wettkampf** tile sits to the right of the lanes (Bahnwahl checkbox **Wettkampf**): team Summe, Prognose and `n/Soll`. Teams come from the UDP team or club; the gear on the tile assigns people. Probe does not count. A new board process starts with an empty tile.

![Classic Range Condensed Masterdisplay with six stands](./screenshots/classic-range-condensed.png)

**Analyse** replays frozen session results one at a time in the Classic Range view. A new shooter on that Bahn does not overwrite the stored start. Switch to it from **Menü**.

Open **Einstellungen** (`/config`) to toggle footer fields, pellet outline width, lane count and **target faces per discipline** (LG / LP / KK).

The side **Menü** also sets **Farbsättigung** and pellet fill: rainbow (default) or one hue from light to deep, plus **Compact** for the Masterdisplay without the target disc.

![Classic Range with side menu open](./screenshots/classic-range-menu.png)

---



## Ring Reader QR

Every stand with shots has a **QR** button in the lane header. It encodes the current result for [Ring Reader](https://ringreader.app) (`https://ringreader.app/import/qr#…`).

![Ring Reader result QR dialog](./screenshots/classic-range-qr-dialog.png)

1. Finish (or pause) the series on OpticScore.
2. Tap **QR** on that stand.
3. Scan the code with a phone — Ring Reader imports warmup and competition shots (series split every 10, same as the Wertung). The shooter's name is in the payload for the PDF title. A series that can still grow (the open scoring series, or the last sighting block while sighting is still running) is sent without a series id, so a later scan of the finished series still imports.

The dialog can also show the JSON payload (debug / copy). PNG and metadata are available at `/api/qr.png?range=N&fmt=rr` if you need the code outside the UI.

The Masterdisplay overlay looks like this when a QR is open:

![Ring Reader QR on the master display](./screenshots/classic-range-qr.png)

---



## Game plugins

Switch the active plugin from the master **Menü**. Shared games use one Masterdisplay layout plus per-stand tablets. After Einschießen, **Start** (or auto-start when every stand is ready). Tap **Regeln** on the master display for the full rulebook of the active game.

Several games also score a **hole-in-hole**: at least 50 % overlap with that lane’s last scoring shot, and a raw value above 8.5. Mixed-ability fields are balanced with personal par, calibration, or handicap — never by asking anyone to aim off centre.

### Autorennen

All lanes race the same circuit. Each Wertungsschuss is a push — higher rings mean more pace, and a run of 9s and 10s can add a short extra burst. Skip a lap and you stand still; skip two and you retire.

Every ten shots there is a 5-second box window: the stop-shot’s value and reaction gain or lose places, and a zero in the box costs a place. Marked DRS stretches make overtaking easier, especially from further back. Random field events (puncture, oil) send a car to the pits. A hole-in-hole gives a small bonus push. First across the line wins.

![Autorennen on Hafenpark](./screenshots/autorennen.jpg)

### Fox on the Run (Fuchsjagd)

Each stand is fox once; the others are the pack. Five calibration shots set an equalizer so mixed fields hunt in the same Revier. The fox opens with two Vorwürfe for a start lead, then hunters and fox shoot in turn — only the stand whose turn it is counts. Hunter shots close the gap, fox shots widen it.

Vorsprung 30: the fox reaches the Bau and escapes. Vorsprung 0: the fox is caught. The evening ranks how often each shooter escaped as fox, and how close the hunts were.

![Fox on the Run hunt](./screenshots/fox-on-the-run.jpg)

### Tannebaum Einzel

Each stand has its own tree in three stages: whole rings 3–10, half rings 6.0–10.0, then tenths 10.5–10.9. A shot always tries the most precise still-open needle on **your** tree that it can still reach (C before B before A) — the shot value, or any lower remaining needle on that stage. Only leftover value your tree no longer needs falls as a **Geschenk** on another stand. Below 3, or with nothing left to hit, is a miss.

First empty tree wins.

![Tannebaum Einzel](./screenshots/tannebaum-einzel.png)

### Tannebaum Team

Same needle rules as Einzel, but two teams share one tree each (odd/even stands by default, configurable). A shot clears the most precise open needle on your team’s tree that it can still reach; only leftover value is a gift onto the other team’s tree.

The team that empties its tree first wins.

![Tannebaum Team](./screenshots/tannebaum-team.png)

### Ludo

One hat per stand, all starting in the Hof. **10.0** (or better) enters onto your start cell — and sends anyone sitting there back to the Hof. **9.0–10.4** move one cell, **10.5+** two. 6 and 7 do nothing.

Landing on an occupied cell sends that hat back; jumping over without landing does not. After one lap come four house cells: there is no exact-count (overshoots are clipped) and no capturing in the house. First to fill the house wins.

![Ludo](./screenshots/ludo.png)

### Barrikade

Everyone runs the same track to the Burg (cell 25). Move rules match Ludo: **9+** one cell, **10.5+** two, below 9 stay put. Walls sit on fixed slots; three start on the path. A wall immediately ahead blocks you unless the shot is at least **10.0**, which lifts it, drops it on the next free slot behind you, and then still moves you.

First to the Burg wins.

![Barrikade](./screenshots/barrikade.png)

### Zehner-Bingo

Every stand plays the same 5×5 card of tenths from 8.5 to 10.9, shuffled at match start. A shot marks the highest still-open cell it can reach (the value must be at least the cell). Below 8.5 marks nothing. A 9.2 can take an open 9.0 but not a 9.5; a 10.9 can take any remaining cell and takes the highest.

First full line (row, column, or diagonal) wins. Optional full-card mode requires all 25 cells.

![Zehner-Bingo](./screenshots/zehner-bingo.png)

On `/compact` the cards keep the leftover space; the target disc is omitted.

![Zehner-Bingo compact Masterdisplay](./screenshots/zehner-bingo-compact.png)

### Tauziehen

Two teams (odd vs even stands) pull one rope. Five calibration shots set each shooter’s personal par. When a round is complete, shots above par pull toward your side by the difference; shots below slip the rope back. A hole-in-hole adds extra pull and never hurts. Uneven team sizes are averaged so a larger team does not win by headcount.

Reach the rope mark, or after the last round the side the rope sits on wins.

### Kettenreaktion

A fixed shot programme, free-fire. Base points are the (handicap-adjusted) ring value. A shot above 8.5 starts a chain; each following hole-in-hole lengthens it and multiplies the next shot. Any other shot breaks the chain, unless that lane still has a chain protection left.

Highest total wins; longest chain is the tiebreak.

### Biathlon

Five calibration shots set a personal hit threshold. Then four stages of five targets. A shot at or above your threshold clears the next open disc; a miss adds penalty seconds. A hole-in-hole clears the target and shaves time. The clock includes real time between shots, so waiting on the firing point costs you.

Lowest total time (elapsed plus penalties) wins.

### Schrumpfender Kreis

Calibration sets each lane’s starting value floor. Every round the required value climbs. Meet it and you stay; miss it and you lose a life, and you are out at zero. A hole-in-hole can restore a life (up to the cap).

Last lane standing wins. If several survive the last round, the highest total value decides.

### Kronen-Duell

The first scoring shot takes the crown. The bar to beat is the holder’s last effective value, decaying with every shot in the field down to a floor. Beat the bar to steal the crown, or steal it instantly with a hole-in-hole. Hold time accrues while you wear it.

Most crown time when the match clock runs out wins.

### Bank oder Risiko

Five calibration shots set a personal floor. Each shot adds its value to an unbanked pot. Bank from the stand tablet to lock the pot into your score; a shot below your floor wipes the pot. A hole-in-hole multiplies the pot. Whatever is still unbanked at the end of the programme is lost.

Highest banked total wins.

### KO-Pokal

A short qualifying round seeds a knockout bracket. Duels then play one at a time on the Masterdisplay screen: both shoot once per point, higher effective value takes it, a hole-in-hole takes it outright, a tie replays. First to the configured point total advances. Non-power-of-two fields get byes; an optional third-place match follows.

The bracket champion wins.

### Schießgolf

Nine holes, all lanes on the same hole at once. Each shot is a stroke: the ring value (above a floor) is how far the ball travels toward the pin. Once you are at the pin, holing out needs **10.5+** or a hole-in-hole.

Lowest net (gross strokes minus handicap strokes) wins.

### Turmbau

A fixed shot programme. Each shot stacks a block; a value above 8.5 stacks two, a hole-in-hole stacks three and reduces lean. Lean grows with that shot’s own Teiler (distance from centre). Exceed the tip tolerance and the tower collapses — that lane’s height freezes there.

Tallest tower wins, standing or at the moment it fell.

### Ansage-Duell

Before each round, pick a contract from the stand tablet. Contracts are relative to your own par (for example average at least par + 0.5, or land a hole-in-hole). Deliver it and you take the bid points; fail and you lose a fraction of that reward.

Highest points after all rounds wins.

### Darts

One lane throws at a time, three darts a visit, then the next lane. 301, 501 or 701, Cricket, or Around the Clock. Double-in and double-out are switches. A bust voids the whole visit and puts the score back to the start of that visit. The order follows the lanes, or it opens on a chosen beginner lane.

The board is read from the pellet coordinates. **Nur Fun-Scheibe** is off by default, so a lane that does not send `fun_dart` still scores. Turn it on and only a `fun` or `fun_dart` disc counts. **Scheibe einmessen** plus one shot on the outer double wire scales every ring from the bull.

---



## Session recovery

If the dashboard was restarted mid-match, **Einstellungen → Wiederherstellung** replays shots from the console log (`log/<start-time>.txt`) or pasted OpticScore JSON. Shots go through the same UDP checks as live fire; the active game scores them again. Random field events (for example a puncture in Autorennen) are not in the log and will not repeat.

![Einstellungen Wiederherstellung](./screenshots/config-recovery.png)

---



## Windows installation

You need a Windows PC on the same network as OpticScore (range PC or a dedicated display PC).

In an elevated PowerShell, one command installs release **v0.7** to `C:\SRDashboard`, allows TCP **8080** and UDP **5000**, and starts the display at boot.

```powershell
irm https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.7/install.sh | iex
```

Shootmaster, when this PC should be the one poller. `meyton-poll.exe` is in the same release:

```powershell
$env:SRD_MEYTON = '1'
$env:MEYTON_PASSWORD = 'from the Shootmaster setup'
irm https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.7/install.sh | iex
```

Running the command again replaces the program and `plugins\` and leaves `config.xml`, `runtime.xml`, `wettkampf.xml`, `log\` and `plugins\*\config.xml` in place. The steps below are the same install by hand.

1. Copy the Windows package so these stay **in the same folder**:
  - `srdashboard.exe`
  - `config.xml`
  - `plugins\` (one folder per plugin, not zip files). The RWK form is `plugins\classic-range-condensed\Ohne Kopf.pdf`, without the Soest-Lippstadt letterhead or club list.
   A pre-built tree lives at `[dist/windows-amd64/](dist/windows-amd64/)` in this repo. You can copy that folder to e.g. `C:\SRDashboard`.
2. Double-click `srdashboard.exe`.
  If Windows Firewall asks, allow it on the **private** range network.
3. Open a browser on the display PC: **[http://localhost:8080](http://localhost:8080)**
4. In **DISAG OpticScore**, enable **JSON Live** and send it to this PC on UDP port **5000** (the default in `config.xml`). As soon as a stand fires, the matching panel fills. A Meyton range uses [meyton-poll](#meyton-shootmaster) on that same port instead.
5. Tablets / extra screens on the LAN:
  - Masterdisplay: `http://<pc-ip>:8080`
  - Compact Masterdisplay (no target disc): `http://<pc-ip>:8080/compact`
  - Stand 1: `http://<pc-ip>:8080/1` (same for `/2`, `/3`, …)
  - Settings: `http://<pc-ip>:8080/config`

Optional: listen on another HTTP port with an environment variable, then start the exe from that same prompt:

```bat
set PORT=9090
srdashboard.exe
```

Pass a custom config path as the first argument: `srdashboard.exe D:\range\config.xml`.

### Admin vs public HTTP ports


| Port                         | Config                                        | Role                                                                                                                            |
| ---------------------------- | --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| **Admin** (default **8080**) | `display/adminPort` (or `PORT` env)           | Full control: master, stands, `/config`, plugin switch, live reset. On the controlled range LAN an empty `controlToken` is fine. |
| **Public** (optional)        | `display/publicPort` — `0` = off, e.g. `8081` | Read-only **master + stands**. No `/config`, no mutations. Safe to put behind a reverse proxy / publish elsewhere.              |


Example — enable the public view port in `config.xml`:

```xml
<display>
  <adminPort>8080</adminPort>
  <publicPort>8081</publicPort>
  …
</display>
```

Then publish **only** `:8081` (rate limits / TLS at the reverse proxy). Keep `:8080` and UDP on the private range network.

On a network that is not only the range LAN **and** you only use the admin port, set `display/controlToken` in `config.xml` (or in Einstellungen) so random visitors cannot change plugins or reset scores.

---



## Linux installation (Raspberry Pi)

Use **64-bit** Raspberry Pi OS (Bookworm or Trixie) on a **Pi 4 or 5**. The binary is `linux-arm64`. A Pi 3B+ should run the same archive, and is not a recommended machine for the Master Display (see below). The Pi and the OpticScore PC must be on the same network; Ethernet is the steadier path for the shot packets.

The Pi can be only the server (Raspberry Pi OS Lite, browsers on other screens) or the server and the Master Display (desktop image, HDMI into the TV). On a Pi 4 or 5, 2 GB is enough for the server. Use 4 GB when Chromium runs on the same Pi.

A normal x86-64 Linux PC uses the same steps with [`dist/linux-amd64/`](dist/linux-amd64/) (`uname -m` prints `x86_64`).

### Install with one command

On the Pi or the Linux PC:

```bash
curl -fsSL https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.7/install.sh | sudo bash
```

The script reads `uname -m` and installs `dist/linux-arm64` or `dist/linux-amd64` from release **v0.7**, then does the steps below: `/opt/srdashboard`, the `srdashboard` user, and the systemd service. `armv7l` stops, because that is the 32-bit image.

HDMI kiosk, when the desktop image is the Master Display:

```bash
curl -fsSL https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.7/install.sh | sudo bash -s -- --kiosk
```

Shootmaster, when this machine should be the one poller. `meyton-poll` is in the same release:

```bash
curl -fsSL https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.7/install.sh | sudo bash -s -- --meyton --meyton-host 192.168.10.200 --meyton-password 'from the Shootmaster setup'
```

Running it again replaces the binary and `plugins/` and leaves `config.xml`, `runtime.xml`, `wettkampf.xml`, `log/` and `plugins/*/config.xml` in place. The manual steps below are what the script does.

### Raspberry Pi 3B+

A Pi 3B+ is not recommended. It should still run this same `linux-arm64` archive, with the same paths, user and systemd unit as below. Install the **64-bit** image so `uname -m` prints `aarch64`. The 32-bit image reports `armv7l` and will not run the binary. A Pi 3B is the same case.

If one is already in use, run it as the server only (Raspberry Pi OS Lite) and open the Master Display on another screen. 1 GB is enough for that, and the Ethernet covers OpticScore plus a few browsers. The kiosk on the 3B+ itself shares that 1 GB between Chromium and a 1920×1080 Master Display, so the page swaps and stays slow.

1. On the Pi, confirm the architecture:

```bash
uname -m
```

`aarch64` is the machine this package runs on. `armv7l` means the 32-bit image — write the 64-bit image and boot that.

2. Install the release archive `srdashboard-linux-arm64.tar.gz`. It is the [`dist/linux-arm64/`](dist/linux-arm64/) tree with one top-level directory `linux-arm64/`, and these stay **in the same folder**:
  - `srdashboard`
  - `config.xml`
  - `plugins/` (one folder per plugin, not zip files). The RWK form is `plugins/classic-range-condensed/Ohne Kopf.pdf`, without the Soest-Lippstadt letterhead or club list.

Pack it from this repo:

```bash
tar -C dist -czf srdashboard-linux-arm64.tar.gz linux-arm64
```

On the Pi:

```bash
sudo mkdir -p /opt/srdashboard
sudo tar -xzf srdashboard-linux-arm64.tar.gz -C /opt/srdashboard --strip-components=1
sudo adduser --system --group --home /opt/srdashboard --no-create-home srdashboard
sudo chown -R srdashboard:srdashboard /opt/srdashboard
sudo chmod +x /opt/srdashboard/srdashboard
```

Copying the folder over USB or `scp` is the same install. The binary still needs `chmod +x` after a copy from Windows.

3. Try it once in the foreground, then stop it with Ctrl-C before enabling the service:

```bash
cd /opt/srdashboard
sudo -u srdashboard ./srdashboard
```

Open a browser on the Pi: **[http://localhost:8080](http://localhost:8080)**. From another machine use `http://<pi-ip>:8080`. `hostname -I` prints the Pi's address.

4. Start it on boot. The process reads and writes `config.xml`, `runtime.xml`, `wettkampf.xml`, `plugins/*/config.xml` and `log/` from its working directory, so the unit keeps that directory:

```bash
sudo tee /etc/systemd/system/srdashboard.service >/dev/null <<'EOF'
[Unit]
Description=SRDashboard Master Display
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=srdashboard
Group=srdashboard
WorkingDirectory=/opt/srdashboard
ExecStart=/opt/srdashboard/srdashboard
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
sudo systemctl daemon-reload
sudo systemctl enable --now srdashboard
```

`journalctl -u srdashboard -f` follows the service log. Session files for **Einstellungen → Wiederherstellung** are `log/<start-time>.txt` under `/opt/srdashboard`.

Another HTTP port, set in the unit (then `sudo systemctl daemon-reload && sudo systemctl restart srdashboard`):

```ini
Environment=PORT=9090
```

A config path as the first argument. Keep `WorkingDirectory=/opt/srdashboard`, because `log/` is still created there:

```ini
ExecStart=/opt/srdashboard/srdashboard /opt/srdashboard/config.xml
```

5. In **DISAG OpticScore**, enable **JSON Live** and send it to the Pi's address on UDP port **5000** (the default in `config.xml`). As soon as a stand fires, the matching panel fills. A Meyton range uses [meyton-poll](#meyton-shootmaster) on that same port instead.
6. Tablets and extra screens use the same URLs as on Windows: Master Display `http://<pi-ip>:8080`, compact `/compact`, stand `/1`, settings `/config`. Admin and public ports are the same `config.xml` settings as in the Windows section.

Raspberry Pi OS does not filter inbound traffic. If `ufw` is on:

```bash
sudo ufw allow 8080/tcp
sudo ufw allow 5000/udp
```

### Master Display on the Pi

Use this when the Pi's HDMI output is the Master Display. The desktop image needs to boot to the desktop and log in on its own. In `sudo raspi-config`, turn screen blanking off.

Chromium is on the desktop image (`sudo apt install chromium` if the command is missing). As the user who logs in on the TV, add one line to the labwc autostart. Current Raspberry Pi OS merges this file with the system autostart, so the panel stays:

```bash
mkdir -p ~/.config/labwc
printf '%s\n' '/usr/bin/lwrespawn chromium --kiosk --noerrdialogs --disable-infobars --no-first-run http://127.0.0.1:8080 &' >> ~/.config/labwc/autostart
```

Reboot. The service is up before the desktop, and Chromium opens the Master Display full screen. `pgrep -a labwc` shows the compositor this file belongs to. An image that still prints `wayfire` or `Xorg` from `pgrep -a 'wayfire|Xorg'` needs **labwc** under Wayland in `raspi-config`, or just open the browser by hand.

### Update

Stop the service, replace the binary, and refresh `plugins/`. Leave the club's `config.xml`, `runtime.xml`, `wettkampf.xml` and `log/` in place. Plugin settings saved in Einstellungen are `plugins/<id>/config.xml`; the archive does not ship those files, and the copy below leaves them.

```bash
sudo systemctl stop srdashboard
sudo tar -xzf srdashboard-linux-arm64.tar.gz -C /tmp
sudo install -m 0755 /tmp/linux-arm64/srdashboard /opt/srdashboard/srdashboard
sudo cp -a /tmp/linux-arm64/plugins/. /opt/srdashboard/plugins/
sudo chown -R srdashboard:srdashboard /opt/srdashboard
sudo systemctl start srdashboard
```

---



## Meyton (Shootmaster)

`meyton-poll` is the live feed for a Meyton range. It reads the Shootmaster database **SSMDB2** (MySQL, read-only) and sends each new shot as an OpticScore JSON Live datagram. The dashboard only listens on UDP, the same way it listens for OpticScore. Run **one** poller for all displays. A broadcast reaches every display already on port **5000**.

Build it from this repo and keep the binary next to the dashboard, or on the PC that can reach the Shootmaster:

```bash
go build -o meyton-poll.exe ./cmd/meyton-poll
```

On Linux the binary is `meyton-poll` (no `.exe`).

Start it with the MySQL password from the Shootmaster setup (`-password`, or the environment variable `MEYTON_PASSWORD`):

```bat
meyton-poll.exe -host 192.168.10.200 -user meyton -password <from the Shootmaster setup>
```

Defaults: host `192.168.10.200` (the Shootmaster), MySQL port `3306`, database `SSMDB2`, user `meyton`, poll every `300ms`, UDP `255.255.255.255:5000`. The dashboard's `udpPort` in `config.xml` is that same **5000**.

What the Masterdisplay gets:

- The latest card per stand (the highest `ScheibenID`).
- The first start only remembers shots already in the database, so yesterday's cards stay off the screens. From then on each new shot is sent once, in Stellung and shot number.
- Sighting (`Stellung` 0) arrives as warmup. Match shots count.
- Before the first shot, the stand shows the shooter, club, team and discipline.
- The discipline follows the Meyton name (Luftgewehr, Luftpistole, Kleinkaliber). If the name does not say, a `DisziplinID` that starts with 4, 5 or 6 is 50 m and beyond and uses the smallbore face.
- A programme name without the word `Schuss` takes its length from the last three digits of `DisziplinID` (`Luftgewehr` with id `11010040` is `Luftgewehr 40 Schuss`).
- `Ring01` is tenths of a ring (`109` is 10.9). A row that only filled `Ring` uses that whole-ring value. The coordinates stay the measured ones.

The cursor file `meyton-poll.json` (next to the process) records shots already sent. A restart continues from that file. A shot that was already sent stays on the displays; a later edit of that row in SSMDB2 is logged and left as sent.

`-replay` sends the cards that are open now, then continues live. Delete `meyton-poll.json` first when a previous run already marked those shots sent.

Several displays, or one dashboard on another subnet:

```bat
meyton-poll.exe -udp 255.255.255.255:5000,192.168.0.50:5000
```

A poller on the display PC itself can send to `127.0.0.1:5000`. The Shootmaster must accept MySQL from the poller PC (port **3306**). The displays only need UDP **5000**, which the Windows and Linux install sections already open.

---



## SIDS Zielweg (experimental)

**SIDS** is Scatt in der Scheibe. It reads a SCATT optical sensor and sends the **Zielweg** to the dashboard over UDP. The Android **Stand Beta** app does the same from a tablet. The Zielweg is the aim path drawn on the target. It is not a shot and it does not enter the score.

| Model | Status in SIDS |
|---|---|
| **SCATT Basic** | Live USB Zielweg (WinUSB PID `1F01`) |
| **SCATT MX-02** | Recognised; protocol pending (Expert USB captures) |
| **SCATT MX-W2** | Recognised; protocol pending (Expert USB / Wi‑Fi captures) |

The USB product string on some firmwares reads “USB MX sensor”. That label is the **bus id**, not the model name — always use Basic / MX-02 / MX-W2.

This is experimental. SCATT Basic (or Scatt Expert for MX-02 / MX-W2) keeps the device to itself, so close the official app while SIDS is running. Only one client per sensor.

On Windows the program is [`dist/windows-amd64/sids.exe`](dist/windows-amd64/sids.exe). It opens a window with the target. Address, stand, send rate, **sensor model** (Automatisch / Basic / MX-02 / MX-W2), optional MX-W2 Wi‑Fi host, and face (LG / LP / KK) sit on the right and stay in `sids.json` next to the exe. The same values can be passed for one start:

```bat
sids.exe -out 127.0.0.1:5000 -range 1
sids.exe -sensor mx02
sids.exe -sensor mxw2 -expert-host 192.168.4.1:5001
```

Until MX-02 / MX-W2 captures are decoded, choosing those models (or plugging them in under Automatisch without Basic) shows a clear pending message and does not send the Basic command list. Expert notes: [`docs/scatt-expert-usb.md`](docs/scatt-expert-usb.md). **Basic USB captures on a physical PC** (VM has poor USB): [`docs/sids-basic-capture-testplan.md`](docs/sids-basic-capture-testplan.md).

The default send rate is 10 Hz, on the dashboard UDP port **5000**. The green Zielweg is drawn in the SIDS window, on the stand tablet (`/1`, `/2`, …) and on the Masterdisplay. The SIDS window and the tablet say when the hold is the calibration shot and when it is the scored shot. The Masterdisplay draws the path and leaves that sentence off. A finished shot keeps its Zielweg: hover or tap the pellet to show it again. Closing the window ends the run and writes `sids-usb.log` and `sids-bahn.png` beside the exe.

Names and scores below are synthetic. The aim paths are recorded SCATT traces.

![Masterdisplay with six aim paths](./screenshots/sids-zielweg-master.png)

![Stand tablet with the aim path](./screenshots/sids-zielweg-shooter.png)

One `sids.exe` per sensor PC. Every copy uses the same dashboard address. The stand number is the one in the window, or `-range`.

The tablet package is [`dist/windows-amd64/stand.apk`](dist/windows-amd64/stand.apk). The launcher name is **Stand Beta** (`0.6-beta`). It opens the stand page of the dashboard and sends the Zielweg to UDP port **5000**. The stand page links **Stand-App (Beta) laden**. Dashboard address, stand and UDP target are in its settings. MX-02 / MX-W2 are named in the status line until their protocol is wired; Basic keeps working as before.

---



## Displays


| URL                                 | Role                                                                            |
| ----------------------------------- | ------------------------------------------------------------------------------- |
| `/?display=master`                  | All ranges (default)                                                            |
| `/compact` or `/?display=compact`   | Compact Masterdisplay without the target disc (board/trees/cards use the leftover space) |
| `/?display=shooter&range=2` or `/2` | Single-range tablet                                                             |
| `/config`                           | Site + plugin settings (**admin port only**)                                    |
| `GET /api/mode`                     | `{ "role": "admin" }` or `{ "role": "public" }`                                 |


---



## Documentation

Architecture, runtime, plugins, integrations and the ADRs for a later redesign: **[docs/README.md](docs/README.md)**. Decision records: **[docs/adr/README.md](docs/adr/README.md)**.

---



## Developers



### Prerequisites

- Go 1.24+ ([go.dev/dl](https://go.dev/dl/))
- OpticScore JSON Live on UDP **5000**, or `meyton-poll` against SSMDB2 (or synthetic shots via `go run ./cmd/send-shot`)



### Build & run

```bash
go build -o srdashboard.exe .
./srdashboard.exe
```

```bash
go test ./...
go test ./host/fullplay
python scripts/ui_regression.py
```

`host/fullplay` plays every bundled game to a finish. `python scripts/ui_regression.py` is the UI check that was ordered: a **complete game of each plugin** at **1920×1080**, screenshot Masterdisplay (including menu open) + shooter, fail leftover-space scrollbars. Needs a running `./srdashboard.exe`.

Raspberry Pi / ARM binary (install steps: [Linux installation](#linux-installation-raspberry-pi)):

```powershell
.\scripts\build-arm64.ps1
```

Pre-built binaries: `dist/windows-amd64/`, `dist/linux-amd64/`, `dist/linux-arm64/`.

OpticScore JSON is parsed in `udp/`, live state in `state/`, game logic in `host/games/`, plugin views in `plugins/{id}/`, Ring Reader encoding in `qrformat/`. Meyton SSMDB2 is read in `meyton/` and sent by `cmd/meyton-poll` as the same UDP.

Shot fields (coordinates → Teiler → DecValue → IntValue) and the LG/LP/KK Teiler tables: [docs/shot-scoring.md](docs/shot-scoring.md).

---



## License

Copyright (C) 2026 the SRDashboard authors.

By contributing, you agree that your contributions are licensed under AGPL-3.0 and that all rights in those contributions are granted to the SRDashboard project. See **Contributions** in [LICENSE](LICENSE).

This program is free software under the GNU Affero General Public License v3.0 or later. It is distributed without warranty. See [LICENSE](LICENSE) for details.