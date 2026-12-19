package main

import "os"

// lookupEnv is the one place the Station program reads its own environment: the secret stores of kind env and the token_env of a Vault
// store take it as their lookup, and the ceiling decides which names they may be asked for. A step's environment is never read.
func lookupEnv(name string) (string, bool) { return os.LookupEnv(name) }
