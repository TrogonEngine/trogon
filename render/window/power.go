package window

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// PowerStatus reports the system power supply. Percent is -1 if unknown.
type PowerStatus struct {
	Battery, OnBattery, Known bool
	Percent                   int
}

// Power queries the operating system. Poll infrequently outside the frame loop.
func Power() PowerStatus {
	switch runtime.GOOS {
	case "linux", "android":
		return linuxPower(os.DirFS("/sys/class/power_supply"))
	case "darwin":
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		b, err := exec.CommandContext(ctx, "/usr/bin/pmset", "-g", "batt").Output()
		if err == nil {
			v := string(b)
			s := PowerStatus{Known: strings.Contains(v, "Power'"), OnBattery: strings.Contains(v, "Battery Power"), Percent: -1}
			for _, field := range strings.Fields(v) {
				before, _, ok := strings.Cut(field, "%")
				if ok {
					if n, e := strconv.Atoi(before); e == nil && n >= 0 && n <= 100 {
						s.Percent = n
						s.Battery = true
						break
					}
				}
			}
			return s
		}
	case "windows":
		return winPower()
	}
	return PowerStatus{Percent: -1}
}

func linuxPower(dir fs.FS) PowerStatus {
	s := PowerStatus{Percent: -1}
	entries, _ := fs.ReadDir(dir, ".")
	for _, e := range entries {
		read := func(f string) string { b, _ := fs.ReadFile(dir, e.Name()+"/"+f); return strings.TrimSpace(string(b)) }
		if read("scope") == "Device" || read("present") == "0" {
			continue
		}
		switch read("type") {
		case "Battery":
			s.Battery = true
			if n, err := strconv.Atoi(read("capacity")); err == nil && n >= 0 && n <= 100 {
				s.Percent = n
			}
			switch read("status") {
			case "Discharging":
				s.OnBattery = true
				s.Known = true
			case "Full", "Charging":
				s.Known = true
			}
		case "Mains":
			if read("online") == "1" {
				s.Known = true
			}
		}
	}
	return s
}
