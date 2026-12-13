package util

import (
	"encoding/json"
	"errors"
	"net/http"

	"vidhya-service/src/apperrors"
)

const defaultMaxBodyBytes = 1 << 20 // 1 MB

// DecodeJSONWithLimit decodes JSON with a maximum body size cap.
func DecodeJSONWithLimit(w http.ResponseWriter, r *http.Request, dst interface{}, maxBytes int64) error {
	if maxBytes <= 0 {
		maxBytes = defaultMaxBodyBytes
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return apperrors.WithMessage(apperrors.ErrInvalidPayload, "request body too large")
		}
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "malformed JSON body: "+err.Error())
	}
	return nil
}
