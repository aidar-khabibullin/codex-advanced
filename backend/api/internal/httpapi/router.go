package httpapi

import (
	"database/sql"
	"net/http"

	"linkbook/api/internal/user"
)

func NewHandler(db *sql.DB) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health)
	users := user.NewService(db)
	registration := registrationHandler{users: users}
	mux.HandleFunc("POST /api/users/register", registration.register)
	login := loginHandler{users: users}
	mux.HandleFunc("POST /api/users/login", login.login)
	library := newLibraryHandler(db)
	mux.HandleFunc("POST /api/users/logout", library.logout)
	mux.HandleFunc("GET /api/users/me", library.me)
	mux.HandleFunc("GET /api/links", library.list)
	mux.HandleFunc("POST /api/links", library.save)
	mux.HandleFunc("GET /api/links/statuses", library.statuses)
	mux.HandleFunc("GET /api/links/{id}/document", library.document)
	mux.HandleFunc("GET /api/links/{id}/assets/{asset_id}", library.asset)
	mux.HandleFunc("GET /api/links/{id}", library.get)
	mux.HandleFunc("DELETE /api/links/{id}", library.delete)
	mux.HandleFunc("POST /api/links/{id}/retry", library.retry)
	mux.HandleFunc("POST /api/links/{id}/summary/retry", library.retrySummary)
	mux.HandleFunc("GET /api/users/me/mcp-tokens", library.listMCPTokens)
	mux.HandleFunc("POST /api/users/me/mcp-tokens", library.createMCPToken)
	mux.HandleFunc("DELETE /api/users/me/mcp-tokens/{id}", library.revokeMCPToken)
	mountMCP(mux, db, library.links)
	return mux
}

type healthResponse struct {
	Status string `json:"status"`
}

// health reports that the HTTP process is running.
// @Summary Check HTTP process health
// @Tags health
// @Produce json
// @Success 200 {object} healthResponse
// @Router /healthz [get]
func health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}
