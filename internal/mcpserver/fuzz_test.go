package mcpserver

import (
	"encoding/base64"
	"reflect"
	"strconv"
	"testing"
)

func FuzzPageItems(f *testing.F) {
	cursor := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, seed := range []struct {
		cursor string
		limit  int
	}{
		{"", 0},
		{"", 2},
		{"", 100},
		{"", -5},
		{cursor("0"), 2},
		{cursor("5"), 2},
		{cursor("6"), 2},
		{cursor("-1"), 2},
		{cursor("abc"), 2},
		{cursor("+2"), 2},
		{cursor("02"), 2},
		{cursor("999999999999999999999999999"), 2},
		{"not-a-cursor!", 2},
		{cursor("2") + "=", 2},
	} {
		f.Add(seed.cursor, seed.limit)
	}

	items := []int{0, 1, 2, 3, 4}
	f.Fuzz(func(t *testing.T, cursor string, limit int) {
		page, next, err := pageItems(items, cursor, limit, 2, 4)
		if err != nil {
			if page != nil || next != "" {
				t.Fatalf("pageItems error returned page=%v next=%q err=%v", page, next, err)
			}
			return
		}

		effective := limit
		if effective <= 0 {
			effective = 2
		}
		if effective > 4 {
			effective = 4
		}
		if len(page) > effective {
			t.Fatalf("pageItems returned %d items for effective limit %d", len(page), effective)
		}

		start := 0
		if cursor != "" {
			raw, derr := base64.RawURLEncoding.DecodeString(cursor)
			if derr != nil {
				t.Fatalf("pageItems accepted undecodable cursor %q: %v", cursor, derr)
			}
			n, aerr := strconv.Atoi(string(raw))
			if aerr != nil || n < 0 || n > len(items) {
				t.Fatalf("pageItems accepted invalid offset %q from %q", raw, cursor)
			}
			start = n
		}
		end := start + len(page)
		if end > len(items) || !reflect.DeepEqual(page, items[start:end]) {
			t.Fatalf("pageItems returned %v, want items[%d:%d]", page, start, end)
		}
		if next == "" {
			if end != len(items) {
				t.Fatalf("pageItems dropped next cursor at %d of %d", end, len(items))
			}
		} else {
			raw, derr := base64.RawURLEncoding.DecodeString(next)
			if derr != nil {
				t.Fatalf("pageItems returned undecodable next cursor %q", next)
			}
			n, aerr := strconv.Atoi(string(raw))
			if aerr != nil || n != end || n >= len(items) {
				t.Fatalf("pageItems next cursor %q decodes to %q, want %d", next, raw, end)
			}
		}

		seen := 0
		cur := ""
		for steps := 0; ; steps++ {
			if steps > len(items)+2 {
				t.Fatal("pagination did not terminate")
			}
			p, nx, perr := pageItems(items, cur, 2, 2, 4)
			if perr != nil {
				t.Fatalf("generated cursor %q failed: %v", cur, perr)
			}
			seen += len(p)
			if nx == "" {
				break
			}
			cur = nx
		}
		if seen != len(items) {
			t.Fatalf("pagination visited %d items, want %d", seen, len(items))
		}
	})
}
