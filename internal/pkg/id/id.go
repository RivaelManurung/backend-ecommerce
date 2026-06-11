// Package id generates 24-character hex identifiers compatible with the hex
// representation of MongoDB ObjectIDs, without importing the mongo driver.
package id

import (
	"crypto/rand"
	"encoding/hex"
)

// New returns a random 24-character hex string.
func New() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand should never fail; if it does, panic is appropriate.
		panic("id: cannot read random bytes: " + err.Error())
	}
	return hex.EncodeToString(b[:])
}
