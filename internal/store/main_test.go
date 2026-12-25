package store

import (
	"flag"
	"fmt"
	"os"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestMain(m *testing.M) {
	flag.Parse()
	if got := effectiveBcryptCost(0); got != bcrypt.DefaultCost {
		fmt.Fprintf(os.Stderr, "unexpected default bcrypt cost: got %d, want %d\n", got, bcrypt.DefaultCost)
		os.Exit(1)
	}
	bcryptPasswordCost.Store(int32(bcrypt.MinCost))
	fastTemplateDBEnabled.Store(true)
	benchFlag := flag.Lookup("test.bench")
	if benchFlag == nil || benchFlag.Value.String() == "" {
		testReaderConns = 2
	}
	os.Exit(m.Run())
}
