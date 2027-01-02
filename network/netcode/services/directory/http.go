package directory

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"

	"github.com/trogonengine/trogon/network/netcode/online"
)

// A fully escaped listing with maximal labels takes less than 2 KiB.
const maxBytes = MaxServers * 2048

var (
	ErrFilter   = errors.New("directory: invalid server filter")
	ErrResponse = errors.New("directory: invalid server list")
)

// Encode match IDs as decimal strings so browsers keep all 64 bits. Missing
// IDs and player counts must be distinguishable from explicit zeroes.
type listing struct {
	Name     string         `json:"name"`
	Region   string         `json:"region"`
	Addr     netip.AddrPort `json:"addr"`
	Key      string         `json:"key"`
	Build    *uint64        `json:"build,string"`
	Rules    *uint64        `json:"rules,string"`
	Content  *uint64        `json:"content,string"`
	Players  *int           `json:"players"`
	Capacity int            `json:"capacity"`
}

// ServeHTTP serves only GET /servers. The URL must give decimal build,
// rules and content IDs. Optional region and open=1 narrow the list.
func (d *Directory) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path != "/servers" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	filter, err := parseFilter(r.URL.RawQuery)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rows := make([]listing, 0)
	for _, s := range d.List(filter) {
		rows = append(rows, listing{
			Name: s.Name, Region: s.Region, Addr: s.Addr, Key: s.Key.String(),
			Build: &s.Match.Build, Rules: &s.Match.Rules, Content: &s.Match.Content,
			Players: &s.Players, Capacity: s.Capacity,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(rows)
}

func parseFilter(query string) (Filter, error) {
	if len(query) > 512 {
		return Filter{}, ErrFilter
	}
	q, err := url.ParseQuery(query)
	if err != nil {
		return Filter{}, ErrFilter
	}
	for k, values := range q {
		if len(values) != 1 {
			return Filter{}, ErrFilter
		}
		switch k {
		case "build", "rules", "content", "region", "open":
		default:
			return Filter{}, ErrFilter
		}
	}
	f := Filter{Region: q.Get("region"), OpenOnly: q.Get("open") == "1"}
	if !validLabel(f.Region, 64) || q.Has("open") && !f.OpenOnly && q.Get("open") != "0" {
		return Filter{}, ErrFilter
	}
	for name, id := range map[string]*uint64{
		"build": &f.Match.Build, "rules": &f.Match.Rules, "content": &f.Match.Content,
	} {
		*id, err = strconv.ParseUint(q.Get(name), 10, 64)
		if err != nil {
			return Filter{}, ErrFilter
		}
	}
	return f, nil
}

// Client reads a single configured directory and never dials a game server.
type Client struct {
	// URL is the base HTTP(S) URL. The client appends /servers.
	URL string
	// HTTP is optional. The default client times out after five seconds.
	HTTP *http.Client
}

// List fetches one bounded snapshot. Invalid or incompatible entries reject
// the entire response. The directory can change before the player connects.
func (c Client) List(ctx context.Context, f Filter) ([]Server, error) {
	if !validLabel(f.Region, 64) {
		return nil, ErrFilter
	}
	u, err := url.Parse(c.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("directory: expected an HTTP(S) base URL")
	}
	u = u.JoinPath("servers")
	q := make(url.Values)
	q.Set("build", strconv.FormatUint(f.Match.Build, 10))
	q.Set("rules", strconv.FormatUint(f.Match.Rules, 10))
	q.Set("content", strconv.FormatUint(f.Match.Content, 10))
	if f.Region != "" {
		q.Set("region", f.Region)
	}
	if f.OpenOnly {
		q.Set("open", "1")
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("directory: HTTP status %d", resp.StatusCode)
	}
	typ, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" || resp.ContentLength > maxBytes {
		return nil, ErrResponse
	}
	return readListings(resp.Body, f)
}

func readListings(body io.Reader, filter Filter) ([]Server, error) {
	limited := &io.LimitedReader{R: body, N: maxBytes + 1}
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	if token, err := dec.Token(); err != nil || token != json.Delim('[') {
		return nil, ErrResponse
	}
	servers := make([]Server, 0)
	seen := make(map[netip.AddrPort]bool)
	for dec.More() {
		var row listing
		if len(servers) >= MaxServers || dec.Decode(&row) != nil ||
			row.Build == nil || row.Rules == nil || row.Content == nil || row.Players == nil {
			return nil, ErrResponse
		}
		s := Server{
			Name: row.Name, Region: row.Region, Addr: row.Addr,
			Match:   online.Match{Build: *row.Build, Rules: *row.Rules, Content: *row.Content},
			Players: *row.Players, Capacity: row.Capacity,
		}
		if len(row.Key) != hex.EncodedLen(len(s.Key)) {
			return nil, ErrResponse
		}
		if _, err := hex.Decode(s.Key[:], []byte(row.Key)); err != nil || !s.valid() ||
			s.Addr.Addr().Is4In6() || !filter.includes(s) || seen[s.Addr] {
			return nil, ErrResponse
		}
		seen[s.Addr] = true
		servers = append(servers, s)
	}
	if token, err := dec.Token(); err != nil || token != json.Delim(']') {
		return nil, ErrResponse
	}
	if _, err := dec.Token(); err != io.EOF || limited.N <= 0 {
		return nil, ErrResponse
	}
	sortServers(servers)
	return servers, nil
}
