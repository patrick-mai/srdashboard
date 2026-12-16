//go:build windows

package main

import (
	"errors"
	"fmt"
	"strings"
)

// openConfiguredSensor picks Basic or Expert from settings. Expert USB/Wi-Fi
// stay pending until parseExpert* has real capture fixtures.
func openConfiguredSensor(cfg *liveCfg) (*reader, error) {
	mode := SensorAuto
	host := ""
	if cfg != nil {
		snap := cfg.snapshot()
		mode = parseSensorMode(snap.Sensor)
		host = strings.TrimSpace(snap.ExpertHost)
	}

	devs := listScattUSB()
	var basic *scattUSBDevice
	var expert *scattUSBDevice
	for i := range devs {
		d := &devs[i]
		switch {
		case d.Model == ModelBasic && basic == nil:
			basic = d
		case d.Model.isExpert() && expert == nil:
			expert = d
		}
	}

	switch mode {
	case SensorBasic:
		if basic == nil {
			if expert != nil {
				return nil, errors.New(pendingExpertMessage(expert.Model, expert.PID) +
					" Modus ist SCATT Basic — Sensorwahl auf Automatisch oder das Expert-Modell stellen.")
			}
			return nil, errNoSensor
		}
		return openPhase(probePlan()[0])

	case SensorMX02:
		return openExpertUSB(ModelMX02, expert, host)

	case SensorMXW2:
		if host != "" {
			return openExpertWiFi(host)
		}
		return openExpertUSB(ModelMXW2, expert, host)

	default: // auto
		if basic != nil {
			return openPhase(probePlan()[0])
		}
		if expert != nil {
			return nil, errors.New(pendingExpertMessage(expert.Model, expert.PID))
		}
		if host != "" {
			return openExpertWiFi(host)
		}
		return nil, errNoSensor
	}
}

func openExpertUSB(want Model, found *scattUSBDevice, _ string) (*reader, error) {
	if found != nil {
		model := found.Model
		if want == ModelMX02 || want == ModelMXW2 {
			if found.Model == ModelExpertOther {
				model = want
			} else if found.Model != want && found.Model.isExpert() {
				return nil, fmt.Errorf("%s am Bus, Einstellungen verlangen %s", found.Model, want)
			}
		}
		return nil, errors.New(pendingExpertMessage(model, found.PID))
	}
	return nil, errors.New(pendingExpertMessage(want, 0) +
		" Kein Expert-USB unter der bekannten WinUSB-GUID — PID/GUID in docs/scatt-expert-usb.md nachtragen.")
}

func openExpertWiFi(host string) (*reader, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, errors.New("SCATT MX-W2 Wi-Fi: Host fehlt (ExpertHost / -expert-host)")
	}
	return nil, fmt.Errorf("SCATT MX-W2 Wi-Fi (%s): Protokoll noch nicht angebunden — Captures mit Scatt Expert 20.05.31 nötig", host)
}
