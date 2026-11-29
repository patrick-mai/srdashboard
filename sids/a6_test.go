package main

import "testing"

func TestA6TokenMatchesCapture(t *testing.T) {
	pairs := []struct{ in, out uint32 }{
		{0x7640842e, 0x581b92d1},
		{0x7d3f3bed, 0x0ab4bbc2},
		{0xdad891ca, 0x88dd5893},
	}
	for _, p := range pairs {
		if got := a6Token(p.in); got != p.out {
			t.Fatalf("in %08x got %08x want %08x", p.in, got, p.out)
		}
	}
}
