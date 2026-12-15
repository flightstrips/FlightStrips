package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func listIDs(rows []Summary) []string {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids
}

// Keyset pages continue after a row, so a list that changes between pages
// never skips or repeats a row, including rows that share a start time.
func TestPostgresListBeforeFollowsTheListOrder(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	insert := func(id string, startedAt int64, owner string) {
		t.Helper()
		_, err := pool.Exec(ctx, `INSERT INTO controller_recordings(id,owner_cid,name,controller_callsign,started_at,captured_through)
            VALUES($1,$2,'Session','EKCH_TWR',$3,$3)`, id, owner, startedAt)
		require.NoError(t, err)
	}
	// Three rows share a start time; ids order them within it.
	insert("00000000-0000-4000-8000-000000000003", 3000, "1234567")
	insert("00000000-0000-4000-8000-00000000000b", 2000, "1234567")
	insert("00000000-0000-4000-8000-00000000000a", 2000, "1234567")
	insert("00000000-0000-4000-8000-00000000000c", 2000, "1234567")
	insert("00000000-0000-4000-8000-000000000001", 1000, "1234567")
	insert("00000000-0000-4000-8000-0000000000ff", 2000, "other")

	all, err := store.ListPage(ctx, "1234567", 100, 0)
	require.NoError(t, err)
	want := []string{
		"00000000-0000-4000-8000-000000000003",
		"00000000-0000-4000-8000-00000000000a",
		"00000000-0000-4000-8000-00000000000b",
		"00000000-0000-4000-8000-00000000000c",
		"00000000-0000-4000-8000-000000000001",
	}
	require.Equal(t, want, listIDs(all))

	// Paging one row at a time from each row reaches every later row exactly once.
	for i, row := range all {
		page, err := store.ListBefore(ctx, "1234567", 100, ListCursor{StartedAt: row.StartedAt, ID: row.ID})
		require.NoError(t, err)
		require.Equal(t, want[i+1:], listIDs(page), "after %s", row.ID)
	}
	page, err := store.ListBefore(ctx, "1234567", 2, ListCursor{StartedAt: 2000, ID: "00000000-0000-4000-8000-00000000000a"})
	require.NoError(t, err)
	require.Equal(t, want[2:4], listIDs(page))

	// A deleted cursor row is still a valid position: the page continues below it.
	_, err = pool.Exec(ctx, `DELETE FROM controller_recordings WHERE id=$1`, "00000000-0000-4000-8000-00000000000b")
	require.NoError(t, err)
	page, err = store.ListBefore(ctx, "1234567", 100, ListCursor{StartedAt: 2000, ID: "00000000-0000-4000-8000-00000000000b"})
	require.NoError(t, err)
	require.Equal(t, []string{"00000000-0000-4000-8000-00000000000c", "00000000-0000-4000-8000-000000000001"}, listIDs(page))

	// Over HTTP: before continues after the row; malformed or combined with an offset is refused.
	cursor := url.QueryEscape(fmt.Sprintf("%d,%s", int64(3000), "00000000-0000-4000-8000-000000000003"))
	response := request(t, store, "GET", "/recordings?limit=2&before="+cursor, "owner-token", "")
	require.Equal(t, 200, response.Code, response.Body.String())
	var listed struct{ Recordings []Summary }
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &listed))
	require.Equal(t, []string{"00000000-0000-4000-8000-00000000000a", "00000000-0000-4000-8000-00000000000c"}, listIDs(listed.Recordings))
	for _, bad := range []string{
		"before=3000",
		"before=abc,00000000-0000-4000-8000-000000000003",
		"before=3000,not-a-uuid",
		"before=3000,{00000000-0000-4000-8000-000000000003}",
		"before=" + cursor + "&before=" + cursor,
		"before=" + cursor + "&offset=5",
	} {
		response := request(t, store, "GET", "/recordings?"+bad, "owner-token", "")
		require.Equal(t, 400, response.Code, bad)
	}
	response = request(t, store, "GET", "/recordings?before="+cursor+"&offset=0", "owner-token", "")
	require.Equal(t, 200, response.Code)

	// An uppercase id is the same uuid: the page continues after it as after its lowercase form.
	upper := url.QueryEscape(fmt.Sprintf("%d,%s", int64(2000), "00000000-0000-4000-8000-00000000000A"))
	response = request(t, store, "GET", "/recordings?before="+upper, "owner-token", "")
	require.Equal(t, 200, response.Code, response.Body.String())
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &listed))
	require.Equal(t, []string{"00000000-0000-4000-8000-00000000000c", "00000000-0000-4000-8000-000000000001"}, listIDs(listed.Recordings))
}

// A store that cannot continue after a row says so instead of calling a valid
// cursor invalid.
func TestListBeforeWithoutKeysetStoreIsNotImplemented(t *testing.T) {
	cursor := url.QueryEscape("3000,00000000-0000-4000-8000-000000000003")
	response := request(t, &archiveStub{}, "GET", "/recordings?before="+cursor, "owner-token", "")
	require.Equal(t, 501, response.Code, response.Body.String())
}
