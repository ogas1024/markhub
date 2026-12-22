package domain

import (
	"crypto/rand"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
)

var (
	ulidMu      sync.Mutex
	ulidEntropy = ulid.Monotonic(rand.Reader, 0)
)

// NewID generates a time-sortable prefixed ULID (e.g., "tok_01J...").
func NewID(prefix string) string {
	ulidMu.Lock()
	id := ulid.MustNew(ulid.Timestamp(time.Now().UTC()), ulidEntropy)
	ulidMu.Unlock()
	if prefix == "" {
		return id.String()
	}
	return prefix + "_" + id.String()
}
