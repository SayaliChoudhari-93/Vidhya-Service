package auth_test

import (
	"os"
	"testing"

	"vidhya-service/src/util"
)

// TestMain uses the cheapest bcrypt cost: these tests create hundreds of
// users, and full-strength hashing under -race made CI time out. Password
// rules and checks are unchanged; production keeps bcrypt.DefaultCost.
func TestMain(m *testing.M) {
	util.UseFastPasswordHashingForTests()
	os.Exit(m.Run())
}
