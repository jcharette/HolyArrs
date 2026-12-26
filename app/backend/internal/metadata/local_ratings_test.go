package metadata

import (
	"encoding/json"
	"testing"
)

func TestLocalRatingsFollowTheReadersCountry(t *testing.T) {
	var m tmdbMovie
	if err := json.Unmarshal([]byte(`{"release_dates":{"results":[
		{"iso_3166_1":"US","release_dates":[{"certification":"PG","type":3}]},
		{"iso_3166_1":"ES","release_dates":[{"certification":"7","type":3}]},
		{"iso_3166_1":"PH","release_dates":[{"certification":"R-13","type":3}]},
		{"iso_3166_1":"DE","release_dates":[{"certification":"","type":3}]},
		{"iso_3166_1":"BR","release_dates":[{"certification":"PG","type":3}]}]}}`), &m); err != nil {
		t.Fatal(err)
	}
	got := localRatings(m.certificationIn, m.certification())
	if got["es"] != "7" {
		t.Fatalf("es = %q, want Spain's 7", got["es"])
	}
	if got["ceb"] != "R-13" {
		t.Fatalf("ceb = %q, want the Philippine R-13", got["ceb"])
	}
	for _, lang := range []string{"en", "de", "pt-br", "fr"} {
		if r, ok := got[lang]; ok {
			t.Fatalf("%s = %q, want none (English, empty, same as US or not rated)", lang, r)
		}
	}
	var s tmdbShow
	if err := json.Unmarshal([]byte(`{"content_ratings":{"results":[{"iso_3166_1":"US","rating":"TV-PG"},{"iso_3166_1":"MX","rating":"A"}]}}`), &s); err != nil {
		t.Fatal(err)
	}
	if r := localRatings(s.ratingIn, s.usRating()); r["es-419"] != "A" || r["es"] != "" {
		t.Fatalf("show ratings = %v, want es-419 A only", r)
	}
	if localRatings(func(string) string { return "" }, "") != nil {
		t.Fatal("no ratings should give nil, so the field is left out")
	}
}
