package gfx

import "testing"

func TestDriverRules(t *testing.T) {
	nv := Caps{Backend: BackendVulkan, Adapter: "NVIDIA GeForce RTX 3070 Ti", Driver: "NVIDIA 580.95.05", VendorID: 0x10de, DeviceID: 0x2482}
	mesa := Caps{Backend: BackendVulkan, Adapter: "llvmpipe (LLVM 20.1.2, 256 bits)", Driver: "Mesa 25.1.4 (LLVM 20.1.2)", VendorID: 0x10005}
	for _, tc := range []struct {
		name string
		r    DriverRule
		c    Caps
		want bool
	}{
		{"empty rule matches nothing", DriverRule{Reason: "x"}, nv, false},
		{"vendor", DriverRule{VendorID: 0x10de}, nv, true},
		{"other vendor", DriverRule{VendorID: 0x1002}, nv, false},
		{"backend and device", DriverRule{Backend: BackendVulkan, DeviceID: 0x2482}, nv, true},
		{"other backend", DriverRule{Backend: BackendDX12, VendorID: 0x10de}, nv, false},
		{"adapter substring, any case", DriverRule{Adapter: "rtx 30"}, nv, true},
		{"driver below version", DriverRule{VendorID: 0x10de, Below: "581"}, nv, true},
		{"driver at version", DriverRule{VendorID: 0x10de, Below: "580.95.05"}, nv, false},
		{"driver above version", DriverRule{VendorID: 0x10de, Below: "535.54"}, nv, false},
		{"first dotted number is the version", DriverRule{Driver: "mesa", Below: "25.2"}, mesa, true},
		{"mesa new enough", DriverRule{Driver: "mesa", Below: "25.1"}, mesa, false},
		{"unreadable version does not match", DriverRule{Adapter: "x", Below: "1.0"}, Caps{Adapter: "x", Driver: "beta"}, false},
	} {
		if got := tc.r.Matches(tc.c); got != tc.want {
			t.Errorf("%s: Matches = %v, want %v", tc.name, got, tc.want)
		}
	}
	if r, ok := CheckDriver([]DriverRule{{VendorID: 1}, {Adapter: "llvmpipe", Reason: "slow"}}, mesa); !ok || r.Reason != "slow" {
		t.Errorf("CheckDriver = %+v, %v", r, ok)
	}
	if len(DefaultBlocklist()) != 0 {
		t.Log("the default blocklist has rules; check each one names its issue")
	}
}
