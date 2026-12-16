package main

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
)

type appSettings struct {
	Out        string `json:"out"`
	Range      int    `json:"range"`
	Hz         int    `json:"hz"`
	Face       string `json:"face"`
	Full       bool   `json:"full"`
	Sensor     string `json:"sensor"`
	ExpertHost string `json:"expertHost"`
}

func defaultSettings() appSettings {
	return appSettings{
		Out:    "192.168.0.101:5000",
		Range:  1,
		Hz:     10,
		Face:   "lg",
		Sensor: string(SensorAuto),
	}
}

func (s *appSettings) normalize() {
	s.Out = strings.TrimSpace(s.Out)
	if s.Out == "" {
		s.Out = "192.168.0.101:5000"
	}
	if s.Range < 1 {
		s.Range = 1
	}
	if s.Hz < 1 {
		s.Hz = 1
	}
	if s.Hz > 20 {
		s.Hz = 20
	}
	switch s.Face {
	case "lg", "lp", "kk":
	default:
		s.Face = "lg"
	}
	s.Sensor = string(parseSensorMode(s.Sensor))
	s.ExpertHost = strings.TrimSpace(s.ExpertHost)
}

func loadSettings(path string) appSettings {
	s := defaultSettings()
	b, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	if json.Unmarshal(b, &s) != nil {
		return defaultSettings()
	}
	s.normalize()
	return s
}

func saveSettings(path string, s appSettings) error {
	s.normalize()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0o644)
}

// liveCfg is what the window edits and what the UDP send reads.
type liveCfg struct {
	mu sync.Mutex
	appSettings
}

func (c *liveCfg) send() (string, int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Out, c.Range, c.Hz
}

func (c *liveCfg) view() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Face, c.Full
}

func (c *liveCfg) setSend(out string, rangeN, hz int) {
	c.mu.Lock()
	c.Out, c.Range, c.Hz = out, rangeN, hz
	c.mu.Unlock()
}

func (c *liveCfg) setView(face string, full bool) {
	c.mu.Lock()
	c.Face, c.Full = face, full
	c.mu.Unlock()
}

func (c *liveCfg) setSensor(mode SensorMode, host string) {
	c.mu.Lock()
	c.Sensor = string(mode)
	c.ExpertHost = strings.TrimSpace(host)
	c.mu.Unlock()
}

func (c *liveCfg) sensor() (SensorMode, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return parseSensorMode(c.Sensor), c.ExpertHost
}

func (c *liveCfg) snapshot() appSettings {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.appSettings
}
