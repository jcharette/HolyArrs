package metadata

import "testing"

// Texts kept before es-419 existed have only es, which still beats English.
func TestKeptTextEs419FallsBackToSpanish(t *testing.T) {
	old := map[string]TitleText{"es": {Name: "Origen"}}
	if got := textIn(old, "es-419").Name; got != "Origen" {
		t.Errorf("old texts: %q", got)
	}
	both := map[string]TitleText{"es": {Name: "Origen"}, "es-419": {Name: "El origen"}}
	if got := textIn(both, "es-419").Name; got != "El origen" {
		t.Errorf("own text: %q", got)
	}
	if got := textIn(old, "eu").Name; got != "" {
		t.Errorf("eu borrows Spanish: %q", got)
	}
}

// Texts kept before Nynorsk existed have only nb: a Nynorsk reader had those
// and keeps them. Bokmål never borrows the other way.
func TestKeptTextNynorskFallsBackToBokmal(t *testing.T) {
	old := map[string]TitleText{"nb": {Name: "Trolljegeren"}}
	if got := textIn(old, "nn").Name; got != "Trolljegeren" {
		t.Errorf("old texts: %q", got)
	}
	both := map[string]TitleText{"nb": {Name: "Snømannen"}, "nn": {Name: "Snømannen (nn)"}}
	if got := textIn(both, "nn").Name; got != "Snømannen (nn)" {
		t.Errorf("own text: %q", got)
	}
	if got := textIn(map[string]TitleText{"nn": {Name: "Snømannen (nn)"}}, "nb").Name; got != "" {
		t.Errorf("nb borrows Nynorsk: %q", got)
	}
}

// TMDB has one Norwegian: its text serves both written forms.
func TestTitleTextsNorwegianServesBothForms(t *testing.T) {
	var tr tmdbTranslation
	tr.Lang, tr.Country, tr.Data.Title, tr.Data.Overview = "no", "NO", "Trolljegeren", "Noen studenter følger etter en krypskytter."
	got := titleTexts([]tmdbTranslation{tr})
	for _, lang := range []string{"nb", "nn"} {
		if x := got[lang]; x.Name != "Trolljegeren" || x.Overview == "" {
			t.Errorf("%s: %+v", lang, x)
		}
	}
}
