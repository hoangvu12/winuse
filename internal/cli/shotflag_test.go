package cli

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hoangvu12/winuse/internal/protocol"
)

func TestTakeShotFlag(t *testing.T) {
	cases := []struct {
		args     []string
		wantRest []string
		wantID   string
		wantErr  bool
	}{
		{[]string{"101", "@10,20", "--shot", "s4"}, []string{"101", "@10,20"}, "s4", false},
		{[]string{"101", "--shot=s4", "@10,20"}, []string{"101", "@10,20"}, "s4", false},
		{[]string{"101", "@10,20"}, []string{"101", "@10,20"}, "", false},
		{[]string{"101", "@10,20", "--shot"}, nil, "", true},
	}
	for _, tc := range cases {
		rest, id, err := takeShotFlag(tc.args)
		if (err != nil) != tc.wantErr || id != tc.wantID || (!tc.wantErr && !reflect.DeepEqual(rest, tc.wantRest)) {
			t.Errorf("takeShotFlag(%q) = %q, %q, %v", tc.args, rest, id, err)
		}
	}
}

func TestWithShotAddsTheID(t *testing.T) {
	req, err := withShot(protocol.ClickArgs{Window: "101", Point: &protocol.Point{X: 1, Y: 2}}, "s4")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(req)
	var got struct {
		protocol.ClickArgs
		Shot string `json:"shot"`
	}
	if err := json.Unmarshal(raw, &got); err != nil || got.Shot != "s4" || got.Window != "101" || got.Point == nil || got.Point.X != 1 {
		t.Fatalf("request = %s (%v)", raw, err)
	}
}
