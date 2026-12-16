package main

import (
	"strings"
	"testing"
)

func TestClassifyPID(t *testing.T) {
	if got := classifyPID(basicPID); got != ModelBasic {
		t.Fatalf("basic: %v", got)
	}
	if got := classifyPID(0xABCD); got != ModelExpertOther {
		t.Fatalf("unknown expert: %v", got)
	}
}

func TestClassifyPIDMapped(t *testing.T) {
	expertPIDs[0x2F02] = ModelMX02
	expertPIDs[0x2F03] = ModelMXW2
	t.Cleanup(func() {
		delete(expertPIDs, 0x2F02)
		delete(expertPIDs, 0x2F03)
	})
	if classifyPID(0x2F02) != ModelMX02 {
		t.Fatal("mx02")
	}
	if classifyPID(0x2F03) != ModelMXW2 {
		t.Fatal("mxw2")
	}
	if !classifyPID(0x2F02).isExpert() || classifyPID(basicPID).isExpert() {
		t.Fatal("isExpert")
	}
	if !ModelMXW2.wantsWiFi() || ModelMX02.wantsWiFi() {
		t.Fatal("wifi")
	}
}

func TestClassifyPath(t *testing.T) {
	path := `\\?\usb#vid_1224&pid_1f01#6&123#{6dd29847-8b42-4ab4-ab06-4b9bf751334c}`
	vid, pid, model, ok := classifyPath(path)
	if !ok || vid != scattVendorID || pid != basicPID || model != ModelBasic {
		t.Fatalf("%04x %04x %v ok=%v", vid, pid, model, ok)
	}
	_, _, _, ok = classifyPath(`\\?\usb#vid_1234&pid_1f01#`)
	if ok {
		t.Fatal("wrong vendor")
	}
}

func TestParseSensorMode(t *testing.T) {
	if parseSensorMode("MX02") != SensorMX02 {
		t.Fatal("mx02")
	}
	if parseSensorMode("") != SensorAuto {
		t.Fatal("auto")
	}
	if SensorMXW2.label() != "SCATT MX-W2" {
		t.Fatal(SensorMXW2.label())
	}
	if ModelBasic.ShortID() != "basic" || ModelMX02.String() != "SCATT MX-02" {
		t.Fatal("labels")
	}
}

func TestBusProductLabel(t *testing.T) {
	got := busProductLabel("USB MX sensor")
	if !strings.Contains(got, "Bus-Kennung") {
		t.Fatal(got)
	}
	if busProductLabel("") != "—" {
		t.Fatal("empty")
	}
}

func TestPendingExpertMessage(t *testing.T) {
	msg := pendingExpertMessage(ModelMX02, 0)
	if !strings.Contains(msg, "SCATT MX-02") || !strings.Contains(msg, "Scatt Expert") {
		t.Fatal(msg)
	}
	msg = pendingExpertMessage(ModelExpertOther, 0xABCD)
	if !strings.Contains(msg, "ABCD") || !strings.Contains(msg, "1224") {
		t.Fatal(msg)
	}
}
