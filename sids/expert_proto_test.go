package main

import "testing"

func TestParseExpertUSBStreamEmpty(t *testing.T) {
	if parseExpertUSBStream(nil) != nil {
		t.Fatal("nil")
	}
	if parseExpertUSBStream([]byte{}) != nil {
		t.Fatal("empty")
	}
}

func TestParseExpertUSBRejectsBasicShape(t *testing.T) {
	rec := make([]byte, recordSize)
	rec[1] = 5
	if parseExpertUSBStream(rec) != nil {
		t.Fatal("must not treat Basic records as Expert")
	}
}

func TestParseExpertWiFiEmpty(t *testing.T) {
	if parseExpertWiFiDatagram(nil) != nil || parseExpertWiFiDatagram([]byte{1}) != nil {
		t.Fatal("stub returns no points until capture fixtures exist")
	}
}

func TestExpertFloat32LE(t *testing.T) {
	b := []byte{0, 0, 0x80, 0x3f} // 1.0
	v, ok := expertFloat32LE(b, 0)
	if !ok || v != 1 {
		t.Fatalf("%v %v", v, ok)
	}
	if _, ok := expertFloat32LE(b, 2); ok {
		t.Fatal("short")
	}
}
