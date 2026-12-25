package atspi

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

const action = prefix + "Action"

type actions struct{ b *bridge }

// Wire tuple for org.a11y.atspi.Action.GetActions.
type actionInfo struct {
	Name, Description, Binding string
}

func (a actions) GetActions(msg dbus.Message) ([]actionInfo, *dbus.Error) {
	t := a.b.current.Load()
	x, err := t.lookup(msg)
	if err != nil {
		return nil, err
	}
	if !x.hasAction() {
		e := dbus.MakeUnknownInterfaceError(action)
		return nil, &e
	}
	c := t.controls[x.Index]
	if c.Disabled {
		return nil, nil
	}
	binding := ""
	if c.Shortcut != "" {
		binding = ";;" + clean(c.Shortcut)
	}
	return []actionInfo{{"Activate", "Activate " + x.Name, binding}}, nil
}

func (a actions) info(msg dbus.Message, index int32) (actionInfo, *dbus.Error) {
	list, err := a.GetActions(msg)
	if err != nil {
		return actionInfo{}, err
	}
	if index != 0 || len(list) == 0 {
		return actionInfo{}, &dbus.ErrMsgInvalidArg
	}
	return list[0], nil
}

func (a actions) GetName(msg dbus.Message, index int32) (string, *dbus.Error) {
	if _, err := a.info(msg, index); err != nil {
		return "", err
	}
	return "activate", nil
}

func (a actions) GetLocalizedName(msg dbus.Message, index int32) (string, *dbus.Error) {
	info, err := a.info(msg, index)
	return info.Name, err
}

func (a actions) GetDescription(msg dbus.Message, index int32) (string, *dbus.Error) {
	info, err := a.info(msg, index)
	return info.Description, err
}

func (a actions) GetKeyBinding(msg dbus.Message, index int32) (string, *dbus.Error) {
	info, err := a.info(msg, index)
	return info.Binding, err
}

func (a actions) DoAction(msg dbus.Message, index int32) (bool, *dbus.Error) {
	t := a.b.current.Load()
	x, err := t.lookup(msg)
	if err != nil {
		return false, err
	}
	if index != 0 || !x.hasAction() {
		return false, nil
	}
	c := t.controls[x.Index]
	if c.Disabled {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(a.b.conn.Context(), 750*time.Millisecond)
	defer cancel()
	return a.b.activate(ctx, t.revision, c.ID), nil
}
