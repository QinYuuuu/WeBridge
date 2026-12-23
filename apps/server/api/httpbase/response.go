package httpbase

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"webridge/apps/server/common/types"
)

func Respond(w http.ResponseWriter, status int, data any, err error) {
	if err != nil {
		code := err.Error()
		switch {
		case errors.Is(err, types.ErrNotFound):
			status = http.StatusNotFound
		case errors.Is(err, types.ErrConflict), errors.Is(err, types.ErrBusy), errors.Is(err, types.ErrNotRunning):
			status = http.StatusConflict
		case err == types.ErrCaptureBusy:
			status = http.StatusTooManyRequests
		case err == types.ErrWorkerTimeout:
			status = http.StatusGatewayTimeout
		case err == types.ErrWorkerUnauthorized, err == types.ErrWorkerInvalidResponse:
			status = http.StatusBadGateway
		case err == types.ErrPreviewDisabled, err == types.ErrWorkerUnavailable, err == types.ErrFrameUnavailable:
			status = http.StatusServiceUnavailable
		case errors.Is(err, types.ErrInvalid):
			status = http.StatusBadRequest
		default:
			log.Printf("internal error: %v", err)
			status, code = http.StatusInternalServerError, "INTERNAL_ERROR"
		}
		data = map[string]any{"error": map[string]string{"code": code}}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}
