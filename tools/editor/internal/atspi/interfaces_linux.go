package atspi

import (
	"errors"

	"github.com/godbus/dbus/v5"
)

// The root exports Application in addition to Accessible. Use a subtree
// handler for controls so editing never adds unbounded D-Bus registrations.
func (b *bridge) export() error {
	if b.activate != nil {
		if err := b.conn.ExportSubtree(actions{b}, base, action); err != nil {
			return err
		}
	}
	if err := b.conn.ExportSubtree(objects{b}, base, accessible); err != nil {
		return err
	}
	if err := b.conn.ExportSubtree(props{b}, base, properties); err != nil {
		return err
	}
	if err := b.conn.Export(objects{b}, root, accessible); err != nil {
		return err
	}
	if err := b.conn.Export(props{b}, root, properties); err != nil {
		return err
	}
	if err := b.conn.Export(app{}, root, application); err != nil {
		return err
	}
	return b.conn.ExportMethodTable(map[string]any{
		"GetItems": func() ([]item, *dbus.Error) { return b.current.Load().items, nil },
	}, cachePath, cache)
}

type app struct{}

func (app) GetLocale(uint32) (string, *dbus.Error)          { return "en", nil }
func (app) GetApplicationBusAddress() (string, *dbus.Error) { return "", nil }

type objects struct{ b *bridge }
type props struct{ b *bridge }

func pathOf(msg dbus.Message) dbus.ObjectPath {
	return msg.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)
}

func (t *tree) lookup(msg dbus.Message) (item, *dbus.Error) {
	p := pathOf(msg)
	i, ok := t.index[p]
	if !ok {
		err := dbus.MakeNoObjectError(p)
		return item{}, &err
	}
	return t.items[i], nil
}

func (p props) GetAll(msg dbus.Message, iface string) (map[string]dbus.Variant, *dbus.Error) {
	t := p.b.current.Load()
	x, err := t.lookup(msg)
	if err != nil {
		return nil, err
	}
	v := dbus.MakeVariant
	if iface == application && x.Ref.Path == root {
		return map[string]dbus.Variant{
			"ToolkitName": v("Trogon Studio"), "Version": v("1"), "ToolkitVersion": v("1"),
			"AtspiVersion": v("2.1"), "InterfaceVersion": v(uint32(1)), "Id": v(p.b.appID.Load()),
		}, nil
	}
	if iface == action && x.hasAction() {
		n := int32(1)
		if t.controls[x.Index].Disabled {
			n = 0
		}
		return map[string]dbus.Variant{"version": v(uint32(1)), "NActions": v(n)}, nil
	}
	if iface != accessible {
		e := dbus.MakeUnknownInterfaceError(iface)
		return nil, &e
	}
	id := string(x.Ref.Path)
	if object, ok := t.objectIDs[x.Ref.Path]; ok {
		id = object
	} else if x.Parent.Path == window {
		id = clean(t.controls[x.Index].ID)
	}
	return map[string]dbus.Variant{
		"version": v(uint32(1)), "Name": v(x.Name), "Description": v(x.Description),
		"Parent": v(x.Parent), "ChildCount": v(x.Count), "Locale": v("en"),
		"AccessibleId": v(id), "HelpText": v(""),
	}, nil
}

func (p props) Get(msg dbus.Message, iface, property string) (dbus.Variant, *dbus.Error) {
	values, err := p.GetAll(msg, iface)
	if err != nil {
		return dbus.Variant{}, err
	}
	value, ok := values[property]
	if !ok {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", []any{property})
	}
	return value, nil
}

func (p props) Set(msg dbus.Message, iface, property string, value dbus.Variant) *dbus.Error {
	if id, ok := value.Value().(int32); ok && pathOf(msg) == root && iface == application && property == "Id" {
		p.b.appID.Store(id)
		return nil
	}
	return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", []any{property})
}

func (o objects) GetChildren(msg dbus.Message) ([]ref, *dbus.Error) {
	t := o.b.current.Load()
	x, err := t.lookup(msg)
	return t.children(x.Ref.Path), err
}
func (o objects) GetChildAtIndex(msg dbus.Message, i int32) (ref, *dbus.Error) {
	children, err := o.GetChildren(msg)
	if err != nil {
		return ref{}, err
	}
	if i < 0 || int(i) >= len(children) {
		return ref{}, dbus.MakeFailedError(errors.New("child index out of range"))
	}
	return children[i], nil
}
func (o objects) GetIndexInParent(msg dbus.Message) (int32, *dbus.Error) {
	x, err := o.b.current.Load().lookup(msg)
	return x.Index, err
}
func (o objects) GetInterfaces(msg dbus.Message) ([]string, *dbus.Error) {
	x, err := o.b.current.Load().lookup(msg)
	return x.Interfaces, err
}
func (o objects) GetApplication(msg dbus.Message) (ref, *dbus.Error) {
	x, err := o.b.current.Load().lookup(msg)
	return x.App, err
}
func (o objects) GetState(msg dbus.Message) ([]uint32, *dbus.Error) {
	x, err := o.b.current.Load().lookup(msg)
	return x.State, err
}
func (o objects) GetRole(msg dbus.Message) (uint32, *dbus.Error) {
	x, err := o.b.current.Load().lookup(msg)
	return x.Role, err
}
func (o objects) GetRoleName(msg dbus.Message) (string, *dbus.Error) {
	r, err := o.GetRole(msg)
	return roleNames[r], err
}
func (o objects) GetLocalizedRoleName(msg dbus.Message) (string, *dbus.Error) {
	return o.GetRoleName(msg)
}

type relation struct {
	Kind    uint32
	Targets []ref
}

func (o objects) GetRelationSet(msg dbus.Message) ([]relation, *dbus.Error) {
	_, err := o.b.current.Load().lookup(msg)
	return nil, err
}
func (o objects) GetAttributes(msg dbus.Message) (map[string]string, *dbus.Error) {
	t := o.b.current.Load()
	x, err := t.lookup(msg)
	if id, ok := t.objectIDs[x.Ref.Path]; ok {
		return map[string]string{"id": id}, nil
	}
	if err != nil || x.Parent.Path != window {
		return nil, err
	}
	c := t.controls[x.Index]
	return map[string]string{"id": clean(c.ID), "keyshortcuts": clean(c.Shortcut), "valuetext": clean(c.Value)}, nil
}
