package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

// ScopeNotes says in plain words what each scope reaches; the OpenAPI
// spec publishes it.
var ScopeNotes = map[string]string{
	webserver.ScopeHealthRead: "Health states only, for monitoring companions.",
	webserver.ScopeCalendar:   "The calendar feed at /api/v1/calendar.ics only, for calendar apps. A key with only this scope may also be sent in the address as ?key=.",
	webserver.ScopeRead:       "Look: the GET routes that hand out no secrets (backups, keys, tokens, sign-in settings and the people list need admin).",
	webserver.ScopeWrite:      "Change: every route that is not a GET, except the admin ones and the controls.",
	webserver.ScopeAdmin:      "People, invites, ask limits, API keys, password and two-factor sign-in, sign-in settings, backups (list, download, restore), the app proxy and the outside-service key settings: every route only the owner or an admin may use, the key and sign-in routes of My account, and every GET route not marked read. Making or promoting an admin also needs the control scope.",
	webserver.ScopeControl:    "The controls: part switches, stage pause, resume and restart, reconnecting one linked app, whole-app restart, restart in safe mode and shut down.",
	webserver.ScopeAll:        "Read, write and admin together (every route but the controls). Every key made before scopes existed holds this one.",
	webserver.ScopeMCP:        "An AI connection only: the AI tools route and nothing else. The tools act as the key's person, within their permissions.",
	webserver.ScopeApp:        "A phone or TV app's sign-in (POST /api/v1/auth/app-tokens): the everyday routes its person may use (browse, search, ask, approve, messages, alerts, /live), never settings, people, sign-in security, the library or the system. An API key cannot be made with it.",
	webserver.ScopeCompat:     "The arr API only (/sonarr/ and /radarr/, for Seerr and Overseerr, and /lidarr/ for Prowlarr). Only the keys made for it (POST /api/v1/settings/old-app-api/keys/{side}) hold this scope; an API key cannot be made with it.",
}
