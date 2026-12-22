package main

import (
	"os"

	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth"
)

// awsIdentity is the one place the server reads its environment, and main is its one caller: the variables by which AWS hands a
// pod or a machine its identity (awsauth.Env names each), read once and handed on as a typed value. It has no access key.
func awsIdentity() awsauth.Config { return awsauth.Env(os.Getenv, nil) }
