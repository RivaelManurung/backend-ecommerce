package slugger

import "testing"

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Veloura Hydrating Serum": "veloura-hydrating-serum",
		"  Lip & Cheek Tint!! ":   "lip-cheek-tint",
		"###":                     "item",
		"Already-Slug":            "already-slug",
	}
	for in, want := range cases {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUnique(t *testing.T) {
	taken := map[string]bool{"serum": true, "serum-2": true}
	got := Unique("Serum", func(s string) bool { return taken[s] })
	if got != "serum-3" {
		t.Errorf("Unique = %q, want serum-3", got)
	}
	if first := Unique("Brand New", func(s string) bool { return taken[s] }); first != "brand-new" {
		t.Errorf("Unique = %q, want brand-new", first)
	}
}
