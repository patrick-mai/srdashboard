#!/bin/bash
# SRDashboard installer.
#
# Linux / Raspberry Pi (64-bit), from the machine that should run the display:
#   curl -fsSL https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.6/install.sh | sudo bash
#
# HDMI kiosk on the desktop image:
#   curl -fsSL https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.6/install.sh | sudo bash -s -- --kiosk
#
# Shootmaster, this machine is the one poller (package must contain meyton-poll):
#   curl -fsSL https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.6/install.sh | sudo bash -s -- --meyton --meyton-password 'secret'
#
# Windows, elevated PowerShell (same file):
#   irm https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.6/install.sh | iex
#
# Bash exits before the PowerShell half. The echo line below is the split.
echo `# <#` >/dev/null
set -euo pipefail

REPO=patrick-mai/srdashboard
RAW_URL=https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.6/install.sh
prefix=${SRD_PREFIX:-}
from=${SRD_FROM:-}
kiosk_user=${SRD_KIOSK_USER:-}
meyton_host=${MEYTON_HOST:-192.168.10.200}
meyton_user=${MEYTON_USER:-meyton}
meyton_password=${MEYTON_PASSWORD:-}
meyton_udp=${MEYTON_UDP:-255.255.255.255:5000}
http_port=${SRD_PORT:-8080}
kiosk=0
meyton=0
no_service=0
no_firewall=0
dry=0
port_explicit=0
prefix_explicit=0
tmp=
orig_args=("$@")

if [ -n "${SRD_PREFIX:-}" ]; then prefix_explicit=1; fi
if [ -n "${SRD_PORT:-}" ]; then port_explicit=1; fi
if [ "${SRD_KIOSK:-}" = 1 ]; then kiosk=1; fi
if [ "${SRD_MEYTON:-}" = 1 ]; then meyton=1; fi
if [ "${SRD_NO_SERVICE:-}" = 1 ]; then no_service=1; fi
if [ "${SRD_NO_FIREWALL:-}" = 1 ]; then no_firewall=1; fi
if [ "${SRD_DRY_RUN:-}" = 1 ]; then dry=1; fi

die() {
  printf 'Fehler: %s\n' "$*" >&2
  exit 1
}

say() {
  printf '%s\n' "$*" >&2
}

usage() {
  cat <<EOF
SRDashboard installieren

Linux / Raspberry Pi (64-bit):
  curl -fsSL $RAW_URL | sudo bash

  --kiosk                 Chromium-Vollbild für den angemeldeten Benutzer (labwc)
  --kiosk-user NAME       dieser Benutzer statt SUDO_USER
  --meyton                meyton-poll als Dienst, wenn die Datei im Paket liegt
  --meyton-host HOST      Shootmaster, Standard 192.168.10.200
  --meyton-user USER      MySQL-Benutzer, Standard meyton
  --meyton-password PASS  sonst MEYTON_PASSWORD
  --meyton-udp ZIEL       Standard 255.255.255.255:5000
  --port N                HTTP-Port über die Variable PORT, Standard 8080
  --from ORDNER           lokales Paket statt Download
  --prefix PFAD           Ziel, Standard /opt/srdashboard
  --no-service            nur Dateien, kein systemd
  --no-firewall           ufw / firewalld nicht anfassen
  --dry-run               nur anzeigen, nichts schreiben

Windows, PowerShell als Administrator:
  irm $RAW_URL | iex

  \$env:SRD_MEYTON='1'
  \$env:MEYTON_PASSWORD='...'
  \$env:SRD_PORT='9090'
  \$env:SRD_DRY_RUN='1'

Ein erneuter Lauf tauscht Programm und plugins/ aus und lässt config.xml,
runtime.xml, wettkampf.xml, log/ und plugins/*/config.xml stehen.
EOF
}

need_value() {
  if [ $# -lt 1 ] || [ -z "${1:-}" ]; then
    die "Option braucht einen Wert"
  fi
}

while [ $# -gt 0 ]; do
  case "$1" in
    --help|-h) usage; exit 0 ;;
    --kiosk) kiosk=1; shift ;;
    --meyton) meyton=1; shift ;;
    --no-service) no_service=1; shift ;;
    --no-firewall) no_firewall=1; shift ;;
    --dry-run) dry=1; shift ;;
    --kiosk-user) shift; need_value "${1:-}"; kiosk_user=$1; shift ;;
    --meyton-host) shift; need_value "${1:-}"; meyton_host=$1; shift ;;
    --meyton-user) shift; need_value "${1:-}"; meyton_user=$1; shift ;;
    --meyton-password) shift; need_value "${1:-}"; meyton_password=$1; shift ;;
    --meyton-udp) shift; need_value "${1:-}"; meyton_udp=$1; shift ;;
    --port) shift; need_value "${1:-}"; http_port=$1; port_explicit=1; shift ;;
    --from) shift; need_value "${1:-}"; from=$1; shift ;;
    --prefix) shift; need_value "${1:-}"; prefix=$1; prefix_explicit=1; shift ;;
    *) die "Unbekanntes Argument: $1 (--help)" ;;
  esac
done

case "$http_port" in
  ''|*[!0-9]*) die "Port ist keine Zahl: $http_port" ;;
esac
if [ "$http_port" -lt 1 ] || [ "$http_port" -gt 65535 ]; then
  die "Port außerhalb 1–65535: $http_port"
fi

cleanup() {
  if [ -n "$tmp" ] && [ -d "$tmp" ]; then
    rm -rf "$tmp"
  fi
}
trap cleanup EXIT

fetch_file() {
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 3 --retry-delay 1 -A srdashboard-install -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -O "$2" --user-agent=srdashboard-install "$1"
  else
    die "curl oder wget fehlt"
  fi
}

check_password() {
  [ -n "$1" ] || return 0
  # Same character set on Linux and Windows: the env file is not a shell.
  if ! printf '%s' "$1" | LC_ALL=C grep -qE '^[A-Za-z0-9._:+/@,?=*~^-]+$'; then
    die "Passwort bitte nur aus Buchstaben, Ziffern und ._:@/+?=*~^-"
  fi
}

# pkg_ref is the published release unless SRD_REF names another tag or branch.
# Tags (v0.6) download refs/tags; anything else downloads refs/heads.
pkg_ref() {
  printf '%s' "${SRD_REF:-v0.6}"
}

pkg_archive_kind() {
  case "$1" in
    v[0-9]*) printf 'tags' ;;
    *) printf 'heads' ;;
  esac
}

find_dist_platform() {
  local root=$1 folder=$2 dir
  while IFS= read -r dir; do
    [ -n "$dir" ] || continue
    case "$dir" in
      */dist/"$folder")
        if [ -f "$dir/srdashboard" ] && [ -d "$dir/plugins" ]; then
          printf '%s\n' "$dir"
          return 0
        fi
        ;;
    esac
  done < <(find "$root" -type d -name "$folder")
  return 1
}

install_files() {
  local src=$1
  mkdir -p "$prefix/plugins" "$prefix/log"
  if [ ! -f "$prefix/config.xml" ]; then
    [ -f "$src/config.xml" ] || die "Paket ohne config.xml"
    cp -a "$src/config.xml" "$prefix/config.xml"
  fi
  cp -a "$src/srdashboard" "$prefix/srdashboard"
  chmod 0755 "$prefix/srdashboard"
  local keep="$tmp/plugin-config"
  mkdir -p "$keep"
  if [ -d "$prefix/plugins" ]; then
    while IFS= read -r cfg; do
      [ -n "$cfg" ] || continue
      local rel=${cfg#"$prefix/plugins/"}
      mkdir -p "$keep/$(dirname "$rel")"
      cp -a "$cfg" "$keep/$rel"
    done < <(find "$prefix/plugins" -type f -name config.xml 2>/dev/null || true)
  fi
  cp -a "$src/plugins/." "$prefix/plugins/"
  if [ -n "$(find "$keep" -type f -name config.xml -print -quit 2>/dev/null || true)" ]; then
    cp -a "$keep/." "$prefix/plugins/"
  fi
  if [ -f "$src/meyton-poll" ]; then
    cp -a "$src/meyton-poll" "$prefix/meyton-poll"
    chmod 0755 "$prefix/meyton-poll"
  fi
  if [ -f "$src/stand.apk" ]; then
    cp -a "$src/stand.apk" "$prefix/stand.apk"
  fi
  if [ -f "$src/LICENSE" ]; then
    cp -a "$src/LICENSE" "$prefix/LICENSE"
  fi
}

ensure_user() {
  if [ "$(id -u)" -ne 0 ]; then
    return 0
  fi
  if id srdashboard >/dev/null 2>&1; then
    return 0
  fi
  if command -v adduser >/dev/null 2>&1 && adduser --help 2>&1 | grep -q -- '--system'; then
    adduser --system --group --home "$prefix" --no-create-home srdashboard
  elif command -v useradd >/dev/null 2>&1; then
    useradd --system --user-group --home-dir "$prefix" --no-create-home --shell /usr/sbin/nologin srdashboard
  else
    die "Weder adduser noch useradd gefunden"
  fi
}

write_unit() {
  local env_line=
  if [ "$port_explicit" -eq 1 ]; then
    env_line="Environment=PORT=$http_port"
  elif [ -f /etc/systemd/system/srdashboard.service ]; then
    env_line=$(grep -E '^Environment=PORT=' /etc/systemd/system/srdashboard.service || true)
    if [ -n "$env_line" ]; then
      http_port=${env_line#Environment=PORT=}
    fi
  fi
  cat > /etc/systemd/system/srdashboard.service <<EOF
[Unit]
Description=SRDashboard Master Display
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=srdashboard
Group=srdashboard
WorkingDirectory=$prefix
$env_line
ExecStart=$prefix/srdashboard
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
}

write_meyton_unit() {
  mkdir -p /etc/srdashboard
  if [ -n "$meyton_password" ]; then
    check_password "$meyton_password"
    umask 077
    printf 'MEYTON_PASSWORD=%s\n' "$meyton_password" > /etc/srdashboard/meyton.env
    umask 022
    chmod 600 /etc/srdashboard/meyton.env
    chown root:root /etc/srdashboard/meyton.env
  fi
  cat > /etc/systemd/system/meyton-poll.service <<EOF
[Unit]
Description=SRDashboard Meyton poller
After=network-online.target srdashboard.service
Wants=network-online.target

[Service]
Type=simple
User=srdashboard
Group=srdashboard
WorkingDirectory=$prefix
EnvironmentFile=-/etc/srdashboard/meyton.env
ExecStart=$prefix/meyton-poll -host $meyton_host -user $meyton_user -udp $meyton_udp
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
}

open_firewall() {
  if [ "$no_firewall" -eq 1 ]; then
    return 0
  fi
  if command -v ufw >/dev/null 2>&1; then
    local ufw_status
    ufw_status=$(ufw status 2>/dev/null || true)
    case "$ufw_status" in
      *"Status: active"*)
        ufw allow "$http_port/tcp" || true
        ufw allow 5000/udp || true
        say "ufw: $http_port/tcp und 5000/udp erlaubt"
        ;;
    esac
  fi
  if command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
    firewall-cmd --permanent --add-port="${http_port}/tcp" || true
    firewall-cmd --permanent --add-port=5000/udp || true
    firewall-cmd --reload || true
    say "firewalld: $http_port/tcp und 5000/udp erlaubt"
  fi
}

install_kiosk() {
  local user home chr line auto model
  user=${kiosk_user:-${SUDO_USER:-}}
  if [ -z "$user" ] || [ "$user" = root ]; then
    die "Kein Desktop-Benutzer für --kiosk. Mit sudo starten oder --kiosk-user setzen."
  fi
  if [ "$dry" -eq 1 ]; then
    say "dry-run: Kiosk für $user auf http://127.0.0.1:$http_port"
    return 0
  fi
  home=$(getent passwd "$user" 2>/dev/null | awk -F: '{print $6}' || true)
  if [ -z "$home" ] || [ ! -d "$home" ]; then
    die "Home von $user nicht gefunden"
  fi
  if ! command -v chromium >/dev/null 2>&1 && ! command -v chromium-browser >/dev/null 2>&1; then
    if command -v apt-get >/dev/null 2>&1; then
      say "Installiere Chromium…"
      if ! DEBIAN_FRONTEND=noninteractive apt-get update -qq \
        || ! DEBIAN_FRONTEND=noninteractive apt-get install -y chromium; then
        say "Chromium fehlt noch. Anzeige manuell öffnen: http://127.0.0.1:$http_port"
        return 0
      fi
    else
      say "Chromium fehlt und apt-get ist nicht da. Kiosk übersprungen."
      return 0
    fi
  fi
  if command -v chromium >/dev/null 2>&1; then
    chr=$(command -v chromium)
  else
    chr=$(command -v chromium-browser)
  fi
  if [ -x /usr/bin/lwrespawn ]; then
    line="/usr/bin/lwrespawn $chr --kiosk --noerrdialogs --disable-infobars --no-first-run http://127.0.0.1:$http_port &"
  else
    line="$chr --kiosk --noerrdialogs --disable-infobars --no-first-run http://127.0.0.1:$http_port &"
  fi
  auto="$home/.config/labwc/autostart"
  mkdir -p "$home/.config/labwc"
  if [ -f "$auto" ] && grep -F "http://127.0.0.1:$http_port" "$auto" >/dev/null 2>&1; then
    say "Kiosk-Zeile steht schon in $auto"
  else
    printf '%s\n' "$line" >> "$auto"
    say "Kiosk schreibt nach $auto"
  fi
  chown -R "$user:$user" "$home/.config/labwc"
  if [ -r /proc/device-tree/model ]; then
    model=$(tr -d '\0' < /proc/device-tree/model || true)
    case "$model" in
      *"Raspberry Pi 3"*)
        say "Hinweis: Ein Pi 3 ist als Anzeige langsam. Der Dienst allein, die Anzeige auf einem anderen Bildschirm, ist die bessere Wahl."
        ;;
    esac
  fi
  say "In raspi-config den Bildschirmschoner ausstellen. Nach dem Neustart öffnet Chromium die Anzeige."
  say "Wenn der Pi noch wayfire oder Xorg nutzt: in raspi-config auf labwc (Wayland) stellen."
}

lan_ip() {
  local ip=
  ip=$(hostname -I 2>/dev/null | awk '{print $1}' || true)
  if [ -z "$ip" ] && command -v ip >/dev/null 2>&1; then
    ip=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for (i=1;i<=NF;i++) if ($i=="src") {print $(i+1); exit}}' || true)
  fi
  printf '%s\n' "${ip:-127.0.0.1}"
}

linux_main() {
  local uname_s uname_m os arch url src tag ip
  uname_s=$(uname -s)
  uname_m=$(uname -m)
  if [ -n "${SRD_OS:-}" ]; then uname_s=$SRD_OS; fi
  if [ -n "${SRD_ARCH:-}" ]; then uname_m=$SRD_ARCH; fi
  case "$uname_s" in
    Linux) os=linux ;;
    Darwin) die "macOS wird nicht ausgeliefert" ;;
    MINGW*|MSYS*|CYGWIN*) os=windows ;;
    *) die "Unbekanntes System: $uname_s" ;;
  esac
  case "$uname_m" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    armv7l|armv6l|armhf|armv8l)
      die "32-bit-Image ($uname_m). SRDashboard braucht das 64-bit-Image, uname -m muss aarch64 sein."
      ;;
    *) die "Architektur $uname_m wird nicht ausgeliefert" ;;
  esac

  check_password "$meyton_password"

  if [ "$os" = windows ]; then
    windows_handoff
  fi

  prefix=${prefix:-/opt/srdashboard}
  case "$prefix" in
    /*) ;;
    *) die "--prefix muss ein absoluter Pfad sein: $prefix" ;;
  esac

  if [ "$dry" -eq 0 ] && [ "$no_service" -eq 0 ] && [ "$(id -u)" -ne 0 ]; then
    if [ -t 0 ] && [ -f "$0" ]; then
      if [ "${#orig_args[@]}" -gt 0 ]; then
        exec sudo -- "$0" "${orig_args[@]}"
      fi
      exec sudo -- "$0"
    fi
    die "Als root starten: curl -fsSL $RAW_URL | sudo bash"
  fi

  say "Ziel: $prefix ($os-$arch)"
  if [ -n "$from" ]; then
    [ -d "$from" ] || die "Ordner nicht gefunden: $from"
    from=$(cd "$from" && pwd)
    src=$from
    [ -x "$src/srdashboard" ] || [ -f "$src/srdashboard" ] || die "$from enthält kein srdashboard"
    [ -d "$src/plugins" ] || die "$from enthält kein plugins/"
    tag=local
    say "Lokales Paket $from"
  else
    ref=$(pkg_ref)
    kind=$(pkg_archive_kind "$ref")
    url="https://github.com/${REPO}/archive/refs/${kind}/${ref}.tar.gz"
    tag=$ref
    say "Release $ref."
    say "Download $url"
    if [ "$dry" -eq 1 ]; then
      say "dry-run: nichts geschrieben"
      if [ "$kiosk" -eq 1 ]; then say "dry-run: Kiosk http://127.0.0.1:$http_port"; fi
      if [ "$meyton" -eq 1 ]; then say "dry-run: meyton-poll aus $ref, UDP $meyton_udp"; fi
      return 0
    fi
    tmp=$(mktemp -d)
    fetch_file "$url" "$tmp/pkg.tar.gz" || die "Download fehlgeschlagen"
    mkdir -p "$tmp/src"
    tar -xzf "$tmp/pkg.tar.gz" -C "$tmp/src" || die "Archiv lässt sich nicht öffnen"
    src=$(find_dist_platform "$tmp/src" "linux-$arch") || die "Paket $ref hat kein dist/linux-$arch"
  fi

  if [ "$dry" -eq 1 ]; then
    say "dry-run: würde $src nach $prefix legen"
    return 0
  fi

  if [ "$no_service" -eq 0 ] && command -v systemctl >/dev/null 2>&1; then
    systemctl stop srdashboard >/dev/null 2>&1 || true
    systemctl stop meyton-poll >/dev/null 2>&1 || true
  fi

  if [ -z "$tmp" ]; then
    tmp=$(mktemp -d)
  fi
  install_files "$src"
  printf '%s\n' "$tag" > "$prefix/VERSION"

  if [ "$no_service" -eq 0 ]; then
    if ! command -v systemctl >/dev/null 2>&1; then
      die "systemd fehlt. Dateien liegen in $prefix. Mit --no-service nur kopieren."
    fi
    ensure_user
    chown -R srdashboard:srdashboard "$prefix"
    # The password file is root-only and must not become writable by the service user.
    if [ -f /etc/srdashboard/meyton.env ]; then
      chown root:root /etc/srdashboard/meyton.env
      chmod 600 /etc/srdashboard/meyton.env
    fi
    write_unit
    systemctl daemon-reload
    systemctl enable --now srdashboard
    if ! systemctl is-active --quiet srdashboard; then
      systemctl status srdashboard --no-pager || true
      journalctl -u srdashboard -n 40 --no-pager || true
      die "Dienst srdashboard ist nicht aktiv"
    fi
  elif [ "$(id -u)" -eq 0 ]; then
    ensure_user
    chown -R srdashboard:srdashboard "$prefix" || true
  fi

  open_firewall

  if [ "$meyton" -eq 1 ]; then
    ref=$(pkg_ref)
    if [ ! -f "$prefix/meyton-poll" ]; then
      say "Hole meyton-poll aus $ref…"
      if fetch_file "https://raw.githubusercontent.com/${REPO}/${ref}/dist/linux-${arch}/meyton-poll" "$prefix/meyton-poll"; then
        chmod 0755 "$prefix/meyton-poll"
        if [ "$(id -u)" -eq 0 ] && id srdashboard >/dev/null 2>&1; then
          chown srdashboard:srdashboard "$prefix/meyton-poll"
        fi
      else
        rm -f "$prefix/meyton-poll"
      fi
    fi
    if [ ! -x "$prefix/meyton-poll" ] && [ ! -f "$prefix/meyton-poll" ]; then
      say "Hinweis: --meyton gesetzt, aber $ref hat kein dist/linux-${arch}/meyton-poll."
      say "Die Anzeige ist installiert."
    elif [ "$no_service" -eq 1 ]; then
      say "meyton-poll liegt in $prefix. Ohne Dienst (--no-service) nicht gestartet."
    else
      write_meyton_unit
      systemctl daemon-reload
      if [ -s /etc/srdashboard/meyton.env ]; then
        systemctl enable --now meyton-poll
        say "meyton-poll liest $meyton_host und sendet an $meyton_udp."
        say "Nur diesen einen Poller im Netz starten. Der erste Start schickt schon offene Scheiben nicht noch einmal."
      else
        say "meyton-poll liegt in $prefix, der Dienst ist noch aus (kein Passwort)."
        say "Passwort nach /etc/srdashboard/meyton.env als Zeile MEYTON_PASSWORD=… und dann:"
        say "  sudo systemctl enable --now meyton-poll"
      fi
    fi
  fi

  if [ "$kiosk" -eq 1 ]; then
    install_kiosk
  fi

  ip=$(lan_ip)
  say ""
  say "SRDashboard ${tag} ist installiert."
  say "  Anzeige:       http://${ip}:${http_port}"
  say "  Stand 1:       http://${ip}:${http_port}/1"
  say "  Einstellungen: http://${ip}:${http_port}/config"
  say "OpticScore: JSON Live an ${ip}, UDP 5000."
  if [ "$no_service" -eq 0 ]; then
    say "Protokoll: journalctl -u srdashboard -f"
  fi
}

windows_handoff() {
  local win win_escaped code
  if [ ! -f "$0" ]; then
    cat <<EOF
Windows erkannt, das Skript kommt aber aus einer Pipe.
In einer PowerShell als Administrator:

  irm $RAW_URL | iex

Shootmaster davor:
  \$env:SRD_MEYTON='1'
  \$env:MEYTON_PASSWORD='...'
EOF
    exit 1
  fi
  command -v powershell.exe >/dev/null 2>&1 || die "powershell.exe nicht gefunden"
  command -v cygpath >/dev/null 2>&1 || die "cygpath nicht gefunden (Git Bash)"
  export SRD_MEYTON="$meyton"
  export SRD_KIOSK="$kiosk"
  export SRD_NO_SERVICE="$no_service"
  export SRD_NO_FIREWALL="$no_firewall"
  export SRD_DRY_RUN="$dry"
  export SRD_PORT="$http_port"
  export MEYTON_HOST="$meyton_host"
  export MEYTON_USER="$meyton_user"
  export MEYTON_PASSWORD="$meyton_password"
  export MEYTON_UDP="$meyton_udp"
  if [ "$port_explicit" -eq 1 ]; then
    export SRD_PORT_EXPLICIT=1
  fi
  if [ -n "$from" ]; then
    export SRD_FROM
    SRD_FROM=$(cygpath -w "$from")
  fi
  if [ "$prefix_explicit" -eq 1 ]; then
    SRD_PREFIX=$(cygpath -w "$prefix")
    export SRD_PREFIX
  else
    unset SRD_PREFIX
  fi
  win=$(cygpath -w "$0")
  win_escaped=$(printf '%s' "$win" | sed "s/'/''/g")
  set +e
  powershell.exe -NoProfile -Command "Get-Content -LiteralPath '$win_escaped' -Raw -Encoding UTF8 | Invoke-Expression"
  code=$?
  set -e
  exit "$code"
}

linux_main "$@"
exit 0
# SRD_BASH_END
#> > $null

# Windows installer. Runs under PowerShell (irm | iex), not under bash.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$Repo = 'patrick-mai/srdashboard'
$RawUrl = 'https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.6/install.sh'

function Say([string]$Message) {
  Write-Host $Message
}

function Fail([string]$Message) {
  Write-Host "Fehler: $Message" -ForegroundColor Red
  throw $Message
}

$HttpPort = 8080
if ($env:SRD_PORT) {
  if ($env:SRD_PORT -notmatch '^\d+$') { Fail "Port ist keine Zahl: $($env:SRD_PORT)" }
  $HttpPort = [int]$env:SRD_PORT
  if ($HttpPort -lt 1 -or $HttpPort -gt 65535) { Fail "Port außerhalb 1–65535: $HttpPort" }
}
$Dry = $env:SRD_DRY_RUN -eq '1'
$NoService = $env:SRD_NO_SERVICE -eq '1'
$NoFirewall = $env:SRD_NO_FIREWALL -eq '1'
$WantMeyton = $env:SRD_MEYTON -eq '1'
$MeytonHost = if ($env:MEYTON_HOST) { $env:MEYTON_HOST } else { '192.168.10.200' }
$MeytonUser = if ($env:MEYTON_USER) { $env:MEYTON_USER } else { 'meyton' }
$MeytonPassword = if ($env:MEYTON_PASSWORD) { $env:MEYTON_PASSWORD } else { '' }
$MeytonUdp = if ($env:MEYTON_UDP) { $env:MEYTON_UDP } else { '255.255.255.255:5000' }
$Prefix = if ($env:SRD_PREFIX) { $env:SRD_PREFIX } else { 'C:\SRDashboard' }
$From = $env:SRD_FROM

function Test-SrdPassword([string]$Secret) {
  if (-not $Secret) { return }
  if ($Secret -notmatch '^[A-Za-z0-9._:+/@,?=*~^-]+$') {
    Fail 'Passwort bitte nur aus Buchstaben, Ziffern und ._:@/+?=*~^-'
  }
}

function Test-SrdAdmin {
  $id = [Security.Principal.WindowsIdentity]::GetCurrent()
  $principal = New-Object Security.Principal.WindowsPrincipal($id)
  return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

$Arch = $env:PROCESSOR_ARCHITECTURE
if ($Arch -ne 'AMD64') {
  if ($Arch -eq 'ARM64') {
    Fail 'Windows auf ARM wird nicht ausgeliefert. Das Paket ist windows-amd64.'
  }
  Fail "Windows-Architektur $Arch wird nicht ausgeliefert. Erwartet ist AMD64."
}

if ($MeytonPassword) { Test-SrdPassword $MeytonPassword }

$NeedAdmin = -not $Dry
if ($NoService -and $NoFirewall -and $env:SRD_PREFIX) { $NeedAdmin = $false }
if ($NeedAdmin -and -not (Test-SrdAdmin)) {
  Fail "PowerShell als Administrator starten.`n  irm $RawUrl | iex"
}

function Copy-SrdTree([string]$Src, [string]$Dest) {
  New-Item -ItemType Directory -Force -Path $Dest | Out-Null
  New-Item -ItemType Directory -Force -Path (Join-Path $Dest 'plugins') | Out-Null
  New-Item -ItemType Directory -Force -Path (Join-Path $Dest 'log') | Out-Null
  $destCfg = Join-Path $Dest 'config.xml'
  if (-not (Test-Path -LiteralPath $destCfg)) {
    $srcCfg = Join-Path $Src 'config.xml'
    if (-not (Test-Path -LiteralPath $srcCfg)) { Fail 'Paket ohne config.xml' }
    Copy-Item -LiteralPath $srcCfg -Destination $destCfg
  }
  Copy-Item -LiteralPath (Join-Path $Src 'srdashboard.exe') -Destination (Join-Path $Dest 'srdashboard.exe') -Force
  $keep = Join-Path ([IO.Path]::GetTempPath()) ("srd-plugin-config-" + [guid]::NewGuid().ToString('n'))
  New-Item -ItemType Directory -Force -Path $keep | Out-Null
  $pluginRoot = Join-Path $Dest 'plugins'
  if (Test-Path -LiteralPath $pluginRoot) {
    Get-ChildItem -LiteralPath $pluginRoot -Recurse -Filter config.xml -File -ErrorAction SilentlyContinue | ForEach-Object {
      $rel = $_.FullName.Substring($pluginRoot.Length).TrimStart('\')
      $kept = Join-Path $keep $rel
      New-Item -ItemType Directory -Force -Path (Split-Path -Parent $kept) | Out-Null
      Copy-Item -LiteralPath $_.FullName -Destination $kept
    }
  }
  Copy-Item -Path (Join-Path $Src 'plugins\*') -Destination $pluginRoot -Recurse -Force
  if (Get-ChildItem -LiteralPath $keep -Recurse -Filter config.xml -File -ErrorAction SilentlyContinue) {
    Copy-Item -Path (Join-Path $keep '*') -Destination $pluginRoot -Recurse -Force
  }
  Remove-Item -LiteralPath $keep -Recurse -Force -ErrorAction SilentlyContinue
  foreach ($name in @('meyton-poll.exe', 'stand.apk', 'sids.exe', 'LICENSE')) {
    $item = Join-Path $Src $name
    if (Test-Path -LiteralPath $item) {
      Copy-Item -LiteralPath $item -Destination (Join-Path $Dest $name) -Force
    }
  }
  Get-ChildItem -LiteralPath $Dest -Recurse -File | Unblock-File -ErrorAction SilentlyContinue
}

function Install-SrdTask([string]$Name, [string]$Execute, [string]$Arguments, [string]$Work) {
  if ($Arguments) {
    $action = New-ScheduledTaskAction -Execute $Execute -Argument $Arguments -WorkingDirectory $Work
  } else {
    $action = New-ScheduledTaskAction -Execute $Execute -WorkingDirectory $Work
  }
  $trigger = New-ScheduledTaskTrigger -AtStartup
  $principal = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
  $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -RestartCount 10 -RestartInterval (New-TimeSpan -Minutes 1) -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew
  Register-ScheduledTask -TaskName $Name -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null
}

Say "Ziel: $Prefix (windows-amd64)"

$Tag = 'local'
$Src = $null
$Stage = $null
if ($From) {
  if (-not (Test-Path -LiteralPath $From)) { Fail "Ordner nicht gefunden: $From" }
  $Src = (Resolve-Path -LiteralPath $From).Path
  if (-not (Test-Path -LiteralPath (Join-Path $Src 'srdashboard.exe'))) { Fail "$From enthält kein srdashboard.exe" }
  if (-not (Test-Path -LiteralPath (Join-Path $Src 'plugins'))) { Fail "$From enthält kein plugins/" }
  Say "Lokales Paket $Src"
} else {
  $Ref = if ($env:SRD_REF) { $env:SRD_REF } else { 'v0.6' }
  $Tag = $Ref
  $Kind = if ($Ref -match '^v[0-9]') { 'tags' } else { 'heads' }
  $DownloadUrl = "https://github.com/$Repo/archive/refs/$Kind/$Ref.zip"
  Say "Release $Ref."
  Say "Download $DownloadUrl"
  if ($Dry) {
    Say 'dry-run: nichts geschrieben'
    if ($WantMeyton) { Say "dry-run: meyton-poll aus $Ref, UDP $MeytonUdp" }
    return
  }
  $Stage = Join-Path ([IO.Path]::GetTempPath()) ("srd-install-" + [guid]::NewGuid().ToString('n'))
  New-Item -ItemType Directory -Path $Stage | Out-Null
  try {
    $zip = Join-Path $Stage 'pkg.zip'
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
    Invoke-WebRequest -Headers @{ 'User-Agent' = 'srdashboard-install' } -Uri $DownloadUrl -OutFile $zip -UseBasicParsing
    $unpack = Join-Path $Stage 'src'
    Expand-Archive -LiteralPath $zip -DestinationPath $unpack -Force
    $exe = Get-ChildItem -LiteralPath $unpack -Recurse -Filter srdashboard.exe -File | Where-Object {
      Test-Path -LiteralPath (Join-Path $_.DirectoryName 'plugins')
    } | Select-Object -First 1
    if (-not $exe) { Fail 'Archiv enthält kein srdashboard.exe neben plugins/' }
    $Src = $exe.DirectoryName
  } catch {
    if ($Stage) { Remove-Item -LiteralPath $Stage -Recurse -Force -ErrorAction SilentlyContinue }
    throw
  }
}

if ($Dry) {
  Say "dry-run: würde $Src nach $Prefix legen"
  return
}

if (-not $NoService) {
  Get-Process srdashboard, meyton-poll -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 400
}

Copy-SrdTree -Src $Src -Dest $Prefix
Set-Content -LiteralPath (Join-Path $Prefix 'VERSION') -Value $Tag -Encoding ASCII
if ($Stage) { Remove-Item -LiteralPath $Stage -Recurse -Force -ErrorAction SilentlyContinue }

if (-not $NoFirewall) {
  foreach ($name in @('SRDashboard HTTP', 'SRDashboard UDP')) {
    Get-NetFirewallRule -DisplayName $name -ErrorAction SilentlyContinue | Remove-NetFirewallRule -ErrorAction SilentlyContinue
  }
  New-NetFirewallRule -DisplayName 'SRDashboard HTTP' -Direction Inbound -Protocol TCP -LocalPort $HttpPort -Action Allow -Profile Any | Out-Null
  New-NetFirewallRule -DisplayName 'SRDashboard UDP' -Direction Inbound -Protocol UDP -LocalPort 5000 -Action Allow -Profile Any | Out-Null
  Say "Firewall: TCP $HttpPort und UDP 5000 erlaubt"
}

if (-not $NoService) {
  if ($env:SRD_PORT_EXPLICIT -eq '1' -or ($env:SRD_PORT -and $env:SRD_PORT -ne '8080')) {
    $cmdPath = Join-Path $Prefix 'srdashboard.cmd'
    $cmd = "@echo off`r`ncd /d `"$Prefix`"`r`nset `"PORT=$HttpPort`"`r`n`"$Prefix\srdashboard.exe`"`r`n"
    [IO.File]::WriteAllText($cmdPath, $cmd)
    Install-SrdTask -Name 'SRDashboard' -Execute $cmdPath -Arguments '' -Work $Prefix
  } else {
    Install-SrdTask -Name 'SRDashboard' -Execute (Join-Path $Prefix 'srdashboard.exe') -Arguments '' -Work $Prefix
  }
  Start-ScheduledTask -TaskName 'SRDashboard'
}

if ($WantMeyton) {
  $Ref = if ($env:SRD_REF) { $env:SRD_REF } else { 'v0.6' }
  $poller = Join-Path $Prefix 'meyton-poll.exe'
  if (-not (Test-Path -LiteralPath $poller)) {
    Say "Hole meyton-poll aus $Ref…"
    try {
      [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
      Invoke-WebRequest -Headers @{ 'User-Agent' = 'srdashboard-install' } -Uri "https://raw.githubusercontent.com/$Repo/$Ref/dist/windows-amd64/meyton-poll.exe" -OutFile $poller -UseBasicParsing
    } catch {
      if (Test-Path -LiteralPath $poller) { Remove-Item -LiteralPath $poller -Force }
    }
  }
  if (-not (Test-Path -LiteralPath $poller)) {
    Say "Hinweis: SRD_MEYTON gesetzt, aber $Ref hat kein dist/windows-amd64/meyton-poll.exe."
    Say 'Die Anzeige ist installiert.'
  } elseif ($NoService) {
    Say "meyton-poll.exe liegt in $Prefix. Ohne Aufgabe (--no-service / SRD_NO_SERVICE) nicht gestartet."
  } else {
    $envFile = Join-Path $Prefix 'meyton.env'
    if ($MeytonPassword) {
      Test-SrdPassword $MeytonPassword
      [IO.File]::WriteAllText($envFile, ('MEYTON_PASSWORD=' + $MeytonPassword + "`r`n"))
    }
    if (Test-Path -LiteralPath $envFile) {
      icacls $envFile /inheritance:r /grant:r 'SYSTEM:(R)' 'Administrators:(R)' | Out-Null
    }
    $wrapper = Join-Path $Prefix 'meyton-poll.cmd'
    $wrapperText = @"
@echo off
cd /d "$Prefix"
set "MEYTON_PASSWORD="
for /f "usebackq eol=# tokens=1,* delims==" %%A in ("$envFile") do (
  if /I "%%A"=="MEYTON_PASSWORD" set "MEYTON_PASSWORD=%%B"
)
"$poller" -host $MeytonHost -user $MeytonUser -udp $MeytonUdp
"@
    [IO.File]::WriteAllText($wrapper, $wrapperText)
    if (Test-Path -LiteralPath $envFile) {
      Install-SrdTask -Name 'SRDashboard Meyton' -Execute $wrapper -Arguments '' -Work $Prefix
      Start-ScheduledTask -TaskName 'SRDashboard Meyton'
      Say "meyton-poll liest $MeytonHost und sendet an $MeytonUdp."
      Say 'Nur diesen einen Poller im Netz starten. Der erste Start schickt schon offene Scheiben nicht noch einmal.'
    } else {
      Say "meyton-poll.exe liegt in $Prefix, die Aufgabe ist noch aus (kein Passwort)."
      Say "Zeile MEYTON_PASSWORD=… nach $envFile und den Installer noch einmal starten."
    }
  }
}

$ips = @(Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue | Where-Object {
  $_.IPAddress -notlike '127.*' -and $_.IPAddress -notlike '169.254.*'
} | Select-Object -ExpandProperty IPAddress)
if (-not $ips -or $ips.Count -eq 0) { $ips = @('127.0.0.1') }
$ip = $ips[0]
Say ''
Say "SRDashboard $Tag ist installiert."
Say "  Anzeige:       http://${ip}:$HttpPort"
Say "  Stand 1:       http://${ip}:$HttpPort/1"
Say "  Einstellungen: http://${ip}:$HttpPort/config"
Say "OpticScore: JSON Live an $ip, UDP 5000."
if (-not $NoService) {
  Say 'Start mit Windows: Aufgabenplanung, Aufgabe SRDashboard.'
}
return
