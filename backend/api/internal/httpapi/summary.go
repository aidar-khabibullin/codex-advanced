package httpapi

import (
	"database/sql"
	"errors"
	"net/http"

	"linkbook/api/internal/link"
)

type retrySummaryRequest struct {
	Attempt int `json:"attempt" binding:"required" minimum:"1"`
}

// @Summary Retry a failed article summary
// @Description Requires a session and matching Origin through the loopback proxy. Replay with the original attempt returns the current card without scheduling another attempt.
// @Tags links
// @Accept json
// @Produce json
// @Param id path string true "Link UUID"
// @Param retry body retrySummaryRequest true "Observed summary attempt"
// @Success 200 {object} retryLinkResponse
// @Failure 400 {object} errorResponse
// @Failure 401 {object} errorResponse
// @Failure 403 {object} errorResponse
// @Failure 404 {object} errorResponse
// @Failure 409 {object} errorResponse "summary_retry_conflict"
// @Failure 413 {object} errorResponse
// @Failure 415 {object} errorResponse
// @Failure 500 {object} errorResponse
// @Router /api/links/{id}/summary/retry [post]
func (h libraryHandler) retrySummary(w http.ResponseWriter, r *http.Request) {
	current, ok := h.authenticated(w, r)
	if !ok || !h.browserMutationAllowed(w, r) {
		return
	}
	id := r.PathValue("id")
	if !link.ValidID(id) {
		writeJSON(w, 400, errorResponse{"invalid_request"})
		return
	}
	body, requestErr := readJSON[retrySummaryRequest](w, r, 1024)
	if requestErr != nil {
		writeJSON(w, requestErr.status, errorResponse{requestErr.code})
		return
	}
	if body.Attempt < 1 {
		writeJSON(w, 400, errorResponse{"invalid_request"})
		return
	}
	card, err := h.links.RetrySummary(r.Context(), current.ID, id, body.Attempt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeJSON(w, 404, errorResponse{"not_found"})
	case errors.Is(err, link.ErrSummaryRetryConflict):
		writeJSON(w, 409, errorResponse{"summary_retry_conflict"})
	case err != nil:
		writeJSON(w, 500, errorResponse{"internal_error"})
	default:
		writeJSON(w, 200, retryLinkResponse{card, serverTime()})
	}
}
