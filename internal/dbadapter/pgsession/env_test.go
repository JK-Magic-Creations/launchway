package pgsession

import (
	"os"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

func testdbURL() string { return os.Getenv(testdb.EnvVar) }
