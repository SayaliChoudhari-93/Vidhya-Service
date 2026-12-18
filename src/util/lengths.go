package util

import (
	"fmt"
	"unicode/utf8"

	"vidhya-service/src/apperrors"
)

// Field is one string field checked by CheckLengths.
type Field struct {
	Name  string
	Value string
	Max   int
}

// CheckLengths returns a 400 for the first field longer than its column
// allows (counted in characters, as Postgres VARCHAR does). Keeping these in
// step with the schema means SQLite and Postgres answer the same, and an
// over-long value never reaches the database as a 500.
func CheckLengths(fields ...Field) error {
	for _, f := range fields {
		if utf8.RuneCountInString(f.Value) > f.Max {
			return apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("%s must be at most %d characters", f.Name, f.Max))
		}
	}
	return nil
}
