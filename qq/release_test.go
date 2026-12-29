package qq

import (
	"encoding/json"
	"testing"
)

func TestQQReleaseDates(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"time_public":"1992-02-14","pubtime":1609430400}`, "1992-02-14"},
		{`{"pubtime":1609430400}`, "2021-01-01"},
		{`{"pubtime":"1609430400000"}`, "2021-01-01"},
		{`{"time_public":"0000-00-00","pubtime":0}`, "1999-12-30"},
		{`{"pubtime":"2008-05-06"}`, "2008-05-06"},
	} {
		var f qqReleaseFields
		if err := json.Unmarshal([]byte(tc.raw), &f); err != nil {
			t.Fatal(err)
		}
		if got := f.date("1999-12-30"); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.raw, got, tc.want)
		}
	}
}
