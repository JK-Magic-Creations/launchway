// Package awsenv is the one place the server reads its environment, and it reads only what AWS hands a pod or a machine its identity
// with. It is a package of its own so that the rule against reading the environment can name it and nothing else of the server.
package awsenv

import (
	"os"

	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth"
)

// Identity reads those variables (awsauth.Env names each), once, and hands them on as a typed value. None of them is an access key.
func Identity() awsauth.Config { return awsauth.Env(os.Getenv, nil) }
