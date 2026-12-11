// Package leaky is a module that leaks, on purpose, for the tests of the wall suite only, one leak for each way a module
// can: a table with the Organization column that was never walled, a walled table whose unique index spans Organizations (an
// existence oracle), a helper table with customers' data and no Organization column, a query that forgets the Organization,
// one that writes by id alone, one that takes the Organization as a parameter and one that counts everyone's rows. The suite
// must fail on every one, and the migration check refuses the tables before it. No product code imports it.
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
