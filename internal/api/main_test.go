package api

import (
	"os"
	"testing"

	"keben/internal/store"
)

func TestMain(m *testing.M) {
	store.EnableFastBcryptForTesting()
	os.Exit(m.Run())
}
