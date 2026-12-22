package apperrors

import (
	"errors"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

// Bad input that only the database notices is the caller's fault, so it is
// a 400, never a 500.
func TestTranslateDBErrorDataExceptions(t *testing.T) {
	for _, code := range []string{"22001", "22003", "22007", "22008", "22P02"} {
		err := TranslateDBError(&pgconn.PgError{Code: code})
		var ae *AppError
		require.True(t, errors.As(err, &ae), code)
		require.Equal(t, http.StatusBadRequest, ae.HTTPStatus, code)
	}
}
