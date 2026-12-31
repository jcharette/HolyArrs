package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

// The calendar hook routes take a plugin token only; the handler refuses
// people. Any signed-in person may read plugin calendar events (the handler
// skips plugins for age-limited accounts).
func init() {
	RoutePerms["GET /api/v1/plugin-hooks/calendar"] = webserver.NeedOwner
	RoutePerms["POST /api/v1/plugin-hooks/calendar"] = webserver.NeedOwner
	RoutePerms["GET /api/v1/calendar/plugin-events"] = webserver.NeedSignedIn
}
