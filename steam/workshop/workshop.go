// Package workshop installs the player's Steam Workshop items as mods.
package workshop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/mods/manager"
	"github.com/trogonengine/trogon/steam"
)

// recordName is a file in the folder of the mods that says which of them this
// package has installed, and from which version. It leaves all others alone.
const recordName = "workshop.json"

// Items is the part of [steam.Client] that Sync needs.
type Items interface {
	Items() ([]steam.Item, error)
}

// Sync makes the installed mods match the items the player has subscribed to:
// it installs new ones, replaces old versions and removes the others. Call it
// before [manager.Open], with the same options. An item is a folder with a
// mod.json. The manager checks it as it checks any mod. An item that fails does
// not stop the others, and its old version stays. Without Steam nothing
// changes.
func Sync(client Items, o manager.Options) error {
	items, err := client.Items()
	if err != nil {
		return err
	}
	dir, err := o.Directory()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	s := &syncer{root: root, dir: dir, options: o, record: map[steam.ItemID]int64{}}
	data, err := root.ReadFile(recordName)
	if err == nil {
		err = json.Unmarshal(data, &s.record)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", recordName, err)
	}

	var failed []error
	wanted := map[steam.ItemID]bool{}
	for _, item := range items {
		if item.Off {
			continue
		}
		wanted[item.ID] = true
		if item.Installed {
			if err := s.install(item); err != nil {
				failed = append(failed, fmt.Errorf("Workshop item %d: %w", item.ID, err))
			}
		}
	}
	for id := range s.record {
		if !wanted[id] {
			if err := s.remove(id); err != nil {
				failed = append(failed, fmt.Errorf("Workshop item %d: %w", id, err))
			}
		}
	}
	return errors.Join(failed...)
}

type syncer struct {
	root    *os.Root
	dir     string
	options manager.Options
	record  map[steam.ItemID]int64 // when the installed version was made, 0 if it is not whole
}

func (s *syncer) save() error {
	data, err := json.MarshalIndent(s.record, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(filepath.Join(s.dir, recordName), append(data, '\n'))
}

func (s *syncer) install(item steam.Item) error {
	name := fmt.Sprint(uint64(item.ID))
	if filepath.Base(item.Folder) != name {
		return fmt.Errorf("unexpected folder %q", item.Folder)
	}
	_, err := s.root.Stat(name)
	there := err == nil
	made, ours := s.record[item.ID]
	switch {
	case there && !ours:
		return fmt.Errorf("the folder %s is not from the Workshop", name)
	case there && made == item.Updated.Unix():
		return nil
	}
	// The manager does not look into a folder with this ending.
	old := name + ".disabled"
	if there && made != 0 {
		if err := errors.Join(s.root.RemoveAll(old), s.root.Rename(name, old)); err != nil {
			return err
		}
	} else if err := s.root.RemoveAll(name); err != nil {
		return err
	}
	s.record[item.ID] = 0 // if the game ends now, the next Sync starts over
	if err := s.save(); err != nil {
		return err
	}
	if err := s.options.Install(item.Folder); err != nil {
		if there && made != 0 {
			s.record[item.ID] = made
			return errors.Join(err, s.root.Rename(old, name), s.save())
		}
		delete(s.record, item.ID)
		return errors.Join(err, s.save())
	}
	s.record[item.ID] = item.Updated.Unix()
	return errors.Join(s.save(), s.root.RemoveAll(old))
}

func (s *syncer) remove(id steam.ItemID) error {
	name := fmt.Sprint(uint64(id))
	if err := errors.Join(s.root.RemoveAll(name), s.root.RemoveAll(name+".disabled")); err != nil {
		return err
	}
	delete(s.record, id)
	return s.save()
}
