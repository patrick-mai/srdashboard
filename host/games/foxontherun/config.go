package foxontherun

func (l *Logic) DefaultConfig() map[string]any { return defaultConfig() }

func (l *Logic) ConfigSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"calibrateShots":        map[string]any{"type": "integer"},
			"openingShots":          map[string]any{"type": "integer"},
			"escapeTarget":          map[string]any{"type": "number"},
			"equalizerEnabled":      map[string]any{"type": "boolean"},
			"equalizerMin":          map[string]any{"type": "number"},
			"equalizerMax":          map[string]any{"type": "number"},
			"startBonusFactor":      map[string]any{"type": "number"},
			"startBonusMin":         map[string]any{"type": "number"},
			"startBonusMax":         map[string]any{"type": "number"},
			"terrainEnabled":        map[string]any{"type": "boolean"},
			"terrainBand":           map[string]any{"type": "number"},
			"terrainDampMax":        map[string]any{"type": "number"},
			"trailAidMax":           map[string]any{"type": "number"},
			"maxChaseShots":         map[string]any{"type": "integer"},
			"autoStartWhenAllReady": map[string]any{"type": "boolean"},
			"defaultTargetProfile":  map[string]any{"type": "string"},
			"skillOverrides":        map[string]any{"type": "object"},
			"equalizerOverrides":    map[string]any{"type": "object"},
		},
	}
}

func defaultConfig() map[string]any {
	return map[string]any{
		"calibrateShots":        5,
		"openingShots":          2,
		"escapeTarget":          30.0,
		"equalizerEnabled":      true,
		"equalizerMin":          -2.0,
		"equalizerMax":          2.0,
		"startBonusFactor":      1.0,
		"startBonusMin":         0.0,
		"startBonusMax":         8.0,
		"terrainEnabled":        true,
		"terrainBand":           5.0,
		"terrainDampMax":        1.0,
		"trailAidMax":           0.0,
		"maxChaseShots":         40,
		"autoStartWhenAllReady": true,
		"defaultTargetProfile":  "air_rifle_10m",
		"skillOverrides":        map[string]any{},
		"equalizerOverrides":    map[string]any{},
	}
}
