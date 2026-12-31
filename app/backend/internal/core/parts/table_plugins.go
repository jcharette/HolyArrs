package parts

// The media server and list hooks: a plugin that acts as a media server or
// reads Outside lists polls them for work. They are part of the core app,
// like the other plugin hooks.
func init() {
	for _, r := range []string{"GET /api/v1/plugin-hooks/mediaserver", "POST /api/v1/plugin-hooks/mediaserver",
		"GET /api/v1/plugin-hooks/lists", "POST /api/v1/plugin-hooks/lists",
		"GET /api/v1/plugin-hooks/calendar", "POST /api/v1/plugin-hooks/calendar",
		"GET /api/v1/calendar/plugin-events"} {
		routeOwners[r] = Core
	}
	// The picker of lists plugins offer belongs to Outside lists.
	routeOwners["GET /api/v1/outside-lists/plugin-lists"] = Media
}
