package launch

import "testing"

func TestRejectOtherDestinations(t *testing.T) {
	for _, u := range []string{"https://example.org", "http://127.0.0.1/", "file:///tmp/example", "http://127.0.0.1:3100@example.org/", "claude://code/new", "http://someone@127.0.0.1:1234/"} {
		if OpenLocal(u) == nil {
			t.Fatalf("accepted %q", u)
		}
	}
}
