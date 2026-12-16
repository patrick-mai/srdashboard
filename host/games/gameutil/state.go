package gameutil

import (
	"encoding/json"

	"srdashboard/host/logicapi"
)

// MarshalState JSON-encodes session state for the host.
func MarshalState(v any) (logicapi.SessionState, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return logicapi.SessionState(b), nil
}

// MarshalWithEvents encodes state and returns the event list unchanged.
func MarshalWithEvents(v any, events []logicapi.PluginEvent) (logicapi.SessionState, []logicapi.PluginEvent, error) {
	st, err := MarshalState(v)
	return st, events, err
}

// RecentShots returns up to the last n shots as a defensive copy.
func RecentShots[T any](shots []T, n int) []T {
	if n <= 0 || len(shots) == 0 {
		return nil
	}
	if len(shots) <= n {
		out := make([]T, len(shots))
		copy(out, shots)
		return out
	}
	out := make([]T, n)
	copy(out, shots[len(shots)-n:])
	return out
}

// PushShot appends s and drops older entries so len <= max.
func PushShot[T any](shots []T, s T, max int) []T {
	shots = append(shots, s)
	if max > 0 && len(shots) > max {
		shots = shots[len(shots)-max:]
	}
	return shots
}
