package lobby

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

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
			for _, query := range []string{`DELETE FROM trogon_lobby_starts WHERE pool=$1`, `DELETE FROM trogon_lobby_leases WHERE pool=$1`, `DELETE FROM trogon_lobby WHERE pool=$1`} {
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

// TestPostgresStartTogether starts several servers at once on a database
// without tables, in a schema of its own each round.
func TestPostgresStartTogether(t *testing.T) {
	dsn := os.Getenv("TROGON_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("no test PostgreSQL configured")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	for round := range 20 {
		schema := fmt.Sprintf("trogon_test_%d_%d_%d", os.Getpid(), time.Now().UnixNano(), round)
		if _, err := admin.ExecContext(t.Context(), "CREATE SCHEMA "+schema); err != nil {
			t.Fatal(err)
		}
		scoped := dsn + " search_path=" + schema
		if strings.Contains(dsn, "://") {
			u, err := url.Parse(dsn)
			if err != nil {
				t.Fatal(err)
			}
			q := u.Query()
			q.Set("search_path", schema)
			u.RawQuery = q.Encode()
			scoped = u.String()
		}
		dbs, errs := make([]*sql.DB, 8), make([]error, 8)
		for i := range dbs {
			if dbs[i], err = sql.Open("postgres", scoped); err != nil {
				t.Fatal(err)
			}
			if err := dbs[i].PingContext(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		var wg sync.WaitGroup
		for i, db := range dbs {
			wg.Go(func() { _, errs[i] = NewSQLCluster(t.Context(), db, "together", 32) })
		}
		wg.Wait()
		for _, db := range dbs {
			db.Close()
		}
		if _, err := admin.ExecContext(t.Context(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
		if err := errors.Join(errs...); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
	}
}
