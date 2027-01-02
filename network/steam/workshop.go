package steam

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/trogonengine/trogon/network/steam/internal/steamlib"
)

// ItemID is an item in the Workshop.
type ItemID uint64

// Item is a Workshop item that the player has subscribed to.
type Item struct {
	ID        ItemID
	Installed bool
	Outdated  bool      // a newer version is not here yet
	Off       bool      // the player has switched it off in Steam
	Folder    string    // its files, if installed. Do not change them
	Size      uint64    // in bytes
	Updated   time.Time // when this version was made
}

// Items lists the items the player has subscribed to.
func (c *Client) Items() ([]Item, error) {
	var list []Item
	err := c.do(func() {
		ids := make([]uint64, c.lib.Call("UGC.GetNumSubscribedItems", true).Uint32())
		n := c.lib.Call("UGC.GetSubscribedItems", ids, uint32(len(ids)), true).Uint32()
		for _, id := range ids[:min(int(n), len(ids))] {
			state := c.lib.Call("UGC.GetItemState", id).Uint32()
			item := Item{ID: ItemID(id), Outdated: state&8 != 0, Off: state&64 != 0}
			folder, updated := make([]byte, 4096), uint32(0)
			if state&4 != 0 && c.lib.Call("UGC.GetItemInstallInfo", id, &item.Size, folder, uint32(len(folder)), &updated).Bool() {
				item.Installed, item.Folder, item.Updated = true, steamlib.Text(folder), unixTime(updated)
			}
			list = append(list, item)
		}
	})
	return list, err
}

// Subscribe adds an item to the player's. [ItemInstalled] comes once it is
// here.
func (c *Client) Subscribe(ctx context.Context, item ItemID) error {
	return c.subscribe(ctx, "UGC.SubscribeItem", item)
}

// Unsubscribe removes an item. Its files go when the game ends.
func (c *Client) Unsubscribe(ctx context.Context, item ItemID) error {
	return c.subscribe(ctx, "UGC.UnsubscribeItem", item)
}

func (c *Client) subscribe(ctx context.Context, name string, item ItemID) error {
	r, err := call[steamlib.ItemResult](ctx, c.Session, func() uint64 { return c.lib.Call(name, uint64(item)).Uint64() }, nil)
	if err != nil {
		return err
	}
	return result(r.Result)
}

// DownloadItem fetches an item or its update now, before other downloads.
// [ItemDownloaded] reports the end.
func (c *Client) DownloadItem(item ItemID) error {
	return c.ask("UGC.DownloadItem", uint64(item), true)
}

// ItemProgress returns the bytes of an item that have arrived.
func (c *Client) ItemProgress(item ItemID) (done, total uint64) {
	_ = c.do(func() { c.lib.Call("UGC.GetItemDownloadInfo", uint64(item), &done, &total) })
	return done, total
}

// ItemOrder is how found items are sorted.
type ItemOrder int32

// The orders.
const (
	ByVotes  ItemOrder = 0
	ByDate   ItemOrder = 1
	ByTrend  ItemOrder = 3
	BySearch ItemOrder = 11 // how well they match Text
	ByUpdate ItemOrder = 19
)

// ItemSearch says which items to find.
type ItemSearch struct {
	Text  string
	Tags  []string // the item has all of them
	Order ItemOrder
	Page  int // from 1, with 50 items each; zero means 1
}

// ItemInfo describes an item in the Workshop.
type ItemInfo struct {
	ID                 ItemID
	Title, Description string
	Author             ID
	Tags               []string
	Created, Updated   time.Time
	Size               uint64
	VotesUp, VotesDown int
	Score              float32 // from 0 to 1
}

// FindItems searches the game's Workshop. total counts all pages. Titles and
// descriptions are written by players.
func (c *Client) FindItems(ctx context.Context, search ItemSearch) (list []ItemInfo, total int, err error) {
	var query uint64
	r, err := call(ctx, c.Session, func() uint64 {
		app := uint32(c.app)
		query = c.lib.Call("UGC.CreateQueryAllUGCRequestPage", int(search.Order), 0, app, app, uint32(max(search.Page, 1))).Uint64()
		if search.Text != "" {
			c.lib.Call("UGC.SetSearchText", query, search.Text)
		}
		for _, tag := range search.Tags {
			c.lib.Call("UGC.AddRequiredTag", query, tag)
		}
		return c.lib.Call("UGC.SendQueryUGCRequest", query).Uint64()
	}, func(v steamlib.ItemQuery) error {
		if err := result(v.Result); err != nil {
			return err
		}
		for i := range v.Count {
			data := make([]byte, steamlib.Size[steamlib.ItemDetails]())
			if !c.lib.Call("UGC.GetQueryUGCResult", query, i, data).Bool() {
				return ErrRefused
			}
			d, err := steamlib.Decode[steamlib.ItemDetails](data)
			if err != nil {
				return err
			}
			if Result(d.Result) != resultOK {
				continue // deleted meanwhile, for example
			}
			info := ItemInfo{
				ID: ItemID(d.Item), Title: steamlib.Text(d.Title[:]), Description: steamlib.Text(d.Description[:]),
				Author: ID(d.Owner), Created: unixTime(d.Created), Updated: unixTime(d.Updated), Size: d.Size,
				VotesUp: int(d.VotesUp), VotesDown: int(d.VotesDown), Score: d.Score,
			}
			if tags := steamlib.Text(d.Tags[:]); tags != "" {
				info.Tags = strings.Split(tags, ",")
			}
			list = append(list, info)
		}
		return nil
	})
	_ = c.tell("UGC.ReleaseQueryUGCRequest", query)
	if err != nil {
		return nil, 0, err
	}
	return list, int(r.Total), nil
}

// Visibility says who can see an item.
type Visibility int32

// The visibilities.
const (
	VisiblePublic Visibility = iota
	VisibleFriends
	VisiblePrivate
	VisibleUnlisted // to everybody with the link
)

// Publication is an item to upload.
type Publication struct {
	ID          ItemID // of the item to update, or 0 for a new one
	Title       string
	Description string
	Tags        []string
	Visibility  Visibility
	Folder      string // all files in it are uploaded
	Preview     string // a JPG, PNG or GIF file of less than 1 MB
	Note        string // what has changed
}

// ErrAgreement reports that an item was uploaded but stays hidden until the
// player accepts the Workshop's terms: open steam://url/CommunityFilePage/
// with the item's ID.
var ErrAgreement = errors.New("steam: the player has to accept the terms of the Workshop")

// Publish uploads an item. It can take minutes, so give ctx enough time. It returns
// the ID of a new item also with most errors: try again with it, to not make
// another one. Ask the player first, as others can see the item.
func (c *Client) Publish(ctx context.Context, p Publication) (ItemID, error) {
	if p.Title == "" || p.Folder == "" {
		return p.ID, errors.New("steam: an item needs a title and a folder")
	}
	var err error
	for _, path := range []*string{&p.Folder, &p.Preview} {
		if *path != "" {
			if *path, err = filepath.Abs(*path); err != nil {
				return p.ID, err
			}
		}
	}
	if p.ID == 0 {
		made, err := call[steamlib.ItemCreated](ctx, c.Session, func() uint64 {
			return c.lib.Call("UGC.CreateItem", uint32(c.app), 0).Uint64()
		}, nil)
		if err == nil {
			err = result(made.Result)
		}
		if err != nil {
			return 0, err
		}
		p.ID = ItemID(made.Item)
	}
	var refused error
	sent, err := call[steamlib.ItemSubmitted](ctx, c.Session, func() uint64 {
		update := c.lib.Call("UGC.StartItemUpdate", uint32(c.app), uint64(p.ID)).Uint64()
		set := func(what, name string, args ...any) {
			if refused == nil && !c.lib.Call(name, append([]any{update}, args...)...).Bool() {
				refused = fmt.Errorf("%w: the %s of the item", ErrRefused, what)
			}
		}
		set("title", "UGC.SetItemTitle", p.Title)
		set("description", "UGC.SetItemDescription", p.Description)
		set("visibility", "UGC.SetItemVisibility", int(p.Visibility))
		set("tags", "UGC.SetItemTags", steamlib.Strings(p.Tags), false)
		set("folder", "UGC.SetItemContent", p.Folder)
		if p.Preview != "" {
			set("preview", "UGC.SetItemPreview", p.Preview)
		}
		if refused != nil {
			return 0
		}
		return c.lib.Call("UGC.SubmitItemUpdate", update, p.Note).Uint64()
	}, nil)
	switch {
	case refused != nil:
		return p.ID, refused
	case err != nil:
		return p.ID, err
	case Result(sent.Result) != resultOK:
		return p.ID, Result(sent.Result)
	case sent.Agreement:
		return p.ID, ErrAgreement
	}
	return p.ID, nil
}
