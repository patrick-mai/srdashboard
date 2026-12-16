package tannebaum

func (l *Logic) DefaultConfig() map[string]any { return defaultConfig(l.mode) }

func (l *Logic) ConfigSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"autoStartWhenAllReady": map[string]any{"type": "boolean"},
			"defaultTargetProfile":  map[string]any{"type": "string"},
			"teamAssignments":       map[string]any{"type": "object"},
		},
	}
}

func defaultConfig(mode string) map[string]any {
	return map[string]any{
		"mode":                  mode,
		"autoStartWhenAllReady": true,
		"defaultTargetProfile":  "air_rifle_10m",
		"teamAssignments":       map[string]any{},
	}
}
