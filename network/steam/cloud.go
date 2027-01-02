package steam

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/trogonengine/trogon/foundation/core/online"
	"github.com/trogonengine/trogon/foundation/core/saves"
	"github.com/trogonengine/trogon/network/steam/internal/steamlib"
)

const (
	cloudPrefix = "saves/"
	cloudSuffix = ".save"
	// MaxCloudFile is the most bytes that Steam stores as one file. Keep
	// [saves.Config.MaxPayload] a megabyte below it.
	MaxCloudFile = 100 << 20
)

// Cloud returns Steam Cloud for [online.Config]. It keeps a file for each
// slot. Steam itself holds the files on the computer and sends them when the
// game ends, so it works without a connection too. Do not set up Auto-Cloud for the
// folder of the saves as well.
func (c *Client) Cloud() online.SaveCloud { return &cloud{client: c, known: map[string]cloudFile{}} }

type cloud struct {
	client *Client
	mu     sync.Mutex
	// known is by slot, to not read each file every time. Steam gives the
	// time of a file in whole seconds, so it cannot tell two writes of one
	// size apart: Upload forgets the slot.
	known map[string]cloudFile
}

type cloudFile struct {
	size     int32
	time     uint64
	revision string
}

func cloudName(slot string) string { return cloudPrefix + slot + cloudSuffix }

// Account implements [online.SaveCloud].
func (c *cloud) Account() string { return c.client.account() }

// on runs f on the thread if the cloud is on.
func (c *cloud) on(f func(lib *steamlib.Lib) error) error {
	var err error
	failed := c.client.do(func() {
		lib := c.client.lib
		if !lib.Call("RemoteStorage.IsCloudEnabledForAccount").Bool() || !lib.Call("RemoteStorage.IsCloudEnabledForApp").Bool() {
			err = fmt.Errorf("%w: Steam Cloud is switched off", online.ErrOffline)
			return
		}
		err = f(lib)
	})
	return cmp.Or(failed, err)
}

// stat returns the state of a slot's file, with size 0 if there is none.
func stat(lib *steamlib.Lib, slot string) cloudFile {
	name := cloudName(slot)
	if !lib.Call("RemoteStorage.FileExists", name).Bool() {
		return cloudFile{}
	}
	return cloudFile{size: int32(lib.Call("RemoteStorage.GetFileSize", name).Int()), time: lib.Call("RemoteStorage.GetFileTimestamp", name).Uint64()}
}

// List implements [online.SaveCloud].
func (c *cloud) List(ctx context.Context) ([]online.CloudSave, error) {
	var slots []string
	err := c.on(func(lib *steamlib.Lib) error {
		for i := range lib.Call("RemoteStorage.GetFileCount").Int() {
			var size int32
			name := lib.Call("RemoteStorage.GetFileNameAndSize", i, &size).Text()
			slot, ok := strings.CutPrefix(name, cloudPrefix)
			if slot, found := strings.CutSuffix(slot, cloudSuffix); ok && found {
				slots = append(slots, slot)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var list []online.CloudSave
	for _, slot := range slots {
		revision, err := c.revision(ctx, slot)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, online.ErrOffline) {
				return nil, fmt.Errorf("slot %s: %w", slot, err)
			}
			revision = unreadableRevision
		}
		if revision != "" {
			list = append(list, online.CloudSave{Slot: slot, Revision: revision})
		}
	}
	return list, nil
}

// damagedRevision stands for a file that is not a whole save. The syncer then
// asks the player instead of taking it for a missing one.
const damagedRevision = "damaged"

// unreadableRevision stands for a file that Steam fails to read. The syncer
// then fails to download it and goes on with the other slots.
const unreadableRevision = "unreadable"

// revision returns the revision of a slot, "" if it is empty. A file without
// bytes holds nothing to lose or ask about, so its slot is empty too.
func (c *cloud) revision(ctx context.Context, slot string) (string, error) {
	var now cloudFile
	if err := c.on(func(lib *steamlib.Lib) error { now = stat(lib, slot); return nil }); err != nil || now.size <= 0 {
		return "", err
	}
	c.mu.Lock()
	old := c.known[slot]
	c.mu.Unlock()
	if old.size == now.size && old.time == now.time {
		return old.revision, nil
	}
	data, err := c.Download(ctx, slot)
	if err != nil {
		return "", err
	}
	if now.revision, err = saves.Revision(data); err != nil || now.revision == "" {
		now.revision = damagedRevision
	}
	c.mu.Lock()
	c.known[slot] = now
	c.mu.Unlock()
	return now.revision, nil
}

// Download implements [online.SaveCloud].
func (c *cloud) Download(ctx context.Context, slot string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	lib := c.client.lib
	var size uint32
	if err := c.on(func(lib *steamlib.Lib) error {
		size = uint32(max(stat(lib, slot).size, 0))
		return nil
	}); err != nil {
		return nil, err
	}
	if size == 0 {
		return nil, saves.ErrMissing
	}
	var data []byte
	_, err := call(ctx, c.client.Session, func() uint64 {
		return lib.Call("RemoteStorage.FileReadAsync", cloudName(slot), uint32(0), size).Uint64()
	}, func(v steamlib.FileRead) error {
		if err := result(v.Result); err != nil {
			return err
		}
		data = make([]byte, v.Size)
		if !lib.Call("RemoteStorage.FileReadAsyncComplete", v.Call, data, v.Size).Bool() {
			return fmt.Errorf("%w: the file cannot be read", ErrRefused)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// expected fails unless the slot has the revision.
func (c *cloud) expected(ctx context.Context, slot, revision string) error {
	now, err := c.revision(ctx, slot)
	if err == nil && now != revision {
		err = saves.ErrChanged
	}
	return err
}

// Upload implements [online.SaveCloud].
func (c *cloud) Upload(ctx context.Context, slot, _ string, data []byte, replaces string) error {
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	if len(data) > MaxCloudFile {
		return fmt.Errorf("%w: %d bytes, the limit of Steam is %d", online.ErrFull, len(data), MaxCloudFile)
	}
	if err := c.expected(ctx, slot, replaces); err != nil {
		return err
	}
	if err := c.on(func(lib *steamlib.Lib) error {
		var total, left uint64
		if lib.Call("RemoteStorage.GetQuota", &total, &left).Bool() && uint64(len(data)) > left+uint64(max(stat(lib, slot).size, 0)) {
			return fmt.Errorf("%w: %d of %d bytes are left", online.ErrFull, left, total)
		}
		return nil
	}); err != nil {
		return err
	}
	defer func() { // after a failure too: the file may be written all the same
		c.mu.Lock()
		delete(c.known, slot)
		c.mu.Unlock()
	}()
	_, err := call(ctx, c.client.Session, func() uint64 {
		write := c.client.lib.Call("RemoteStorage.FileWriteAsync", cloudName(slot), data, uint32(len(data))).Uint64()
		c.client.writing[write] = data
		return write
	}, func(v steamlib.FileWritten) error { return result(v.Result) })
	if errors.Is(err, ResultLimitExceeded) {
		err = fmt.Errorf("%w: %w", online.ErrFull, err)
	}
	return err
}

// Delete implements [online.SaveCloud].
func (c *cloud) Delete(ctx context.Context, slot, revision string) error {
	if err := c.expected(ctx, slot, revision); err != nil {
		return err
	}
	return c.on(func(lib *steamlib.Lib) error {
		if !lib.Call("RemoteStorage.FileDelete", cloudName(slot)).Bool() {
			return fmt.Errorf("%w: the file cannot be deleted", ErrRefused)
		}
		return nil
	})
}
