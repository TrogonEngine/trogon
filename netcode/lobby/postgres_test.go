package lobby

import (
	"context"
	"database/sql"
	"fmt"
	"os"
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
