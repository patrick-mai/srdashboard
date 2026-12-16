package main

import (
	"fmt"
	"strings"
)

// SCATT vendor. Product IDs identify the model — never the USB product
// string "USB MX sensor", which is only a bus label on some firmwares.
const scattVendorID = 0x1224

const (
	basicPID = 0x1F01
)

// Model is a SCATT optical sensor product. Names match the retail models.
type Model int

const (
	ModelNone Model = iota
	ModelBasic
	ModelMX02
	ModelMXW2
	// ModelExpertOther is VID 0x1224 with a product ID that is not Basic
	// and not yet mapped to MX-02 or MX-W2 in expertPIDs.
	ModelExpertOther
)

// SensorMode is the operator choice in settings / -sensor.
type SensorMode string

const (
	SensorAuto  SensorMode = "auto"
	SensorBasic SensorMode = "basic"
	SensorMX02  SensorMode = "mx02"
	SensorMXW2  SensorMode = "mxw2"
)

// expertPIDs maps confirmed USB product IDs to MX-02 / MX-W2.
// Fill entries from USBDIAG / Scatt Expert captures — docs/scatt-expert-usb.md.
// Until then any non-Basic SCATT PID is ModelExpertOther.
var expertPIDs = map[uint16]Model{}

func (m Model) String() string {
	switch m {
	case ModelBasic:
		return "SCATT Basic"
	case ModelMX02:
		return "SCATT MX-02"
	case ModelMXW2:
		return "SCATT MX-W2"
	case ModelExpertOther:
		return "SCATT Expert-Sensor"
	default:
		return "kein Sensor"
	}
}

// ShortID is the settings / flag token.
func (m Model) ShortID() string {
	switch m {
	case ModelBasic:
		return "basic"
	case ModelMX02:
		return "mx02"
	case ModelMXW2:
		return "mxw2"
	case ModelExpertOther:
		return "expert"
	default:
		return ""
	}
}

func (m Model) isExpert() bool {
	return m == ModelMX02 || m == ModelMXW2 || m == ModelExpertOther
}

func (m Model) wantsWiFi() bool {
	return m == ModelMXW2
}

func parseSensorMode(s string) SensorMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "basic":
		return SensorBasic
	case "mx02":
		return SensorMX02
	case "mxw2":
		return SensorMXW2
	default:
		return SensorAuto
	}
}

func (m SensorMode) String() string {
	if m == "" {
		return string(SensorAuto)
	}
	return string(m)
}

func (m SensorMode) label() string {
	switch m {
	case SensorBasic:
		return "SCATT Basic"
	case SensorMX02:
		return "SCATT MX-02"
	case SensorMXW2:
		return "SCATT MX-W2"
	default:
		return "Automatisch"
	}
}

// classifyPID maps a SCATT product ID to a model.
func classifyPID(pid uint16) Model {
	if pid == basicPID {
		return ModelBasic
	}
	if m, ok := expertPIDs[pid]; ok {
		return m
	}
	return ModelExpertOther
}

// classifyPath reads VID/PID tokens from a WinUSB device path.
func classifyPath(path string) (vid, pid uint16, model Model, ok bool) {
	u := strings.ToUpper(path)
	vid, okV := hexToken(u, "VID_")
	pid, okP := hexToken(u, "PID_")
	if !okV || !okP || vid != scattVendorID {
		return 0, 0, ModelNone, false
	}
	return vid, pid, classifyPID(pid), true
}

func hexToken(upper, prefix string) (uint16, bool) {
	i := strings.Index(upper, prefix)
	if i < 0 {
		return 0, false
	}
	start := i + len(prefix)
	if start+4 > len(upper) {
		return 0, false
	}
	var v uint16
	for _, c := range upper[start : start+4] {
		var n uint16
		switch {
		case c >= '0' && c <= '9':
			n = uint16(c - '0')
		case c >= 'A' && c <= 'F':
			n = uint16(c-'A') + 10
		default:
			return 0, false
		}
		v = v<<4 | n
	}
	return v, true
}

// pendingExpertMessage explains that the Expert USB/Wi-Fi protocol is not wired yet.
func pendingExpertMessage(model Model, pid uint16) string {
	name := model.String()
	if model == ModelExpertOther && pid != 0 {
		return fmt.Sprintf(
			"%s erkannt (VID %04X PID %04X). MX-02/MX-W2-Protokoll noch nicht angebunden — Captures mit Scatt Expert 20.05.31 nötig.",
			name, scattVendorID, pid,
		)
	}
	return fmt.Sprintf(
		"%s erkannt. Protokoll noch nicht angebunden — Captures mit Scatt Expert 20.05.31 nötig.",
		name,
	)
}

// busProductLabel notes the misleading USB string when logging descriptors.
func busProductLabel(product string) string {
	p := strings.TrimSpace(product)
	if p == "" {
		return "—"
	}
	if strings.EqualFold(p, "USB MX sensor") {
		return p + " (Bus-Kennung, kein Modellname)"
	}
	return p
}
