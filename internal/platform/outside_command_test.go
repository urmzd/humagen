package platform

import "testing"

// Models fill in optional parameters. Only a yes, or something that may be
// one, leaves the ordinary path; the check for "true" itself comes later.
func TestAsksOutside(t *testing.T) {
	for name, c := range map[string]struct {
		args map[string]any
		want bool
	}{
		"left out":    {map[string]any{"command": "ls"}, false},
		"null":        {map[string]any{"outside": nil}, false},
		"empty":       {map[string]any{"outside": " "}, false},
		"false":       {map[string]any{"outside": "false"}, false},
		"False":       {map[string]any{"outside": "False"}, false},
		"a real no":   {map[string]any{"outside": false}, false},
		"true":        {map[string]any{"outside": "true"}, true},
		"a real yes":  {map[string]any{"outside": true}, true},
		"not a yesno": {map[string]any{"outside": "maybe"}, true},
	} {
		if got := asksOutside(c.args); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
