package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/trogonengine/worlds/life"
)

// Pineford owns a single campaign. Each client launches its own private
// stdio process. There is no listener, background ticker or frame loop.
type playerAgent struct {
	game     *game
	slot     string
	interval time.Duration
	nextMap  time.Time
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type action struct {
	Op     string `json:"op"`
	Ticks  *int   `json:"ticks"`
	Target string `json:"target"`
}

type object = map[string]any

func serve(g *game, slot string, fps int, in io.Reader, out io.Writer) error {
	a := playerAgent{game: g, slot: slot}
	if fps > 0 {
		a.interval = time.Second / time.Duration(fps)
	}
	lines := bufio.NewScanner(in) // 64 KiB maximum for a single request
	enc := json.NewEncoder(out)
	for lines.Scan() {
		reply := a.request(lines.Bytes())
		if reply != nil {
			if err := enc.Encode(reply); err != nil {
				return err
			}
		}
	}
	return lines.Err()
}

func (a *playerAgent) request(line []byte) object {
	var m request
	response := object{"jsonrpc": "2.0", "id": nil}
	reject := func(code int, message string) object {
		response["error"] = object{"code": code, "message": message}
		return response
	}
	if !json.Valid(line) {
		return reject(-32700, "invalid JSON")
	}
	if json.Unmarshal(line, &m) != nil || m.JSONRPC != "2.0" || m.Method == "" {
		return reject(-32600, "invalid request")
	}
	if len(m.ID) == 0 {
		return nil
	} // notifications cannot mutate the game
	if m.ID[0] != '"' {
		var n int64
		if string(m.ID) == "null" || json.Unmarshal(m.ID, &n) != nil {
			return reject(-32600, "expected a string or integer ID")
		}
	}
	response["id"] = m.ID
	switch m.Method {
	case "initialize":
		var hello struct{ ProtocolVersion string }
		_ = json.Unmarshal(m.Params, &hello)
		versions := []string{"2025-06-18", "2025-03-26", "2024-11-05"}
		if !slices.Contains(versions, hello.ProtocolVersion) {
			hello.ProtocolVersion = versions[0]
		}
		response["result"] = object{"protocolVersion": hello.ProtocolVersion, "serverInfo": object{"name": "pineford", "version": "1"}, "capabilities": object{"tools": object{}}}
	case "ping":
		response["result"] = object{}
	case "tools/list":
		ops := []string{"state", "step", "walk", "north", "south", "west", "east"}
		if a.game.options.Errands {
			ops = append(ops, "talk", "offer", "accept", "decline", "abandon")
		}
		if a.game.options.PersistentDrops {
			ops = append(ops, "select", "drop", "pickup")
		}
		if a.game.options.Routines {
			ops = append(ops, "alarm", "warn")
		}
		if a.game.options.Routines || a.game.options.Roaming || a.game.options.Errands {
			ops = append(ops, "wait", "close", "open")
		}
		if a.slot != "" {
			ops = append(ops, "save", "load")
		}
		if a.interval > 0 {
			ops = append(ops, "map")
		}
		schema := object{"type": "object", "additionalProperties": false, "required": []string{"op"}, "properties": object{
			"op":     object{"type": "string", "enum": ops},
			"ticks":  object{"type": "integer", "minimum": 1, "maximum": 36000, "description": "Fixed updates for step only. Default 1."},
			"target": object{"type": "string", "description": "Landmark or resident ID for walk. Landmark name for close or open."},
		}}
		const description = "Read state first. Step advances ticks at 60 per second. Walk follows roads to a target's current cell. " +
			"Close or open controls a landmark gate. Talk accepts or delivers a letter. Use offer to preview, then accept or decline. " +
			"Abandon returns an active letter. Select switches tools. Pick up landed items with pickup. " +
			"Warn alerts nearby residents, alarm alerts everyone. Wait advances four hours. Map returns a north-up PNG. Save and load use the launch slot."
		response["result"] = object{"tools": []object{{"name": "pineford", "description": description, "inputSchema": schema}}}
	case "tools/call":
		var p struct {
			Name      string
			Arguments json.RawMessage
		}
		if json.Unmarshal(m.Params, &p) != nil || p.Name != "pineford" {
			return reject(-32602, "expected pineford tool")
		}
		var cmd action
		dec := json.NewDecoder(bytes.NewReader(p.Arguments))
		dec.DisallowUnknownFields()
		if dec.Decode(&cmd) != nil || cmd.Op == "" {
			return reject(-32602, "invalid pineford arguments")
		}
		part, err := a.perform(cmd)
		if err != nil {
			response["result"] = object{"isError": true, "content": []object{{"type": "text", "text": err.Error()}}}
		} else {
			response["result"] = object{"content": []object{part}}
		}
	default:
		return reject(-32601, "unknown method")
	}
	return response
}

func (a *playerAgent) perform(cmd action) (object, error) {
	if (cmd.Op != "step" && cmd.Ticks != nil) || (cmd.Op != "walk" && cmd.Op != "close" && cmd.Op != "open" && cmd.Target != "") {
		return nil, errors.New("ticks applies to step and target applies to walk, close or open")
	}
	g := a.game
	switch cmd.Op {
	case "state":
	case "save", "load":
		if a.slot == "" {
			return nil, errors.New("launch with an explicit -slot")
		}
		if cmd.Op == "save" {
			if err := g.save(a.slot); err != nil {
				return nil, err
			}
		} else if err := g.load(a.slot); err != nil {
			return nil, err
		}
	case "map":
		if a.interval == 0 {
			return nil, errors.New("map disabled")
		}
		now := time.Now()
		if now.Before(a.nextMap) {
			return nil, errors.New("map rate limit")
		}
		a.nextMap = now.Add(a.interval)
		return g.mapImage()
	case "step":
		ticks := 1
		if cmd.Ticks != nil {
			ticks = *cmd.Ticks
		}
		if ticks < 1 || ticks > 36000 {
			return nil, errors.New("step accepts 1..36000 ticks")
		}
		for range ticks {
			g.tick(0, 0)
		}
	case "open", "close":
		if !g.options.Routines && !g.options.Roaming && !g.options.Errands {
			return nil, errors.New("gates require residents")
		}
		l, ok := g.net.Landmark(cmd.Target)
		if !ok {
			return nil, errors.New("expected landmark name")
		}
		if err := g.town.SetRoadBlocked(l.Cell, cmd.Op == "close"); err != nil {
			return nil, err
		}
	case "walk":
		if err := g.walkTo(cmd.Target); err != nil {
			return nil, err
		}
	case "north", "south", "east", "west":
		delta := map[string]cell{"north": {Z: -1}, "south": {Z: 1}, "east": {X: 1}, "west": {X: -1}}[cmd.Op]
		if !g.moveOne(delta) {
			return nil, errors.New("movement blocked")
		}
	default:
		if err := g.agentAction(cmd.Op); err != nil {
			return nil, err
		}
	}
	return g.observation()
}

func (g *game) agentAction(op string) error {
	switch {
	case op == "offer" && g.options.Errands:
		return g.offer()
	case (op == "accept" || op == "decline") && g.options.Errands:
		return g.decide(op == "accept")
	case op == "abandon" && g.options.Errands:
		return g.abandon()
	case op == "warn" && g.options.Routines:
		g.warnNearby()
	case op == "talk" && g.options.Errands:
		g.talk()
	case op == "select" && g.options.PersistentDrops:
		g.selected = (g.selected + 1) % len(tools)
	case op == "drop" && g.options.PersistentDrops:
		g.drop()
	case op == "pickup" && g.options.PersistentDrops:
		g.pickup()
	case op == "alarm" && g.options.Routines:
		g.alarm()
	case op == "wait" && (g.options.Routines || g.options.Roaming || g.options.Errands):
		g.wait()
	default:
		return errors.New("unknown or disabled operation")
	}
	return nil
}

func (g *game) moveOne(d cell) bool {
	for g.walking > 0 {
		g.tick(0, 0)
	}
	before := g.player
	g.tick(d.X, d.Z)
	for g.walking > 0 {
		g.tick(0, 0)
	}
	return g.player != before
}

func (g *game) walkTo(target string) error {
	place, ok := g.net.Landmark(target)
	to := place.Cell
	if !ok {
		actor, found := g.town.Lookup(target)
		if !found {
			return errors.New("unknown landmark or resident")
		}
		to = actor.Position
	}
	path := g.town.Route(g.player, to)
	if len(path) == 0 {
		return errors.New("no road from the current cell")
	}
	for _, next := range path[1:] {
		if !g.moveOne(cell{X: next.X - g.player.X, Z: next.Z - g.player.Z}) {
			return errors.New("road blocked")
		}
	}
	return nil
}

func (g *game) observation() (object, error) {
	encoded, err := g.encode()
	if err != nil {
		return nil, err
	}
	residents := make([]life.Actor, 0, len(cast))
	for _, r := range cast {
		if a, ok := g.town.Lookup(r.ID); ok {
			residents = append(residents, a)
		}
	}
	items := make([]life.Item, 0, len(tools))
	for _, id := range tools {
		if it, ok := g.town.FindItem(id); ok {
			items = append(items, it)
		}
	}
	var closed []string
	for _, l := range g.net.Landmarks {
		if g.town.RoadBlocked(l.Cell) {
			closed = append(closed, l.Name)
		}
	}
	state := object{"closed": closed, "seed": g.net.Seed, "options": g.options, "player": g.player, "seconds": g.town.Time(),
		"landmarks": g.net.Landmarks, "residents": residents, "items": items, "errands": g.town.Errands(),
		"coins": g.rewards, "save_sha256": fmt.Sprintf("%x", sha256.Sum256(encoded))}
	if g.options.PersistentDrops {
		state["selected"] = tools[g.selected]
	}
	if g.options.Errands {
		state["offer"] = g.pending
		state["journal"] = g.journal
	}
	if g.ttl > 0 {
		state["message"] = g.message
	}
	raw, err := json.Marshal(state)
	return object{"type": "text", "text": string(raw)}, err
}
