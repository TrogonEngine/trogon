package gfx

import (
	"strconv"
	"strings"
)

// ErrBlocked reports that the adapter's driver matched a [DriverRule]
// (§15.12). Errors that wrap it also wrap [ErrNoAdapter], so a backend
// that falls back on a missing adapter falls back on a blocked one too.
const ErrBlocked Error = "gfx: the adapter's driver is on the blocklist"

// DriverRule names adapters the engine refuses to draw with, because a
// driver is known to crash, hang or draw wrongly (§15.12). Every field
// that is set must match; a zero field matches anything. A rule with no
// field set matches every adapter, so [CheckDriver] ignores it.
type DriverRule struct {
	Backend  Backend
	VendorID uint32 // PCI vendor ID, for example 0x10de (NVIDIA)
	DeviceID uint32 // PCI device ID
	// Adapter and Driver are case-insensitive substrings of the adapter
	// name and of the driver information.
	Adapter, Driver string
	// Below, when set, limits the rule to driver versions below it, such
	// as "535.54". The version is the first dotted number in the driver
	// information; a driver with no readable version does not match.
	Below string
	// Reason is shown in the log and the error.
	Reason string
}

// Matches reports whether the rule covers the device c describes.
func (r DriverRule) Matches(c Caps) bool {
	if r == (DriverRule{Reason: r.Reason}) {
		return false
	}
	if r.Backend != "" && r.Backend != c.Backend ||
		r.VendorID != 0 && r.VendorID != c.VendorID ||
		r.DeviceID != 0 && r.DeviceID != c.DeviceID ||
		!containsFold(c.Adapter, r.Adapter) || !containsFold(c.Driver, r.Driver) {
		return false
	}
	if r.Below == "" {
		return true
	}
	have, ok := driverVersion(c.Driver)
	want, ok2 := parseVersion(r.Below)
	return ok && ok2 && compareVersions(have, want) < 0
}

// DefaultBlocklist is the engine's list of known-bad drivers. It is empty:
// no driver has been found to need one yet. Add a rule with the issue that
// found the driver, the versions it affects and what goes wrong.
func DefaultBlocklist() []DriverRule { return nil }

// CheckDriver returns the first rule that matches c, and whether one did.
func CheckDriver(rules []DriverRule, c Caps) (DriverRule, bool) {
	for _, r := range rules {
		if r.Matches(c) {
			return r, true
		}
	}
	return DriverRule{}, false
}

func containsFold(s, sub string) bool {
	return sub == "" || strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// driverVersion finds the first dotted number (two parts or more) in s.
func driverVersion(s string) ([]int, bool) {
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) || i > 0 && (isDigit(s[i-1]) || s[i-1] == '.') {
			continue
		}
		j := i
		for j < len(s) && (isDigit(s[j]) || s[j] == '.' && j+1 < len(s) && isDigit(s[j+1])) {
			j++
		}
		if v, ok := parseVersion(s[i:j]); ok && len(v) > 1 {
			return v, true
		}
	}
	return nil, false
}

func parseVersion(s string) ([]int, bool) {
	var v []int
	for _, part := range strings.Split(s, ".") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return nil, false
		}
		v = append(v, n)
	}
	return v, len(v) > 0
}

// compareVersions compares a and b part by part; a missing part is 0.
func compareVersions(a, b []int) int {
	for i := 0; i < max(len(a), len(b)); i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func isDigit(b byte) bool { return '0' <= b && b <= '9' }
