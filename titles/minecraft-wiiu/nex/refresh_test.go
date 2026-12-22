package nex

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "github.com/lib/pq"
)

func TestRefreshBridged(t *testing.T) {
	dsn := os.Getenv("MC_TEST_PG")
	if dsn == "" {
		t.Skip("set MC_TEST_PG for the temporary PostgreSQL table test")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TEMP TABLE trial (id bigint, host_pid numeric, owner_pid numeric, registered boolean, participants numeric[],max_participants int);
 INSERT INTO trial VALUES (1,9,9,false,'{}',8)`)
	if err != nil {
		t.Fatal(err)
	}
	update := strings.Replace(refreshBridged, "matchmaking.gatherings", "pg_temp.trial", 1)
	check := func(host int, want string) {
		t.Helper()
		var roster string
		if err := db.QueryRow(update+" RETURNING participants::text", 1, 8, host).Scan(&roster); err != nil || roster != want {
			t.Fatalf("got %q want %q err %v", roster, want, err)
		}
	}
	check(9, "{9}")
	if _, err = db.Exec("UPDATE trial SET participants='{9,11}'"); err != nil {
		t.Fatal(err)
	}
	check(9, "{9,11}")
	check(10, "{10}")
}
