package main

import (
	"os"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata/youtube"
	"github.com/HolyArrs/holyarrs/app/backend/internal/music"
	"github.com/HolyArrs/holyarrs/app/backend/internal/plugins"
)

// TestMain keeps the update check off the real network: the release feed
// and the metadata server point at a loopback address the public-only policy
// refuses before dialing, and the artist picture source is off. Held-back features are tested
// switched on, and so is the lab switch for the fake subtitle sites. The music
// cover preload runs only where a test asks, and YouTube is never asked
// (fakeReader stands in). A full run fails when a
// registered route was never served to a test request.
func TestMain(m *testing.M) {
	plugins.RunSandboxHelper() // the network-lock probe re-runs this binary; it must not start the suite
	_ = os.Setenv("HOLYARRS_RELEASE_FEED", "http://127.0.0.1:1/no-network-in-tests")
	_ = os.Setenv(metadata.EnvServiceURL, "https://127.0.0.1:1") // each test app would sign up as a new install
	_ = os.Setenv("HOLYARRS_DEEZER_URL", "off")                  // no artist pictures from the real Deezer
	startup.RegisterHeldFeatures()
	parts.Register()
	registerHooks()
	_ = os.Setenv("HOLYARRS_FLAGS", strings.Join(append(startup.HeldFeatures(), startup.Lab), ","))
	wrapMux = webserver.RecordRouteHits
	music.SetPreloadOn(false)
	metadata.UseReader(&youtube.Reader{Base: "http://127.0.0.1:1"})
	os.Exit(webserver.CheckRouteHits(m.Run(), "."))
}

// A test app that signed up at the real metadata server would use up the new
// installs its address may make in an hour.
func TestTestsLeaveTheMetadataServerAlone(t *testing.T) {
	h, err := metadata.NewHosted(nil)
	if err != nil {
		t.Fatal(err)
	}
	if base := h.Service.Base(); base == metadata.DefaultServiceURL {
		t.Fatalf("tests would call %s", base)
	}
	if _, err := h.Service.Register(t.Context()); err == nil {
		t.Fatal("a test signed up at a metadata server")
	}
}
