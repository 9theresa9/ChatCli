package chat

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func mustSearch(t *testing.T, args string) *Search {
	t.Helper()
	q, err := ParseSearch(args)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestSearchFilters(t *testing.T) {
	for _, bad := range []string{"", "  ", "from:", "scope:private", "scope:archive x", "page:0 x", "page:9999999999999999999 x", "from:\"missing quote", "before:2026-02-29", "after:2027-02-01 before:2027-01-01", "from:a from:b"} {
		if _, err := ParseSearch(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
	start := time.Date(2026, 6, 12, 0, 0, 0, 0, time.Local)
	id := testNode(t).Self()
	q := mustSearch(t, "MIXED 世界 after:2026-06-12 before:2026-06-12 from:\"Alice Cooper\"")
	for i, at := range []int64{0, start.UnixMilli() - 1, start.UnixMilli(), start.AddDate(0, 0, 1).UnixMilli() - 1, start.AddDate(0, 0, 1).UnixMilli()} {
		q.consider(SearchHit{Number: i, Text: "Some Mixed 世界", At: at}, id, "alice cooper", "", false)
	}
	if len(q.Hits) != 2 || q.Hits[0].Number != 3 || q.Hits[1].Number != 2 {
		t.Fatal(q.Hits)
	}
	q = mustSearch(t, "after:2026-06-12T09:00:00+08:00 before:2026-06-12T01:00:00Z")
	at := time.Date(2026, 6, 12, 1, 0, 0, 0, time.UTC).UnixMilli()
	for _, v := range []int64{at - 1, at, at + 1} {
		q.consider(SearchHit{At: v}, id, "", "", true)
	}
	if len(q.Hits) != 1 || q.Hits[0].At != at {
		t.Fatal("RFC3339 boundary")
	}
	q = mustSearch(t, "needle")
	q.consider(SearchHit{Text: strings.Repeat("猫", 100) + " NEEDLE"}, id, "", "", true)
	if len(q.Hits) != 1 || !strings.Contains(q.Hits[0].Text, "NEEDLE") {
		t.Fatal("match omitted from excerpt")
	}
}

func TestPrivateSearchScopes(t *testing.T) {
	n := mailNode(t, t.TempDir(), "mine")
	a, b := testNode(t).Self(), testNode(t).Self()
	for _, id := range []string{a, b} {
		n.Trust(id, "buddy")
		n.mu.Lock()
		err := n.remember(id, true)
		n.mu.Unlock()
		checkRoom(t, err)
		checkRoom(t, n.saveDirect(id, directMessage{ID: randomID(), Text: "Plan 西湖", Name: "Alice", At: 1000}, false))
	}
	if !n.SelectPeer(a) || n.Send("another plan") != "" {
		t.Fatal("setup")
	}
	before := n.Revision()
	for _, tc := range []struct {
		query string
		count int
	}{
		{"pLaN", 2}, {"西湖 from:buddy", 1}, {"scope:private from:alice plan", 2},
		{"scope:private from:" + b, 1}, {"from:me", 1}, {"from:" + b, 0}, {"absent", 0},
		{"scope:private before:1970-01-01T00:00:02Z", 2}, {"scope:private page:2 plan", 0},
	} {
		q := mustSearch(t, tc.query)
		if err := n.Search(q); err != nil || len(q.Hits) != tc.count {
			t.Errorf("%s: %v %v", tc.query, q.Hits, err)
		}
	}
	if n.Focus() != a || n.Revision() != before || n.Chats()[0].Unread != 1 {
		t.Fatal("search mutated a conversation")
	}
	if n.Forget(b) != "Removed" {
		t.Fatal("revoke")
	}
	q := mustSearch(t, "scope:private from:alice")
	if err := n.Search(q); err != nil || len(q.Hits) != 1 {
		t.Fatal("revoked history returned")
	}
	n.Close()
	if err := n.Search(q); !errors.Is(err, ErrHistoryLocked) {
		t.Fatal(err)
	}
	sim := testNode(t)
	if err := sim.Search(q); !errors.Is(err, ErrHistoryLocked) {
		t.Fatal(err)
	}
	if _, err := sim.Reply(1, "x"); !errors.Is(err, ErrHistoryLocked) {
		t.Fatal(err)
	}
}

func TestRoomSearchPages(t *testing.T) {
	r, err := OpenRoom(t.TempDir(), []byte("test password"), true, 1)
	checkRoom(t, err)
	defer r.Close()
	checkRoom(t, r.Create("sample"))
	checkRoom(t, r.Send("Lee: oldest"))
	for i := 0; i < searchLimit+1; i++ {
		checkRoom(t, r.Send(RoomText("Lee", "note "+strings.Repeat("猫", 120))))
	}
	q := mustSearch(t, "note from:lee")
	checkRoom(t, r.Search(q, 3))
	if !q.Truncated || len(q.Hits) != searchLimit || q.Hits[0].Conversation != "room 3" || !strings.HasSuffix(q.Hits[0].Text, "…") {
		t.Fatal(q.Hits)
	}
	q = mustSearch(t, "oldest page:2")
	if start, end := q.window(searchWindow + 1); start != 0 || end != 1 || q.Older {
		t.Fatal("older window", start, end)
	}
	q = mustSearch(t, "oldest")
	if start, end := q.window(searchWindow + 1); start != 1 || end != searchWindow+1 || !q.Older {
		t.Fatal("newer window", start, end)
	}
	checkRoom(t, r.Close())
	if err := r.Search(q, 3); err != ErrHistoryLocked {
		t.Fatal("searched locked room")
	}
}

func TestSearchContinuationAcrossContacts(t *testing.T) {
	n := mailNode(t, t.TempDir(), "mine")
	ids := []string{testNode(t).Self(), testNode(t).Self()}
	for _, id := range ids {
		n.Trust(id, "buddy")
		n.mu.Lock()
		err := n.remember(id, true)
		n.mu.Unlock()
		checkRoom(t, err)
		for range 11 {
			checkRoom(t, n.saveDirect(id, directMessage{ID: randomID(), Text: "needle", At: 1000}, false))
		}
	}
	q := mustSearch(t, "scope:private needle")
	seen := map[searchKey]bool{}
	var prev searchKey
	for page := 1; q != nil; page++ {
		if len(q.Hits) != 0 || page > 3 {
			t.Fatal("retained results or non-advancing cursor")
		}
		checkRoom(t, n.Search(q))
		if len(q.Hits) > searchLimit {
			t.Fatal("unbounded")
		}
		for _, hit := range q.Hits {
			key := hit.key()
			if seen[key] || len(seen) > 0 && !prev.precedes(key) || hit.Number > 11 {
				t.Fatal("unstable page", key)
			}
			seen[key] = true
			prev = key
		}
		if page == 1 {
			checkRoom(t, n.saveDirect(ids[1], directMessage{ID: randomID(), Text: "needle", At: 500}, false))
		}
		q = q.Next()
	}
	if len(seen) != 22 {
		t.Fatalf("missing hits: %d", len(seen))
	}
}

func TestSearchContinuationToOlderWindow(t *testing.T) {
	q := mustSearch(t, "needle")
	const source = "room 1"
	id := testNode(t).Self()
	seen := map[int]bool{}
	for q != nil {
		start, end := q.sourceWindow(source, searchWindow+2)
		for i := end; i > start; i-- {
			if i <= 2 || i >= searchWindow-9 {
				q.consider(SearchHit{source: source, Number: i, Text: "needle", At: int64(i)}, id, "", "", true)
			}
		}
		for _, h := range q.Hits {
			if seen[h.Number] {
				t.Fatal("duplicate", h.Number)
			}
			seen[h.Number] = true
		}
		q = q.Next()
	}
	if len(seen) != 14 || !seen[1] {
		t.Fatal(seen)
	}
}
