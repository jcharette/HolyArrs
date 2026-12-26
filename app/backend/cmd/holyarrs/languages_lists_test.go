package main

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/plugins"
)

// The app's languages stand in several lists. One added to the packs and
// forgotten in another shows English titles, or an English start page.
func TestEveryPackLanguageIsKnownEverywhere(t *testing.T) {
	for _, code := range plugins.LanguageCodes {
		if !metadata.IsTextLanguage(code) {
			t.Errorf("%s: titles have no text in it (metadata textLanguages)", code)
		}
		if keyNotInConfig[code] == "" {
			t.Errorf("%s: no /config line (keyNotInConfig)", code)
		}
	}
	if got, want := len(keyNotInConfig), len(plugins.LanguageCodes)+1; got != want {
		t.Errorf("the /config line is in %d languages, the app has %d with English", got, want)
	}
}
