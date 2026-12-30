package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"slices"

	"github.com/jackc/pgx/v5/pgconn"
)

// PostgreSQL error classes that say nothing about the query itself: connection
// failure, transaction conflict, missing resources, and operator intervention.
var unavailableClasses = []string{"08", "40", "53", "57"}

// IsUnavailable reports whether the same operation can succeed later.
func IsUnavailable(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return len(pgErr.Code) == 5 && slices.Contains(unavailableClasses, pgErr.Code[:2])
	}
	var connectErr *pgconn.ConnectError
	var netErr net.Error
	return errors.As(err, &connectErr) || errors.As(err, &netErr) || pgconn.SafeToRetry(err) ||
		slices.ContainsFunc([]error{
			driver.ErrBadConn, sql.ErrConnDone, sql.ErrTxDone, io.EOF, io.ErrUnexpectedEOF, context.DeadlineExceeded,
		}, func(target error) bool { return errors.Is(err, target) })
}
