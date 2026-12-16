package main

import (
	"encoding/binary"
	"math"
)

// Expert USB / Wi-Fi aim records are filled from Scatt Expert 20.05.31 captures
// (docs/scatt-expert-usb.md). Until fixtures exist, parsers return no points
// and openExpert* refuse to start a live session.
//
// Do not reuse Basic's 55-byte record or the 0x81/FFFF + A6 command chain.

// expertAimSample is one decoded aim point in millimetres from target centre
// once the optical centre correction is applied by the transport layer.
type expertAimSample struct {
	X, Y float64
}

// parseExpertUSBStream turns one USB bulk payload into aim samples.
// Layout is TBD from MX-02 / MX-W2 USB captures; empty input is valid.
func parseExpertUSBStream(b []byte) []expertAimSample {
	if len(b) == 0 {
		return nil
	}
	// Placeholder: when capture fixtures land, decode the confirmed record
	// size and coordinate offsets here. Rejecting unknown blobs keeps Basic
	// packets from being misread as Expert.
	if looksLikeBasicRecord(b) {
		return nil
	}
	return nil
}

// parseExpertWiFiDatagram turns one MX-W2 Wi-Fi datagram into aim samples.
// Port, framing and endianness come from the Wi-Fi section of
// docs/scatt-expert-usb.md.
func parseExpertWiFiDatagram(b []byte) []expertAimSample {
	if len(b) == 0 {
		return nil
	}
	return nil
}

func looksLikeBasicRecord(b []byte) bool {
	if len(b) >= 5 && b[0] == 0x88 {
		n := int(binary.LittleEndian.Uint32(b[1:5]))
		return n == recordSize || (5+n <= len(b) && n >= recordSize)
	}
	return len(b) >= recordSize && b[0] == 0 && (b[1] == 2 || b[1] == 3 || b[1] == 5)
}

// expertFloat32LE is a helper for fixture tests once offsets are known.
func expertFloat32LE(b []byte, off int) (float64, bool) {
	if off < 0 || off+4 > len(b) {
		return 0, false
	}
	v := math.Float32frombits(binary.LittleEndian.Uint32(b[off : off+4]))
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return 0, false
	}
	return float64(v), true
}
