package mcpserver

import (
	"encoding/base64"
	"reflect"
	"testing"
)

func TestPageItemsBoundsAndCursors(t *testing.T) {
	items := []int{1, 2, 3, 4, 5}

	page, next, err := pageItems(items, "", 0, 2, 4)
	if err != nil || !reflect.DeepEqual(page, []int{1, 2}) || next == "" {
		t.Fatalf("default page = %v, next=%q, err=%v", page, next, err)
	}
	page, next, err = pageItems(items, next, 10, 2, 4)
	if err != nil || !reflect.DeepEqual(page, []int{3, 4, 5}) || next != "" {
		t.Fatalf("clamped final page = %v, next=%q, err=%v", page, next, err)
	}

	// A cursor equal to the list length is a valid, empty final page.
	end := base64.RawURLEncoding.EncodeToString([]byte("5"))
	page, next, err = pageItems(items, end, 2, 2, 4)
	if err != nil || len(page) != 0 || next != "" {
		t.Fatalf("cursor at end = %v, next=%q, err=%v", page, next, err)
	}

	for _, tc := range []struct {
		name   string
		cursor string
		want   string
	}{
		{name: "invalid base64", cursor: "not-a-cursor!", want: "invalid cursor"},
		{name: "non-numeric", cursor: base64.RawURLEncoding.EncodeToString([]byte("abc")), want: "invalid cursor"},
		{name: "negative", cursor: base64.RawURLEncoding.EncodeToString([]byte("-1")), want: "invalid cursor"},
		{name: "out of range", cursor: base64.RawURLEncoding.EncodeToString([]byte("6")), want: "cursor is out of range"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := pageItems(items, tc.cursor, 2, 2, 4)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}

	// An empty list is a valid empty page with no next cursor.
	page, next, err = pageItems([]int{}, "", 0, 2, 4)
	if err != nil || len(page) != 0 || next != "" {
		t.Fatalf("empty list = %v, next=%q, err=%v", page, next, err)
	}
}
