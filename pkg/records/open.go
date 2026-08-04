package records

import (
	"fmt"
	"strings"
)

// Open selects a near-term driver (ADR 002).
//
//	driver: memory | sqlite
//	dsn:    ignored for memory; filesystem path for sqlite
func Open(driver, dsn string) (Store, error) {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "", "memory":
		return NewMemory(), nil
	case "sqlite":
		return OpenSQLite(dsn)
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnknownDriver, driver)
	}
}
