package services

import "testing"

func TestLikeEscape(t *testing.T) {
	cases := map[string]string{
		"asha":     "asha",
		"50%":      `50\%`,
		"john_doe": `john\_doe`,
		`a\b`:      `a\\b`,
	}
	for in, want := range cases {
		if got := likeEscape(in); got != want {
			t.Errorf("likeEscape(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSearchQuery(t *testing.T) {
	if _, ok := searchQuery(" a "); ok {
		t.Error("a single character should be too short to search")
	}
	if q, ok := searchQuery("  Asha  "); !ok || q != "Asha" {
		t.Errorf("searchQuery trims: got %q, %v", q, ok)
	}
}
