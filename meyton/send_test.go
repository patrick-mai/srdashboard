package meyton

import (
	"fmt"
	"net"
	"testing"
	"time"
)

func TestDialWritesToEachTarget(t *testing.T) {
	a := listenLoopback(t)
	b := listenLoopback(t)
	defer a.Close()
	defer b.Close()
	conns, err := Dial([]string{
		a.LocalAddr().String(),
		b.LocalAddr().String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer Close(conns)
	if err := Write(conns, []byte(`{"MessageType":"Event"}`)); err != nil {
		t.Fatal(err)
	}
	for _, pc := range []*net.UDPConn{a, b} {
		_ = pc.SetReadDeadline(time.Now().Add(time.Second))
		buf := make([]byte, 64)
		n, err := pc.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		if string(buf[:n]) != `{"MessageType":"Event"}` {
			t.Fatalf("got %q", buf[:n])
		}
	}
}

func listenLoopback(t *testing.T) *net.UDPConn {
	t.Helper()
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	return pc
}

func TestSplitTargets(t *testing.T) {
	got := SplitTargets(" 255.255.255.255:5000, 127.0.0.1:5001 ")
	if len(got) != 2 || got[0] != "255.255.255.255:5000" || got[1] != "127.0.0.1:5001" {
		t.Fatalf("%#v", got)
	}
	if fmt.Sprint(SplitTargets("")) != "[]" && len(SplitTargets("")) != 0 {
		t.Fatal(SplitTargets(""))
	}
}
