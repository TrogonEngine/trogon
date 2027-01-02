package atspi

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/trogonengine/trogon/authoring/editor/studio"
)

func screen() studio.AccessibilitySnapshot {
	return studio.AccessibilitySnapshot{Revision: 7, Title: "Project settings", Status: "Draft", Controls: []studio.AccessibleControl{
		{ID: "settings/á:b", Role: "switch", Name: "Grid", Shortcut: "Ctrl+G", Value: "true", Selected: true, Focused: true},
		{ID: "save", Role: "button", Name: "Save", Disabled: true},
	}}
}

func TestTree(t *testing.T) {
	b := bridge{name: ":1.10", desktop: ref{registry, root}}
	s := screen()
	tree := b.build(s)
	if got := dbus.SignatureOf(tree.items).String(); got != "a((so)(so)(so)iiassusau)" {
		t.Fatal("cache signature", got)
	}
	x := tree.items[2]
	if x.State[0]&(checked|focused|enabled) != (checked|focused|enabled) || x.Role != 7 || !x.Ref.Path.IsValid() || x.Parent.Path != window || x.App.Path != root {
		t.Fatal(x)
	}
	if tree.items[3].State[0]&(enabled|sensitive|focusable) != 0 {
		t.Fatal("disabled control became actionable")
	}
	s.Controls = []studio.AccessibleControl{s.Controls[1], s.Controls[0]}
	s.Controls[1].Name = "Grid\x00\xff"
	next := b.build(s)
	if next.items[3].Ref != x.Ref || next.items[3].Name != "Grid�" {
		t.Fatal(next.items[3])
	}
	if len(next.children(root)) != 1 || len(next.children(window)) != 2 || len(next.children(x.Ref.Path)) != 0 {
		t.Fatal("wrong tree")
	}
}

func TestReadOnlyControls(t *testing.T) {
	b := &bridge{name: ":1.10", desktop: ref{registry, root}}
	tree := b.build(screen())
	b.current.Store(tree)
	x := tree.items[2]
	msg := dbus.Message{Headers: map[dbus.HeaderField]dbus.Variant{dbus.FieldPath: dbus.MakeVariant(x.Ref.Path)}}
	attrs, err := (objects{b}).GetAttributes(msg)
	if err != nil || attrs["keyshortcuts"] != "Ctrl+G" || x.Description != "true" {
		t.Fatal("expose shortcut once, separately from the value", attrs, x.Description, err)
	}
	if len(x.Interfaces) != 1 || x.Interfaces[0] != accessible {
		t.Fatal("action advertised without opt-in")
	}
	if _, err := (props{b}).Get(msg, action, "NActions"); err == nil {
		t.Fatal("read-only action count")
	}
	if ok, _ := (actions{b}).DoAction(msg, 0); ok {
		t.Fatal("read-only action accepted")
	}
}

func TestNoBus(t *testing.T) {
	for _, key := range []string{"DBUS_SESSION_BUS_ADDRESS", "AT_SPI_BUS_ADDRESS", "XDG_RUNTIME_DIR"} {
		t.Setenv(key, "")
	}
	if err := serve(t.Context(), nil, nil); err == nil {
		t.Fatal("missing session bus must report an error")
	}
	var cfg studio.Config
	stop := Start(&cfg)
	for range 100 {
		cfg.Accessibility(screen())
	}
	stop()
}

// TestPrivateBus starts a real daemon and AT-SPI registry. No desktop bus,
// screen reader, window system or audio device is used.
func TestPrivateBus(t *testing.T) {
	if os.Getenv("TROGON_ATSPI_TEST") != "1" {
		t.Skip("set TROGON_ATSPI_TEST=1 for private D-Bus integration")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	bus := exec.CommandContext(ctx, "dbus-daemon", "--session", "--nofork", "--print-address=1")
	bus.Stderr = os.Stderr
	out, err := bus.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = bus.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bus.Process.Kill(); _ = bus.Wait() }()
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal("private D-Bus", err)
	}
	addr = strings.TrimSpace(addr)
	t.Setenv("AT_SPI_BUS_ADDRESS", addr)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	daemon := exec.CommandContext(ctx, "/usr/libexec/at-spi2-registryd")
	daemon.Stderr = os.Stderr
	if err = daemon.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = daemon.Process.Kill(); _ = daemon.Wait() }()
	client, err := dbus.Connect(addr, dbus.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for {
		var ready bool
		err = client.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, registry).Store(&ready)
		if err != nil {
			t.Fatal(err)
		}
		if ready {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	// Provide the session bus discovery API on this same private bus.
	if err = client.ExportMethodTable(map[string]any{
		"GetAddress": func() (string, *dbus.Error) { return addr, nil },
	}, "/org/a11y/bus", "org.a11y.Bus"); err != nil {
		t.Fatal(err)
	}
	if _, err = client.RequestName("org.a11y.Bus", dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AT_SPI_BUS_ADDRESS", "")
	sig := make(chan *dbus.Signal, 128)
	client.Signal(sig)
	if err = client.AddMatchSignal(dbus.WithMatchInterface(prefix + "Event.Object")); err != nil {
		t.Fatal(err)
	}
	if err = client.AddMatchSignal(dbus.WithMatchInterface(cache)); err != nil {
		t.Fatal(err)
	}
	const secret = "PRIVATE-TEST-CONTENTS"
	frames := make(chan studio.AccessibilitySnapshot, 1)
	done := make(chan error, 1)
	run, stop := context.WithCancel(ctx)
	defer stop()
	called := make(chan string, 4)
	activate := func(ctx context.Context, rev uint64, id string) bool {
		if rev == 8 {
			<-ctx.Done()
			return false
		}
		if rev != 7 || ctx.Err() != nil {
			return false
		}
		called <- id
		return true
	}
	go func() { done <- serve(run, frames, activate) }()
	awaitFocus := func(on int32) dbus.ObjectPath {
		t.Helper()
		for {
			select {
			case err := <-done:
				t.Fatal("AT-SPI bridge exited", err)
			case <-ctx.Done():
				t.Fatal("no focus event", ctx.Err())
			case s := <-sig:
				if s != nil && strings.Contains(fmt.Sprint(s.Body), secret) {
					t.Fatalf("protected field in %s", s.Name)
				}
				if s != nil && s.Name == prefix+"Event.Object.StateChanged" && len(s.Body) == 5 && s.Body[0] == "focused" && s.Body[1] == on {
					return s.Path
				}
			}
		}
	}
	frames <- screen()
	path := awaitFocus(1)
	var apps []ref
	if err = client.Object(registry, root).CallWithContext(ctx, accessible+".GetChildren", 0).Store(&apps); err != nil || len(apps) != 1 {
		t.Fatal("registry", apps, err)
	}
	name := apps[0].Name
	var items []item
	if err = client.Object(name, cachePath).CallWithContext(ctx, cache+".GetItems", 0).Store(&items); err != nil || len(items) != 4 || items[2].Ref.Path != path {
		t.Fatal("cache", items, err)
	}
	var controls []ref
	if err = client.Object(name, window).CallWithContext(ctx, accessible+".GetChildren", 0).Store(&controls); err != nil || len(controls) != 2 || controls[0].Path != path {
		t.Fatal("controls", controls, err)
	}
	control := client.Object(name, path)
	if v, err := control.GetProperty(accessible + ".Name"); err != nil || v.Value() != "Grid" {
		t.Fatal(v, err)
	}
	var bits []uint32
	if err = control.CallWithContext(ctx, accessible+".GetState", 0).Store(&bits); err != nil || len(bits) != 2 || bits[0]&focused == 0 {
		t.Fatal(bits, err)
	}
	var list []actionInfo
	if err = control.CallWithContext(ctx, action+".GetActions", 0).Store(&list); err != nil || len(list) != 1 || list[0] != (actionInfo{"Activate", "Activate Grid", ";;Ctrl+G"}) {
		t.Fatal("GetActions", list, err)
	}
	disabled := client.Object(name, controls[1].Path)
	if v, err := disabled.GetProperty(action + ".NActions"); err != nil || v.Value() != int32(0) {
		t.Fatal("disabled action count", v, err)
	}
	invoke := func(target dbus.BusObject, index int32, want bool) {
		t.Helper()
		var ok bool
		err := target.CallWithContext(ctx, action+".DoAction", 0, index).Store(&ok)
		if err != nil || ok != want {
			t.Fatal("DoAction", ok, err)
		}
	}
	check := func() {
		t.Helper()
		select {
		case id := <-called:
			if id != "settings/á:b" || len(called) != 0 {
				t.Fatal("expected one grid action", id)
			}
		default:
			t.Fatal("no grid activation")
		}
	}
	invoke(disabled, 0, false)
	invoke(control, 1, false)
	invoke(control, 0, true)
	check()
	if os.Getenv("TROGON_ATSPI_CLIENT") == "1" {
		// Verify the independent native client can navigate from its own
		// desktop root without knowing the app's D-Bus name or paths.
		probe := exec.CommandContext(ctx, "python3", "-I", "-c", `
import gi
gi.require_version("Atspi", "2.0")
from gi.repository import Atspi
Atspi.init()
app = Atspi.get_desktop(0).get_child_at_index(0)
assert app.get_name() == "Trogon Studio", app.get_name()
frame = app.get_child_at_index(0)
assert frame.get_child_count() == 2
grid = frame.get_child_at_index(0)
assert grid.get_name() == "Grid"
assert grid.get_role() == Atspi.Role.CHECK_BOX
assert grid.get_state_set().contains(Atspi.StateType.FOCUSED)
assert grid.get_state_set().contains(Atspi.StateType.CHECKED)
save = frame.get_child_at_index(1)
assert not save.get_state_set().contains(Atspi.StateType.ENABLED)
assert grid.is_action() and grid.get_n_actions() == 1
assert grid.get_action_name(0) == "activate"
assert not save.do_action(0)
assert grid.do_action(0)
Atspi.exit()
`)
		if out, err := probe.CombinedOutput(); err != nil {
			t.Fatalf("libatspi: %v\n%s", err, out)
		}
		check()
	}
	frames <- studio.AccessibilitySnapshot{Title: "3D"}
	if awaitFocus(0) != path {
		t.Fatal("wrong focus loss")
	}
	if _, err = control.GetProperty(accessible + ".Name"); err == nil {
		t.Fatal("stale control still exists")
	}
	if err = control.CallWithContext(ctx, action+".DoAction", 0, int32(0)).Err; err == nil || len(called) > 0 {
		t.Fatal("stale action accepted")
	}
	// Exercise cache announcements, attribute reads and property changes
	// through the live registry. Focus events bound each observation.
	private := studio.AccessibilitySnapshot{Title: "Test", Revision: 8, Controls: []studio.AccessibleControl{
		{ID: "field", Name: "Draft", Role: "textbox", Value: secret, Focused: true},
		{ID: "query", Name: "Filter", Role: "searchbox", Value: secret},
	}}
	frames <- private
	field := client.Object(name, awaitFocus(1))
	var attrs map[string]string
	if err = field.CallWithContext(ctx, accessible+".GetAttributes", 0).Store(&attrs); err != nil || attrs["valuetext"] != "" {
		t.Fatal("field attributes", err)
	}
	if err = client.Object(name, cachePath).CallWithContext(ctx, cache+".GetItems", 0).Store(&items); err != nil || len(items) != 4 || strings.Contains(fmt.Sprint(items), secret) {
		t.Fatal("cache exposed a field", err)
	}
	start := time.Now()
	invoke(field, 0, false)
	elapsed := time.Since(start)
	if elapsed < 750*time.Millisecond || len(called) != 0 {
		t.Fatal("missing action deadline", elapsed)
	}
	t.Log("busy control rejected after", elapsed)
	private.Controls = append([]studio.AccessibleControl(nil), private.Controls...)
	private.Controls[0].Value = secret + "-EDIT"
	private.Controls[0].Focused = false
	private.Controls[1].Focused = true
	frames <- private
	awaitFocus(1)
	group := studio.AccessibleObject{ID: "canvas", Name: "Stack", Kind: "Stack"}
	first := studio.AccessibleObject{ID: "one", ParentID: group.ID, Name: "Button", Kind: "Button", Focused: true, Selected: true}
	second := studio.AccessibleObject{ID: "two", ParentID: group.ID, Name: "Button", Kind: "Button"}
	frames <- studio.AccessibilitySnapshot{Title: "Canvas", Objects: []studio.AccessibleObject{group, first, second}}
	focusedPath := awaitFocus(1)
	if err = client.Object(name, cachePath).CallWithContext(ctx, cache+".GetItems", 0).Store(&items); err != nil || len(items) != 5 || items[3].Ref.Path != focusedPath {
		t.Fatal("canvas cache", err, items)
	}
	neighbor := items[4].Ref.Path
	second.Selected, second.Focused = true, true
	frames <- studio.AccessibilitySnapshot{Title: "Canvas", Objects: []studio.AccessibleObject{group, second}}
	if got := awaitFocus(1); got != neighbor {
		t.Fatal("missing neighbor focus", got, neighbor)
	}
	frames <- studio.AccessibilitySnapshot{Title: "Done"}
	awaitFocus(0)
	stop()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}

func TestDesignerReadOnly(t *testing.T) {
	b := &bridge{name: ":1.10", desktop: ref{registry, root}, activate: func(context.Context, uint64, string) bool {
		t.Fatal("activated read-only control")
		return true
	}}
	s := screen()
	s.Controls = append(s.Controls, studio.AccessibleControl{ID: "designer/slider", Role: "slider", Name: "Opacity", ReadOnly: true})
	tree := b.build(s)
	b.current.Store(tree)
	x := tree.items[4]
	if !tree.items[2].hasAction() || x.hasAction() || x.Role != 51 || x.State[0]&enabled == 0 {
		t.Fatal("read-only widget and Studio actions", tree.items)
	}
	msg := dbus.Message{Headers: map[dbus.HeaderField]dbus.Variant{dbus.FieldPath: dbus.MakeVariant(x.Ref.Path)}}
	if _, err := (props{b}).Get(msg, action, "NActions"); err == nil {
		t.Fatal("exposed action property")
	}
	if _, err := (actions{b}).GetActions(msg); err == nil {
		t.Fatal("advertised action")
	}
	if ok, _ := (actions{b}).DoAction(msg, 0); ok {
		t.Fatal("accepted action")
	}
}

func TestAssistPrivateCache(t *testing.T) {
	const marker = "TEST-VALUE-158"
	for _, enabled := range []bool{false, true} {
		b := &bridge{name: ":1.10", desktop: ref{registry, root}}
		if enabled {
			b.activate = func(context.Context, uint64, string) bool { return true }
		}
		for _, role := range []string{"textbox", "searchbox"} {
			s := studio.AccessibilitySnapshot{Controls: []studio.AccessibleControl{{Role: role, ID: "field", Name: "Field", Value: marker}}}
			tree := b.build(s)
			if strings.Contains(fmt.Sprint(tree.items, tree.controls), marker) || s.Controls[0].Value != marker || tree.items[2].hasAction() != enabled {
				t.Fatal("privacy or permission failure", role, enabled)
			}
		}
	}
}

func TestObjectTree(t *testing.T) {
	b := &bridge{name: ":1.13", desktop: ref{registry, root}, activate: func(context.Context, uint64, string) bool { t.Fatal("object activated"); return true }}
	s := screen()
	s.Controls[0].Focused = false
	s.Objects = []studio.AccessibleObject{
		{ID: "scene", Name: "Scene"},
		{ID: "group", ParentID: "scene", Name: "Group"},
		{ID: "one", ParentID: "group", Name: "Marker", Kind: "Mesh", Position: "x 1", Selected: true, Focused: true},
		{ID: "two", ParentID: "group", Name: "Marker", Kind: "Mesh", Position: "x 2"},
	}
	first := b.build(s)
	if len(first.children(window)) != 3 || first.items[4].Count != 1 || first.items[5].Count != 2 || first.items[6].Description != "Mesh x 1" {
		t.Fatal(first.items)
	}
	b.current.Store(first)
	for i, x := range first.items[4:] {
		msg := dbus.Message{Headers: map[dbus.HeaderField]dbus.Variant{dbus.FieldPath: dbus.MakeVariant(x.Ref.Path)}}
		id, err := (props{b}).Get(msg, accessible, "AccessibleId")
		attrs, attrErr := (objects{b}).GetAttributes(msg)
		if err != nil || attrErr != nil || id.Value() != s.Objects[i].ID || attrs["id"] != s.Objects[i].ID || x.hasAction() {
			t.Fatal("metadata", id, err, attrs, attrErr)
		}
		if ok, _ := (actions{b}).DoAction(msg, 0); ok {
			t.Fatal("object action")
		}
		if first.children(x.Parent.Path)[x.Index] != x.Ref {
			t.Fatal("child index", x)
		}
	}
	next := s
	next.Objects = append([]studio.AccessibleObject{}, s.Objects...)
	next.Objects[2], next.Objects[3] = next.Objects[3], next.Objects[2]
	reordered := b.build(next)
	x := reordered.items[7]
	if same(s, next) || x.Ref != first.items[6].Ref || x.State[0]&focused == 0 || x.Index != 1 || !moved(first.items[6], x) {
		t.Fatal("lost identity", x)
	}
}
