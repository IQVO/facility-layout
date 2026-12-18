package page

import (
	"errors"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"testing"

	"pgregory.net/rapid"
)

// TestCursorRoundTripProp: Decode(Encode(p)) == p for every position with a non-empty id.
func TestCursorRoundTripProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := Position{Sort: rapid.String().Draw(t, "sort"), ID: rapid.StringN(1, -1, -1).Draw(t, "id")}
		got, err := Decode(Encode(p))
		if err != nil {
			t.Fatalf("Decode(Encode(%+v)): %v", p, err)
		}
		if *got != p {
			t.Fatalf("round trip: got %+v, want %+v", *got, p)
		}
	})
}

type keyedRow struct{ sort, id string }

func (r keyedRow) pos() Position { return Position{Sort: r.sort, ID: r.id} }

// sortedRows draws a collection and orders it by (sort, id), the order a repository returns.
func sortedRows(t *rapid.T) []keyedRow {
	ids := rapid.SliceOfNDistinct(rapid.StringN(1, 8, -1), 0, 60, func(s string) string { return s }).Draw(t, "ids")
	all := make([]keyedRow, len(ids))
	for i, id := range ids {
		// few distinct sort keys, so ties are common and the id tiebreak is exercised
		all[i] = keyedRow{sort: strconv.Itoa(rapid.IntRange(0, 3).Draw(t, "sortKey")), id: id}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].sort != all[j].sort {
			return all[i].sort < all[j].sort
		}
		return all[i].id < all[j].id
	})
	return all
}

// fetchAfter is the repository query: up to FetchSize(limit) rows strictly after the cursor.
func fetchAfter(all []keyedRow, after *Position, limit int) []keyedRow {
	var rows []keyedRow
	for _, r := range all {
		past := after == nil || r.sort > after.Sort || (r.sort == after.Sort && r.id > after.ID)
		if !past {
			continue
		}
		rows = append(rows, r)
		if len(rows) == FetchSize(limit) {
			break
		}
	}
	return rows
}

// TestPagesConcatenateToTheFullListProp: walking a keyset-ordered collection page by page
// returns every row once, in order, never more than `limit` per page, and ends on a page
// without a cursor.
func TestPagesConcatenateToTheFullListProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		all := sortedRows(t)
		limit := rapid.IntRange(1, 12).Draw(t, "limit")

		var got []keyedRow
		var after *Position
		for pages := 0; pages <= len(all)+1; pages++ {
			pg := Of(fetchAfter(all, after, limit), limit, keyedRow.pos)
			if pg.Items == nil || len(pg.Items) > limit {
				t.Fatalf("page of %v with limit %d", pg.Items, limit)
			}
			got = append(got, pg.Items...)
			if pg.NextCursor == "" {
				break
			}
			p, err := Decode(pg.NextCursor)
			if err != nil {
				t.Fatalf("own cursor does not decode: %v", err)
			}
			after = p
		}
		if len(got) != len(all) {
			t.Fatalf("walked %d rows, collection has %d", len(got), len(all))
		}
		for i := range all {
			if got[i] != all[i] {
				t.Fatalf("row %d: got %+v, want %+v", i, got[i], all[i])
			}
		}
	})
}

// TestLimitProp: Limit accepts exactly the integers 1..MaxLimit and rejects everything else.
func TestLimitProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(-1000, 2000).Draw(t, "n")
		r := httptest.NewRequest("GET", "/?"+url.Values{"limit": {strconv.Itoa(n)}}.Encode(), nil)
		got, err := Limit(r)
		if n >= 1 && n <= MaxLimit {
			if err != nil || got != n {
				t.Fatalf("limit=%d: got (%d, %v)", n, got, err)
			}
		} else if !errors.Is(err, ErrInvalidLimit) {
			t.Fatalf("limit=%d: err = %v, want ErrInvalidLimit", n, err)
		}
	})
}

// FuzzDecodeCursor: any string is either rejected with ErrInvalidCursor or decodes to a
// position with a non-empty id that re-encodes to a cursor decoding to the same position.
func FuzzDecodeCursor(f *testing.F) {
	for _, s := range []string{"", "!!", Encode(Position{Sort: "a", ID: "b"}), "e30", "bnVsbA", "eyJpIjoiIn0"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		p, err := Decode(s)
		if err != nil {
			if !errors.Is(err, ErrInvalidCursor) {
				t.Fatalf("Decode(%q) = %v, want ErrInvalidCursor", s, err)
			}
			return
		}
		if p.ID == "" {
			t.Fatalf("Decode(%q) accepted an empty id", s)
		}
		again, err := Decode(Encode(*p))
		if err != nil || *again != *p {
			t.Fatalf("re-encode of %+v: got %+v, %v", *p, again, err)
		}
	})
}

// FuzzLimitAndCursorQuery: any raw query string never panics the query readers, and
// Limit only ever returns a value inside 1..MaxLimit.
func FuzzLimitAndCursorQuery(f *testing.F) {
	for _, q := range []string{"limit=10", "limit=", "limit=1&limit=2", "cursor=%00", "limit=99999999999999999999", "x=%zz"} {
		f.Add(q)
	}
	f.Fuzz(func(t *testing.T, q string) {
		u, err := url.ParseQuery(q)
		if err != nil {
			t.Skip()
		}
		r := httptest.NewRequest("GET", "/?"+u.Encode(), nil)
		if n, err := Limit(r); err == nil && (n < 1 || n > MaxLimit) {
			t.Fatalf("Limit = %d outside 1..%d", n, MaxLimit)
		}
		_, _ = After(r)
		_ = Unknown(r, "status")
	})
}
