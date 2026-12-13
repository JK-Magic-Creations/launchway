package main

import (
	"fmt"
	"log/slog"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// keyService is the key service: the keyring file wraps the keys of the Organizations and of the directory (the operators'
// secrets) under the key -key-ref.
func keyService(log *slog.Logger, clk clock.Clock, a serveArgs) (*crypt.Service, error) {
	ring, err := crypt.LoadKeyring(a.keyringFile)
	if err != nil {
		return nil, fmt.Errorf("the keyring: %w", err)
	}
	keys, err := crypt.New(crypt.Config{Provider: ring, Store: keystore.New(), Directory: keystore.NewDirectory(), Refs: crypt.FixedRef(crypt.KeyRef(a.keyRef)), Clock: clk, Logger: log})
	if err != nil {
		return nil, fmt.Errorf("the key service: %w", err)
	}
	return keys, nil
}

// identity is the identity part of the cell: the operators, their passkeys and sessions.
func identity(log *slog.Logger, clk clock.Clock, a serveArgs, cell *admin.Cell, keys *crypt.Service, pacer wait.Pacer) (*access.Service, error) {
	svc, err := access.New(access.Config{Door: directory.New(cell), Keys: keys, Origin: a.origin, Cell: a.cell, Clock: clk, Pacer: pacer, Logger: log})
	if err != nil {
		return nil, fmt.Errorf("the identity part (is -public-origin https://host?): %w", err)
	}
	return svc, nil
}
