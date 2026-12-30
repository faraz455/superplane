package database

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

func TestIsUnavailable(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("find runner: %w", io.ErrUnexpectedEOF),
		&pgconn.ConnectError{},
		&pgconn.PgError{Code: "57P01"},
		&pgconn.PgError{Code: "53100"},
	} {
		assert.True(t, IsUnavailable(err), "%v", err)
	}
	for _, err := range []error{nil, errors.New("invalid result"), gorm.ErrRecordNotFound, &pgconn.PgError{Code: "23505"}} {
		assert.False(t, IsUnavailable(err), "%v", err)
	}
}
