package main

import "os"

// lookupEnv is the one place the command line reads the environment: "git import" passes the names the person's Git needs to sign in
// to the source on to Git, and no others.
func lookupEnv(name string) (string, bool) { return os.LookupEnv(name) }
