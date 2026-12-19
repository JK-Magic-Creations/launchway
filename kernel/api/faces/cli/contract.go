package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// ErrNoContract means the server did not give a contract and none is saved.
var ErrNoContract = errors.New("cli: the server gave no contract and none is saved")

// saved is a contract kept in the cache folder.
type saved struct {
	ETag     string          `json:"etag"`
	Contract json.RawMessage `json:"contract"`
}

// cachePath is the file that holds the contract of a server, named by a hash of the server's address.
func cachePath(cacheDir, server string) string {
	sum := sha256.Sum256([]byte(server))
	return filepath.Join(cacheDir, "launchway", "contracts", hex.EncodeToString(sum[:12])+".json")
}

// contractFor reads the contract of the server and makes the commands from it. It asks the server every time, sending the ETag of the
// saved copy, so a server that changed is followed at once and an unchanged one costs a short answer; a 200 is saved by server. A
// contract is parsed and linted before it is saved or used, and one that fails stops the program: it is never replaced by an older one.
// When the server cannot be reached the saved copy is used and stale says so.
func (c *conn) contractFor(ctx context.Context, cacheDir string) (contractResult, error) {
	path := ""
	var have saved
	if cacheDir != "" {
		path = cachePath(cacheDir, c.server)
		if data, rerr := os.ReadFile(path); rerr == nil && json.Unmarshal(data, &have) != nil {
			have = saved{}
		}
	}
	req := faces.Request{Method: http.MethodGet, Path: "/v1/openapi.json", Header: http.Header{}}
	if have.ETag != "" {
		req.Header.Set("If-None-Match", have.ETag)
	}
	plainConn := *c
	plainConn.token = "" // the contract is public: no credential goes with the request for it
	res, err := plainConn.send(ctx, req)
	switch {
	case errors.Is(err, ErrUnreachable) && len(have.Contract) > 0:
		cat, berr := faces.Build(have.Contract)
		return contractResult{cat: cat, stale: true}, berr
	case err != nil:
		return contractResult{}, err
	case res.status == http.StatusNotModified && len(have.Contract) > 0:
		cat, berr := faces.Build(have.Contract)
		return contractResult{cat: cat}, berr
	case res.status != http.StatusOK:
		return contractResult{}, fmt.Errorf("%w: the server answered %d", ErrNoContract, res.status)
	}
	cat, err := faces.Build(res.body)
	if err != nil {
		return contractResult{}, err
	}
	got := contractResult{cat: cat}
	if path != "" {
		// A server that sends no ETag is asked again in full every time, and the copy is replaced.
		got.keepErr = keep(path, saved{ETag: res.header.Get("ETag"), Contract: res.body})
	}
	return got, nil
}

// contractResult is the contract of a server made into commands: stale says the saved copy was used because the server could not be
// reached, and keepErr that the copy could not be saved (which does not stop a command).
type contractResult struct {
	cat     *faces.Catalog
	stale   bool
	keepErr error
}

// keep writes the saved contract to its file, for its owner only.
func keep(path string, s saved) error {
	data, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("cli: %w", err)
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cli: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".contract-*")
	if err != nil {
		return fmt.Errorf("cli: %w", err)
	}
	name := tmp.Name()
	if err = tmp.Chmod(0o600); err == nil {
		_, err = tmp.Write(data)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		if rerr := os.Remove(name); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = errors.Join(err, rerr)
		}
		return fmt.Errorf("cli: %w", err)
	}
	return nil
}
