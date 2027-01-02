package vfs

import "testing"

func TestNFCUnsafeRanges(t *testing.T) {
	rs := nfcUnsafeRanges()
	for i := 1; i < len(rs); i++ {
		if rs[i][0] <= rs[i-1][1] || rs[i][0] > rs[i][1] {
			t.Fatalf("ranges %d and %d are not sorted and disjoint: %U %U", i-1, i, rs[i-1], rs[i])
		}
	}
	for r, want := range map[rune]bool{0x0373: false, 0x0374: true, 0x0375: false, 0x095F: true, 0x0960: false,
		0x2FA1D: true, 0x2FA1E: false, 'A': false, 0x212B: true, 0x16D68: true} {
		if got := isNFCUnsafe(r); got != want {
			t.Errorf("isNFCUnsafe(%U) = %v", r, got)
		}
	}
}
