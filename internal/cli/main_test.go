package cli

import (
	"os"
	"testing"

	"keben/internal/store"
)

func TestMain(m *testing.M) {
	store.EnableFastBcryptForTesting()
	store.EnableFastTemplateDBForTesting()
	os.Exit(m.Run())
}
