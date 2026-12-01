package api

import (
	"net/http"

	"github.com/gnodux/adb-link/internal/apperr"
)

// writeAdminError maps a service error to its HTTP status (403 for
// non-admins) instead of the legacy 200-with-success:false envelope.
func writeAdminError(w http.ResponseWriter, err error) {
	if ae := apperr.As(err); ae != nil {
		WriteErrorStatus(w, ae.Status, ae.Error())
		return
	}
	WriteErrorStatus(w, http.StatusInternalServerError, err.Error())
}
