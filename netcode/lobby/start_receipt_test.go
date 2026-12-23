package lobby

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/trogonengine/trogon/netcode"
)

func TestSQLRecoverStart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "receipt.db")
	checkStartReceipt(t, func() *Cluster { return sqlHost(t, file) })
}

func TestPostgresRecoverStart(t *testing.T) {
	dsn := os.Getenv("TROGON_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("no test PostgreSQL configured")
	}
	pool := fmt.Sprintf("trogon-test-%d-%d", os.Getpid(), time.Now().UnixNano())
	var dbs []*sql.DB
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if len(dbs) > 0 {
			last := dbs[len(dbs)-1]
			for _, query := range []string{`DELETE FROM trogon_lobby_starts WHERE pool=$1`, `DELETE FROM trogon_lobby WHERE pool=$1`} {
				if _, err := last.ExecContext(ctx, query, pool); err != nil {
					t.Error(err)
				}
			}
		}
		for _, db := range dbs {
			db.Close()
		}
	})
	checkStartReceipt(t, func() *Cluster {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			t.Fatal(err)
		}
		dbs = append(dbs, db)
		host, err := NewSQLCluster(t.Context(), db, pool, 32)
		if err != nil {
			t.Fatal(err)
		}
		return host
	})
}

func checkStartReceipt(t *testing.T, newHost func() *Cluster) {
	t.Helper()
	ctx := t.Context()
	a, b := newHost(), newHost()
	q := Queue{Region: "fortaleza", MinPlayers: 2, MaxPlayers: 8}
	owner, server := netcode.PublicKey{1}, netcode.PublicKey{77}
	r, err := a.FindOrCreate(ctx, owner, q)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for j := 2; j <= 8; j++ {
		wg.Go(func() {
			host := []*Cluster{a, b}[j%2]
			got, err := host.FindOrCreate(ctx, netcode.PublicKey{byte(j)}, q)
			if err != nil || got.ID != r.ID {
				t.Error(err, got)
			}
		})
	}
	wg.Wait()
	want := []netcode.PublicKey{server}
	r, err = b.Room(ctx, q, r.ID)
	if err != nil || len(r.Members) != 8 {
		t.Fatal(err, r)
	}
	for _, m := range r.Members {
		want = append(want, m.Key)
		if _, err := b.SetReady(ctx, q, r.ID, m.Key, true); err != nil {
			t.Fatal(err)
		}
	}
	var starts [2]error
	for i, h := range []*Cluster{a, b} {
		wg.Go(func() { _, starts[i] = h.Start(ctx, q, r.ID, owner, server) })
	}
	wg.Wait()
	if !(starts[0] == nil && errors.Is(starts[1], ErrNoRoom) || starts[1] == nil && errors.Is(starts[0], ErrNoRoom)) {
		t.Fatal(starts)
	}
	// Discard both replies and every connection that performed the start.
	a.shared.db.Close()
	b.shared.db.Close()
	backup := newHost()
	if _, err := backup.Room(ctx, q, r.ID); !errors.Is(err, ErrNoRoom) {
		t.Fatal("resurrected room", err)
	}
	if _, err := backup.RecoverStart(ctx, q, r.ID, netcode.PublicKey{3}, server); !errors.Is(err, ErrNoRoom) {
		t.Fatal("wrong owner", err)
	}
	if err := backup.ConfirmStart(ctx, q, r.ID, owner, netcode.PublicKey{99}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := backup.RecoverStart(ctx, q, r.ID, owner, server)
		if err != nil || !slices.Equal(got.Keys, want) || got.Match != q.Match {
			t.Fatal("lost roster", got, err)
		}
	}
	if err := backup.ConfirmStart(ctx, q, r.ID, owner, server); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.RecoverStart(ctx, q, r.ID, owner, server); !errors.Is(err, ErrNoRoom) {
		t.Fatal("receipt survived confirmation", err)
	}
}

func TestSQLStartRollbackAndExpiry(t *testing.T) {
	ctx := t.Context()
	c := sqlHost(t, filepath.Join(t.TempDir(), "rollback.db"))
	now := time.Now()
	c.shared.now = func() time.Time { return now }
	q := Queue{MinPlayers: 1, MaxPlayers: 2}
	owner := netcode.PublicKey{1}
	r, err := c.Create(ctx, owner, q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.SetReady(ctx, q, r.ID, owner, true); err != nil {
		t.Fatal(err)
	}
	db := c.shared.db
	if _, err = db.ExecContext(ctx, `CREATE TRIGGER fail_receipt BEFORE INSERT ON trogon_lobby_starts BEGIN SELECT RAISE(ABORT,'disk error'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Start(ctx, q, r.ID, owner, netcode.PublicKey{}); err == nil {
		t.Fatal("expected failed receipt")
	}
	if _, err = db.ExecContext(ctx, `DROP TRIGGER fail_receipt`); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Start(ctx, q, r.ID, owner, netcode.PublicKey{}); err != nil {
		t.Fatal("room was consumed on error", err)
	}
	now = now.Add(StartRetention)
	if _, err = c.RecoverStart(ctx, q, r.ID, owner, netcode.PublicKey{}); !errors.Is(err, ErrNoRoom) {
		t.Fatal(err)
	}
}
