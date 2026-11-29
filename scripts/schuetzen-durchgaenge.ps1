#Requires -Version 5.1
<#
.SYNOPSIS
    Schuetzen aus einer DISAG-JSON-Datei pro Durchgang zusammenfassen.

.DESCRIPTION
    Liest Shot-Ereignisse (NDJSON, eine Message pro Zeile, oder ein JSON-Array)
    und gibt je Schuetze und Durchgang eine Zeile aus: Start, Ende, Dauer,
    Schusszahl und Ringsumme.

    Durchgang ist das Feld Run. Dieselbe Person erscheint mehrfach, wenn die
    Datei mehrere Durchgaenge enthaelt. Ein neuer Durchgang beginnt, wenn sich
    Run oder die Disziplin aendert oder der Schusszaehler zurueckspringt.
    Probeschuesse (Run 1) und Wertung (Run 2) bleiben dadurch getrennte Zeilen,
    und ein spaeterer zweiter Durchgang mit derselben Run-Nummer wird nicht
    mit dem ersten verrechnet.

.PARAMETER Path
    Pfad zur JSON- oder Log-Datei der Liveschnittstelle.

.PARAMETER Csv
    Optionaler Zielpfad. Schreibt zusaetzlich eine Semikolon-CSV (Excel).

.EXAMPLE
    .\schuetzen-durchgaenge.ps1 -Path .\exampledata\OUT-JSONInterface.log

.EXAMPLE
    .\schuetzen-durchgaenge.ps1 -Path .\abend.log -Csv .\schuetzen.csv
#>
param(
    [Parameter(Mandatory = $true, Position = 0)]
    [string]$Path,

    [string]$Csv
)

$ErrorActionPreference = 'Stop'

function Get-JsonValue($obj, [string]$Name) {
    if ($null -eq $obj) { return $null }
    $value = $null
    if ($obj -is [System.Collections.IDictionary]) {
        if (-not $obj.ContainsKey($Name)) { return $null }
        $value = $obj[$Name]
    }
    else {
        $prop = $obj.PSObject.Properties[$Name]
        if (-not $prop) { return $null }
        $value = $prop.Value
    }
    # A one-element array would otherwise be unrolled into the single item.
    if ($value -is [System.Array]) { return ,$value }
    return $value
}

function ConvertTo-Data([string]$Text) {
    if ($PSVersionTable.PSVersion.Major -ge 6) {
        return ($Text | ConvertFrom-Json -Depth 40)
    }
    if ($null -eq $script:JsonParser) {
        Add-Type -AssemblyName System.Web.Extensions
        $script:JsonParser = New-Object System.Web.Script.Serialization.JavaScriptSerializer
        $script:JsonParser.MaxJsonLength = [int]::MaxValue
        $script:JsonParser.RecursionLimit = 64
    }
    return $script:JsonParser.DeserializeObject($Text)
}

function Test-JsonBool($Value) {
    if ($null -eq $Value) { return $false }
    if ($Value -is [bool]) { return $Value }
    $text = [string]$Value
    if ($text -eq '1') { return $true }
    if ($text -eq '0' -or $text -eq '') { return $false }
    return [System.Convert]::ToBoolean($Value)
}

function ConvertTo-ShotTime([string]$Text) {
    if ([string]::IsNullOrWhiteSpace($Text)) { return $null }
    $text = $Text.Trim()
    if ($text.Length -ge 19 -and ($text[10] -eq ' ' -or $text[10] -eq 'T')) {
        $text = $text.Substring(0, 10) + ' ' + $text.Substring(11, 8)
    }
    try {
        return [datetime]::ParseExact($text, 'yyyy-MM-dd HH:mm:ss', [cultureinfo]::InvariantCulture)
    }
    catch {
        return $null
    }
}

function Get-ShotList($Objects) {
    $list = New-Object System.Collections.Generic.List[object]
    if ($null -ne $Objects) {
        if ($Objects -is [System.Collections.IDictionary] -or $Objects -is [pscustomobject]) {
            $list.Add($Objects)
        }
        else {
            foreach ($item in $Objects) {
                if ($null -ne $item) { $list.Add($item) }
            }
        }
    }
    # Comma keeps the list intact. PowerShell would otherwise unroll it.
    return ,$list
}

function Format-Dauer([datetime]$Start, [datetime]$End) {
    $span = $End - $Start
    if ($span -lt [timespan]::Zero) { $span = [timespan]::Zero }
    return '{0:hh\:mm\:ss}' -f $span
}

if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
    throw "Datei nicht gefunden: $Path"
}
$fullPath = (Resolve-Path -LiteralPath $Path).Path

$bytes = [System.IO.File]::ReadAllBytes($fullPath)
if ($bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF) {
    $encoding = New-Object System.Text.UTF8Encoding $true
}
else {
    $strictUtf8 = New-Object System.Text.UTF8Encoding $false, $true
    try {
        [void]$strictUtf8.GetString($bytes)
        $encoding = New-Object System.Text.UTF8Encoding $false
    }
    catch {
        # DISAG schreibt die Logdatei oft in Windows-1252 (z. B. "ö" als Byte F6).
        $encoding = [System.Text.Encoding]::Default
    }
}
$text = $encoding.GetString($bytes)
$lines = New-Object System.Collections.Generic.List[string]
foreach ($line in ($text -split '\r\n|\n|\r')) {
    if (-not [string]::IsNullOrWhiteSpace($line)) {
        $lines.Add($line)
    }
}
if ($lines.Count -eq 0) {
    throw "Die Datei enthaelt kein JSON."
}

$messages = New-Object System.Collections.Generic.List[object]
$badLines = 0
$head = $lines[0].TrimStart()
if ($head.StartsWith('[')) {
    try {
        $parsed = ConvertTo-Data ([string]::Join("`n", $lines.ToArray()))
        foreach ($item in (Get-ShotList $parsed)) { $messages.Add($item) }
    }
    catch {
        throw "JSON-Array konnte nicht gelesen werden: $($_.Exception.Message)"
    }
}
else {
    foreach ($line in $lines) {
        if ($line.IndexOf('"MessageVerb":"Shot"') -lt 0 -and $line.IndexOf('"ObjectType":"Shot"') -lt 0) {
            continue
        }
        try {
            $messages.Add((ConvertTo-Data $line))
        }
        catch {
            $badLines++
        }
    }
}

$shots = New-Object System.Collections.Generic.List[object]
$seen = @{}
foreach ($msg in $messages) {
    $verb = [string](Get-JsonValue $msg 'MessageVerb')
    $objects = Get-JsonValue $msg 'Objects'
    if ($verb -ne 'Shot' -and $null -eq $objects) {
        $objects = $msg
    }
    foreach ($shot in (Get-ShotList $objects)) {
        $type = [string](Get-JsonValue $shot 'ObjectType')
        if ($verb -ne 'Shot' -and $type -ne 'Shot') { continue }
        if (Test-JsonBool (Get-JsonValue $shot 'IsDummy')) { continue }

        $uuid = [string](Get-JsonValue $shot 'UUID')
        if ($uuid -and $seen.ContainsKey($uuid)) { continue }
        if ($uuid) { $seen[$uuid] = $true }

        $count = -1
        $countRaw = Get-JsonValue $shot 'Count'
        if ($null -ne $countRaw -and "$countRaw" -ne '') {
            $count = [int]$countRaw
        }
        if ($count -lt 0) { continue }

        $when = ConvertTo-ShotTime ([string](Get-JsonValue $shot 'ShotDateTime'))
        if ($null -eq $when) { continue }

        $shooter = Get-JsonValue $shot 'Shooter'
        if ($null -eq $shooter) { continue }
        $first = ([string](Get-JsonValue $shooter 'Firstname')).Trim()
        $last = ([string](Get-JsonValue $shooter 'Lastname')).Trim()
        $year = [string](Get-JsonValue $shooter 'Birthyear')
        $id = ([string](Get-JsonValue $shooter 'InternalID')).Trim()
        if (-not $id) { $id = ([string](Get-JsonValue $shooter 'Identification')).Trim() }
        if (-not $id) { $id = ('{0}|{1}|{2}' -f $last, $first, $year) }

        $name = $(if ($last -and $first) { "$last, $first" } elseif ($last) { $last } elseif ($first) { $first } else { 'unbekannt' })
        $clubObj = Get-JsonValue $shooter 'Club'
        $club = ([string](Get-JsonValue $clubObj 'Name')).Trim()

        $menu = Get-JsonValue $shot 'MenuItem'
        $point = ([string](Get-JsonValue $menu 'MenuPointName')).Trim()
        $item = ([string](Get-JsonValue $menu 'MenuItemName')).Trim()
        $discipline = (@($point, $item) | Where-Object { $_ }) -join ' '

        $range = 0
        $rangeRaw = Get-JsonValue $shot 'Range'
        if ($null -ne $rangeRaw -and "$rangeRaw" -ne '') { $range = [int]$rangeRaw }

        $run = 0
        $runRaw = Get-JsonValue $shot 'Run'
        if ($null -ne $runRaw -and "$runRaw" -ne '') { $run = [int]$runRaw }

        $dec = 0.0
        $decRaw = Get-JsonValue $shot 'DecValue'
        if ($null -ne $decRaw -and "$decRaw" -ne '') { $dec = [double]$decRaw }

        $shots.Add([pscustomobject]@{
            Key        = ('{0}|{1}' -f $id, $range)
            Name       = $name
            Club       = $club
            Range      = $range
            Discipline = $discipline
            Run        = $run
            Count      = $count
            Time       = $when
            Dec        = $dec
            Valid      = (Test-JsonBool (Get-JsonValue $shot 'IsValid'))
            Warmup     = (Test-JsonBool (Get-JsonValue $shot 'IsWarmup'))
            Hot        = (Test-JsonBool (Get-JsonValue $shot 'IsHot'))
            Shootoff   = (Test-JsonBool (Get-JsonValue $shot 'IsShootoff'))
        })
    }
}

if ($shots.Count -eq 0) {
    throw "Keine Schuesse mit Schuetze und Zeit gefunden."
}

$byKey = @{}
foreach ($shot in $shots) {
    if (-not $byKey.ContainsKey($shot.Key)) {
        $byKey[$shot.Key] = New-Object System.Collections.Generic.List[object]
    }
    $byKey[$shot.Key].Add($shot)
}

$rows = New-Object System.Collections.Generic.List[object]
foreach ($key in $byKey.Keys) {
    $ordered = @($byKey[$key] | Sort-Object Time, Count, Run)
    $seg = $null
    foreach ($shot in $ordered) {
        $split = $false
        if ($null -eq $seg) {
            $split = $true
        }
        elseif ($shot.Run -ne $seg.Run) {
            $split = $true
        }
        elseif ($shot.Discipline -and $seg.Discipline -and $shot.Discipline -ne $seg.Discipline) {
            $split = $true
        }
        elseif ($shot.Count -ge 0 -and $seg.LastCount -ge 0 -and $shot.Count -lt $seg.LastCount) {
            $split = $true
        }

        if ($split) {
            $seg = [ordered]@{
                Name       = $shot.Name
                Club       = $shot.Club
                Range      = $shot.Range
                Discipline = $shot.Discipline
                Run        = $shot.Run
                Start      = $shot.Time
                End        = $shot.Time
                LastCount  = -1
                Shots      = 0
                ValidShots = 0
                Rings      = [double]0
                Warmup     = $false
                Hot        = $false
                Shootoff   = $false
            }
            $rows.Add($seg)
        }

        if ($shot.Name -and $shot.Name -ne 'unbekannt') { $seg.Name = $shot.Name }
        if ($shot.Club) { $seg.Club = $shot.Club }
        if ($shot.Discipline) { $seg.Discipline = $shot.Discipline }
        if ($shot.Time -lt $seg.Start) { $seg.Start = $shot.Time }
        if ($shot.Time -gt $seg.End) { $seg.End = $shot.Time }
        $seg.Shots++
        if ($shot.Valid) {
            $seg.ValidShots++
            $seg.Rings += $shot.Dec
        }
        if ($shot.Warmup) { $seg.Warmup = $true }
        if ($shot.Hot) { $seg.Hot = $true }
        if ($shot.Shootoff) { $seg.Shootoff = $true }
        if ($shot.Count -ge 0) { $seg.LastCount = $shot.Count }
    }
}

$built = foreach ($seg in $rows) {
    $art = 'Schuss'
    if ($seg.Shootoff) { $art = 'Stechen' }
    elseif ($seg.Hot -and -not $seg.Warmup) { $art = 'Wertung' }
    elseif ($seg.Warmup -and -not $seg.Hot) { $art = 'Probe' }
    elseif ($seg.Warmup -and $seg.Hot) { $art = 'gemischt' }

    [pscustomobject]@{
        Schuetze   = [string]$seg.Name
        Verein     = [string]$seg.Club
        Stand      = [int]$seg.Range
        Disziplin  = [string]$seg.Discipline
        Nr         = 0
        Durchgang  = [int]$seg.Run
        Art        = $art
        Start      = [datetime]$seg.Start
        Ende       = [datetime]$seg.End
        Dauer      = (Format-Dauer $seg.Start $seg.End)
        Schuesse   = [int]$seg.Shots
        Gueltig    = [int]$seg.ValidShots
        Ringe      = [math]::Round([double]$seg.Rings, 1)
    }
}

$sorted = @($built | Sort-Object Schuetze, Start, Stand, Durchgang)
$perShooter = @{}
foreach ($row in $sorted) {
    $nrKey = '{0}|{1}' -f $row.Schuetze, $row.Stand
    if (-not $perShooter.ContainsKey($nrKey)) { $perShooter[$nrKey] = 0 }
    $perShooter[$nrKey]++
    $row.Nr = $perShooter[$nrKey]
}
$result = $sorted

$shooterCount = @($result | Select-Object -ExpandProperty Schuetze -Unique).Count
Write-Host ("{0}: {1} Durchgaenge, {2} Schuetzen, {3} Schuesse" -f (Split-Path -Leaf $fullPath), @($result).Count, $shooterCount, $shots.Count)
if ($badLines -gt 0) {
    Write-Host ("{0} Zeilen konnten nicht gelesen werden." -f $badLines)
}

if ($Csv) {
    $csvPath = $Csv
    if (-not [System.IO.Path]::IsPathRooted($csvPath)) {
        $csvPath = Join-Path (Get-Location) $csvPath
    }
    $csvEncoding = 'UTF8'
    if ($PSVersionTable.PSVersion.Major -ge 6) { $csvEncoding = 'utf8BOM' }
    $result | Export-Csv -LiteralPath $csvPath -Delimiter ';' -NoTypeInformation -Encoding $csvEncoding
    Write-Host ("CSV geschrieben: {0}" -f $csvPath)
}

$result | Format-Table -AutoSize -Property @(
    'Schuetze',
    'Stand',
    'Disziplin',
    'Durchgang',
    'Art',
    @{ Name = 'Start'; Expression = { $_.Start.ToString('dd.MM.yyyy HH:mm:ss') } },
    @{ Name = 'Ende'; Expression = { $_.Ende.ToString('dd.MM.yyyy HH:mm:ss') } },
    'Dauer',
    'Schuesse',
    'Ringe'
) | Out-String -Width 240
