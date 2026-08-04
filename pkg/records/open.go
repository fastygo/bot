package records

import (
	"fmt"
	"strings"
)

// Open selects a near-term driver (ADR 002).
//
//	driver: memory | sqlite | postgres | postgresql
//	dsn:    ignored for memory; filesystem path for sqlite; URL/DSN for postgres
func Open(driver, dsn string) (Store, error) {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "", "memory":
		return NewMemory(), nil
	case "sqlite":
		return OpenSQLite(dsn)
	case "postgres", "postgresql":
		return OpenPostgres(dsn)
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnknownDriver, driver)
	}
}
