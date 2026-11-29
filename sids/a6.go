package main

// a6Token is the 4-byte OUT 0xA6 payload Basic sends after an IN 0xA6.
// The dword from that IN is mixed for 32 rounds with the key Basic uses
// when the mode index is 3. All three pairs in the two-shot capture match.
func a6Token(in uint32) uint32 {
	const (
		delta = 0x61c88647
		end   = 0xc6ef3720
		k0    = 0x3f8591a7
		k1    = 0xf69be74c
		k2    = 0x2f94ec7b
		k3    = 0xde739f2a
	)
	sum := uint32(0)
	v0 := in
	v1 := in
	for {
		sum -= delta
		d := (v0 << 4) + k0
		d ^= (v0 >> 5) + k1
		d ^= sum + v0
		v1 += d
		d = (v1 << 4) + k2
		d ^= (v1 >> 5) + k3
		d ^= sum + v1
		v0 += d
		if sum == end {
			return v0 ^ v1
		}
	}
}
