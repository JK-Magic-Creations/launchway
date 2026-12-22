package main

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// backup-mac prints the HMAC-SHA-256 of a file under a key derived from the backup passphrase. The backup scripts keep it beside the
// checksums of a set, so a set whose files and checksums were both rewritten without the passphrase is refused. It is a command of this
// program and not a line of a script because a script can only hand a derived key to openssl as an argument, which every process on
// the machine can read; here the passphrase is read from its file and the key never leaves the process.
//
//	server backup-mac -key-file file -file file

// errBackupMacUsage: the command line of backup-mac is not one the server reads.
var errBackupMacUsage = errors.New("usage: server backup-mac -key-file file -file file")

// errBackupKeyEmpty: the passphrase file holds no passphrase.
var errBackupKeyEmpty = errors.New("server: the backup's passphrase file is empty")

const (
	// backupMacSalt separates this key from every other key made from the passphrase (the dump's encryption takes a random salt).
	backupMacSalt = "launchway-backup-sums-v1"
	// backupMacIterations is the cost of the derivation, the same as the encryption's.
	backupMacIterations = 200_000
)

func backupMac(args []string, out, errOut io.Writer) int {
	var keyFile, file string
	fs := flag.NewFlagSet("server backup-mac", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&keyFile, "key-file", "", "the file that holds the backup passphrase, readable by its owner only")
	fs.StringVar(&file, "file", "", "the file to authenticate")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || keyFile == "" || file == "" {
		return fail(errOut, "server: backup-mac", errBackupMacUsage)
	}
	sum, err := macFile(keyFile, file)
	if err != nil {
		return fail(errOut, "server: backup-mac", err)
	}
	if _, err = fmt.Fprintln(out, sum); err != nil {
		return 1
	}
	return 0
}

func macFile(keyFile, file string) (sum string, err error) {
	pass, err := readSecret(keyFile)
	if err != nil {
		return "", err
	}
	defer clear(pass)
	if len(pass) == 0 {
		return "", errBackupKeyEmpty
	}
	key, err := pbkdf2.Key(sha256.New, string(pass), []byte(backupMacSalt), backupMacIterations, sha256.Size)
	if err != nil {
		return "", fmt.Errorf("derive the key: %w", err)
	}
	defer clear(key)
	f, err := os.Open(filepath.Clean(file))
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	h := hmac.New(sha256.New, key)
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
