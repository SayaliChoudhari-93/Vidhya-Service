package util

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"vidhya-service/src/apperrors"
)

// DecodeJSON decodes the request body into dst, returning a well-formed
// apperrors.AppError (400 INVALID_PAYLOAD) on malformed JSON. The body size
// is capped globally by web.BodyLimitMiddleware; a body containing more
// than one JSON value is rejected.
func DecodeJSON(r *http.Request, dst interface{}) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		switch {
		case errors.As(err, &maxErr):
			return apperrors.New(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "request body too large")
		case errors.Is(err, io.EOF):
			return apperrors.WithMessage(apperrors.ErrInvalidPayload, "request body is required")
		default:
			var typeErr *json.UnmarshalTypeError
			if errors.As(err, &typeErr) {
				return apperrors.WithMessage(apperrors.ErrInvalidPayload, "field "+typeErr.Field+" has the wrong type")
			}
			return apperrors.WithMessage(apperrors.ErrInvalidPayload, "malformed JSON body")
		}
	}
	if dec.More() {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "request body must contain a single JSON object")
	}
	return nil
}
