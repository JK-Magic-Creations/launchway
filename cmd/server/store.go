package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/filesystem"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/s3"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// storeID is the name placements use for the server's one store.
const storeID = "primary"

// storeTimeout bounds one request to an object store, the longest a client may have; the blob part bounds its calls more tightly.
const storeTimeout = httpclient.MaxTimeout

// errCredentials: the file of the object store's access key is not the JSON the server reads.
var errCredentials = errors.New(`server: the blob store's credentials file is not {"access_key_id": "...", "secret_access_key": "..."} (and optionally "session_token")`)

// openStores makes the one store the configuration names. It reaches nothing: the self-check at start does (blob.CheckStores).
func openStores(a storeArgs, clk clock.Clock) (*blob.Stores, error) {
	st, err := openStore(a, clk)
	if err != nil {
		return nil, fmt.Errorf("the blob store: %w", err)
	}
	return blob.NewStores(blob.StoreSpec{ID: storeID, Region: a.region, Store: st})
}

func openStore(a storeArgs, clk clock.Clock) (store.Store, error) {
	if a.dir != "" {
		return filesystem.New(a.dir)
	}
	creds, err := readCredentials(a.credentialsFile)
	if err != nil {
		return nil, err
	}
	opts := make([]httpclient.Option, 0, len(a.allowed))
	for i, p := range a.allowed {
		opts = append(opts, httpclient.WithAllowedRange(httpclient.Range{Name: fmt.Sprintf("blob-store-%d", i+1), Prefix: p}))
	}
	client, err := httpclient.New(storeTimeout, append(opts, httpclient.WithMaxRedirects(0))...)
	if err != nil {
		return nil, err
	}
	return s3.New(s3.Config{Endpoint: a.endpoint, Region: a.s3Region, Bucket: a.bucket, Prefix: a.prefix, Credentials: creds, Client: client, Clock: clk})
}

// readCredentials reads the object store's access key from its file; the values go nowhere but the signer.
func readCredentials(path string) (s3.Credentials, error) {
	text, err := readSecret(path)
	if err != nil {
		return s3.Credentials{}, err
	}
	defer clear(text)
	var file struct {
		AccessKeyID     string `json:"access_key_id"`
		SecretAccessKey string `json:"secret_access_key"`
		SessionToken    string `json:"session_token"`
	}
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&file); err != nil || file.AccessKeyID == "" || file.SecretAccessKey == "" {
		return s3.Credentials{}, errCredentials
	}
	return s3.Credentials{AccessKeyID: file.AccessKeyID, SecretAccessKey: file.SecretAccessKey, SessionToken: file.SessionToken}, nil
}
