package domaincheck

import (
	"net/url"
	"testing"
)

func TestUniqueDomains(t *testing.T) {
	got := uniqueDomains([]string{" AB.com ", "ab.com", "", "www.ab.com", "*.ab.com", "api.ab.com"}, 10)
	want := []string{"ab.com", "www.ab.com", "api.ab.com"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestUniqueDomainsLimit(t *testing.T) {
	if got := uniqueDomains([]string{"a.com", "b.com", "c.com"}, 2); len(got) != 2 {
		t.Fatalf("limit not applied: %v", got)
	}
}

func TestRedirectOK(t *testing.T) {
	cases := []struct {
		final     string
		canonical string
		want      bool
	}{
		{"https://www.ab.com/x", "www.ab.com", true},
		{"https://WWW.AB.COM/", "www.ab.com", true},
		{"https://ab.com/", "www.ab.com", false},
		{"http://www.ab.com/", "www.ab.com", false},
		{"https://www.ab.com.evil.com/", "www.ab.com", false},
	}
	for _, c := range cases {
		u, err := url.Parse(c.final)
		if err != nil {
			t.Fatal(err)
		}
		if got := redirectOK(u, c.canonical); got != c.want {
			t.Errorf("redirectOK(%q, %q) = %v, want %v", c.final, c.canonical, got, c.want)
		}
	}
}
