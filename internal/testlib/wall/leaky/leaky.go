// Package leaky is a module that leaks, on purpose, for the tests of the wall suite only: its one table has the
// Organization column but was never walled, one query forgets the Organization, and one writes by id alone. The suite must
// fail on it. No product code imports it.
package leaky

import (
	"embed"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
)

// Name is the module's name: its migration source and its schema.
const Name = "leaky"

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations is what the module hands the kernel.
func Migrations() module.Migrations { return module.Migrations{FS: migrations} }
