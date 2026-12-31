package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

// The search-section hook routes take a plugin token only; the handler refuses
// people. Any signed-in person may read search plugin sections (the handler
// skips plugins for age-limited accounts).
func init() {
	RoutePerms["GET /api/v1/plugin-hooks/search"] = webserver.NeedOwner
	RoutePerms["POST /api/v1/plugin-hooks/search"] = webserver.NeedOwner
	RoutePerms["GET /api/v1/search/plugin-sections"] = webserver.NeedSignedIn
}
