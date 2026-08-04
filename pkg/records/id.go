package records

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("id-%d", len(b))
	}
	return hex.EncodeToString(b[:])
}
