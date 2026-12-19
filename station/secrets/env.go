package secrets

import (
	"context"
	"regexp"
	"slices"
	"strings"
)

// envName is the form of a variable's name.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,254}$`)

// reservedEnv says whether a name is one of the Station's own: its configuration, its key, its join code. A secret store never reads
// these, whatever the ceiling allows.
func reservedEnv(name string) bool {
	upper := strings.ToUpper(name)
	for _, prefix := range []string{"LAUNCHWAY_", "STATION_"} {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	for _, part := range []string{"JOIN_CODE", "JOINCODE", "STATE_DIR", "PRIVATE_KEY"} {
		if strings.Contains(upper, part) {
			return true
		}
	}
	return false
}

// EnvReader reads the Station program's own environment: the key is a variable's name, after Prefix. It never reads a step's
// environment, takes no field, and says "not found" for a name that is not a variable's, one of the Station's own, or unset, so it
// does not tell which of them it was.
//
// Prefix is required: a store reads only the variables whose names start with it, so a Station's PATH, its cloud credentials or the token
// of a Vault store are out of reach unless an operator gives a store a prefix that deliberately reaches them. Reserved lists more names
// that are never read, the variables the Station's other stores take their logins from.
type EnvReader struct {
	Prefix   string
	Lookup   Lookup
	Reserved []string
}

// Read returns the value of the variable.
func (r EnvReader) Read(ctx context.Context, key, field string) (string, error) {
	name := r.Prefix + key
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if r.Prefix == "" || field != "" || r.Lookup == nil || !envName.MatchString(name) || reservedEnv(name) || r.reserved(name) {
		return "", ErrReaderNotFound
	}
	v, ok := r.Lookup(name)
	if !ok {
		return "", ErrReaderNotFound
	}
	return v, nil
}

// reserved says whether the name is one of the variables the Station's other stores log in with.
func (r EnvReader) reserved(name string) bool {
	return slices.ContainsFunc(r.Reserved, func(n string) bool { return strings.EqualFold(n, name) })
}
