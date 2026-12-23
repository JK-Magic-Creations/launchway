package secrets

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// maxConfigBytes bounds a store or ceiling file.
const maxConfigBytes = 1 << 20

// ErrConfig is the class of every error of a store or ceiling file. The text after it names the file and the fault and never a value
// the file holds.
var ErrConfig = errors.New("secrets: the configuration is not usable")

// ErrBadRule is a ceiling rule that is incomplete or does not parse.
const ErrBadRule Refusal = "secrets: a ceiling rule needs stores, keys, uses and, for git and registry, destinations"

// storeName is the form of a store's name: the part of a reference before the colon.
var storeName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)

// storeFile is the JSON of a Station's store file.
type storeFile struct {
	Stores []storeEntry `json:"stores"`
}

// envPrefix is the form of the prefix of an env store.
var envPrefix = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// storeEntry is one store of the store file. The fields after Values are those of the kinds env and vault; a field a kind does not take
// is refused.
type storeEntry struct {
	Name   string            `json:"name"`
	Kind   string            `json:"kind"`
	Dir    string            `json:"dir"`
	Values map[string]string `json:"values"`
	// env: a prefix that is put before every key.
	Prefix string `json:"prefix"`
	// vault
	Address       string   `json:"address"`
	Mount         string   `json:"mount"`
	KVVersion     int      `json:"kv_version"`
	Namespace     string   `json:"namespace"`
	CAFile        string   `json:"ca_file"`
	AllowNetworks []string `json:"allow_networks"`
	TokenFile     string   `json:"token_file"`
	TokenEnv      string   `json:"token_env"`
	Role          string   `json:"role"`
	JWTFile       string   `json:"jwt_file"`
	RoleIDFile    string   `json:"role_id_file"`
	SecretIDFile  string   `json:"secret_id_file"`
	AuthPath      string   `json:"auth_path"`
	// codecommit: the region, the endpoint when it is not the region's public one (a VPC endpoint), and whether the machine's
	// instance profile may be taken when there is no pod identity.
	Region          string `json:"region"`
	Endpoint        string `json:"endpoint"`
	InstanceProfile bool   `json:"instance_profile"`
	// kubernetes: the Secrets this store may read, each namespace/name.
	Secrets []string `json:"secrets"`
}

// ceilingFile is the JSON of a Station's ceiling file.
type ceilingFile struct {
	Rules []struct {
		Stores []string `json:"stores"`
		Keys   []string `json:"keys"`
		Uses   []Use    `json:"uses"`
		Hosts  []string `json:"hosts"`
		// Repositories, Branches and Events limit who reads: see Rule.
		Repositories []string `json:"repositories"`
		Branches     []string `json:"branches"`
		Events       []string `json:"events"`
	} `json:"rules"`
}

// readConfig reads a store or ceiling file once. The file must be a regular file that neither the group nor others can write (and, for
// a file that holds secrets, neither read), owned by uid, the Station's user, or by root, in a directory that neither the group nor
// others can write, and not larger than a megabyte; its JSON must have no field this package does not know. A fault is an ErrConfig
// that names the file and not what it holds.
func readConfig(path string, into any, private bool, uid int) (err error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("%w: %s: cannot be opened", ErrConfig, path)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	f, err := root.Open(filepath.Base(path))
	if err != nil {
		return fmt.Errorf("%w: %s: cannot be opened", ErrConfig, path)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("%w: %s: cannot be examined", ErrConfig, path)
	}
	if err = checkFile(path, info, private, uid); err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil || len(b) > maxConfigBytes {
		return fmt.Errorf("%w: %s: cannot be read or is over 1 MiB", ErrConfig, path)
	}
	defer clear(b)
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err = dec.Decode(into); err != nil {
		return fmt.Errorf("%w: %s: not the expected JSON", ErrConfig, path)
	}
	if _, err = dec.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: %s: text after the JSON", ErrConfig, path)
	}
	return nil
}

// StoreOptions is what the Station program gives the readers it opens: the lookup of its own environment (the one place that reads it),
// the clock, and the certificate authority files and networks that Vault stores name are read by the loader itself.
type StoreOptions struct {
	Lookup Lookup
	Clock  clock.Clock

	// AWS gives the credentials of the role the Station runs as, for a codecommit store; instanceProfile is the owner's word that
	// the machine's own role may be taken. Nil on a Station that offers none.
	AWS func(instanceProfile bool) (AWSCredentials, error)

	// reserved is the variables the stores of the file log in with (a Vault's token_env): no env store reads them.
	reserved []string
	// kubeCA is where the Pod's API certificate authority is, for a test; empty is DefaultKubernetesCAFile.
	kubeCA string
}

// LoadStores reads the Station's store file and opens its readers by name. The file may be read only by its owner. A kind is "file"
// (dir: a directory of files, one per key), "inline" (values: the secrets themselves, in the file, which is why the file must not be
// writable by others), "env" (the Station program's own environment, with an optional prefix) or "vault" (HashiCorp Vault or OpenBao).
func LoadStores(path string, opts StoreOptions) (map[string]Reader, error) {
	return loadStores(path, os.Getuid(), opts)
}

// loadStores is LoadStores for the Station's user uid, which a test can make differ from the owner of its files.
func loadStores(path string, uid int, opts StoreOptions) (map[string]Reader, error) {
	var sf storeFile
	if err := readConfig(path, &sf, true, uid); err != nil {
		return nil, err
	}
	for _, s := range sf.Stores {
		if s.TokenEnv != "" {
			opts.reserved = append(opts.reserved, s.TokenEnv)
		}
	}
	stores := make(map[string]Reader, len(sf.Stores))
	for _, s := range sf.Stores {
		if !storeName.MatchString(s.Name) {
			return nil, fmt.Errorf("%w: %s: a store name is lower-case letters, digits, - and _", ErrConfig, path)
		}
		if _, dup := stores[s.Name]; dup {
			return nil, fmt.Errorf("%w: %s: store %q is listed twice", ErrConfig, path, s.Name)
		}
		r, err := openStore(s, opts)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: store %q: %w", ErrConfig, path, s.Name, err)
		}
		stores[s.Name] = r
	}
	return stores, nil
}

// openStore opens the reader of one store, and refuses a field the kind does not take. The text of a refusal names a field and never a
// value.
func openStore(s storeEntry, opts StoreOptions) (Reader, error) {
	if bad := fieldsOutsideKind(s); bad != "" {
		return nil, fmt.Errorf("%s does not apply to a store of kind %s", bad, s.Kind)
	}
	switch s.Kind {
	case "file":
		if s.Dir == "" {
			return nil, errors.New("a store of kind file needs dir")
		}
		return FileReader{Dir: s.Dir}, nil
	case "inline":
		if len(s.Values) == 0 {
			return nil, errors.New("a store of kind inline needs values")
		}
		return InlineReader{Values: s.Values}, nil
	case "env":
		if opts.Lookup == nil {
			return nil, errors.New("this Station has no environment to read")
		}
		if !envPrefix.MatchString(s.Prefix) {
			return nil, errors.New("a store of kind env needs a prefix such as CI_: it reads only the variables whose names start with it")
		}
		return EnvReader{Prefix: s.Prefix, Lookup: opts.Lookup, Reserved: opts.reserved}, nil
	case "codecommit", "ecr":
		return openAWS(s, opts)
	case "vault":
		return openVault(s, opts)
	case "kubernetes":
		return openKubernetes(s, opts)
	}
	return nil, errors.New("a kind this Station cannot read")
}

// openAWS makes a store that uses the Station's AWS identity.
func openAWS(s storeEntry, opts StoreOptions) (Reader, error) {
	if opts.AWS == nil {
		return nil, errors.New("this Station has no AWS identity to use")
	}
	credentials, err := opts.AWS(s.InstanceProfile)
	if err != nil {
		return nil, err
	}
	if s.Kind == "codecommit" {
		return newCodeCommit(s.Region, s.Endpoint, credentials, opts.Clock)
	}
	client, err := storeClient(s, s.CAFile)
	if err != nil {
		return nil, err
	}
	return newECR(s.Region, s.Endpoint, credentials, client, opts.Clock)
}

// fieldsOutsideKind names the first field set that the store's kind does not take, or "".
func fieldsOutsideKind(s storeEntry) string {
	set := map[string]bool{
		"dir": s.Dir != "", "values": len(s.Values) != 0, "prefix": s.Prefix != "",
		"region": s.Region != "", "endpoint": s.Endpoint != "", "instance_profile": s.InstanceProfile,
		"address": s.Address != "", "mount": s.Mount != "", "kv_version": s.KVVersion != 0, "namespace": s.Namespace != "", "ca_file": s.CAFile != "",
		"allow_networks": len(s.AllowNetworks) != 0, "secrets": len(s.Secrets) != 0, "token_file": s.TokenFile != "", "token_env": s.TokenEnv != "", "role": s.Role != "",
		"jwt_file": s.JWTFile != "", "role_id_file": s.RoleIDFile != "", "secret_id_file": s.SecretIDFile != "", "auth_path": s.AuthPath != "",
	}
	takes := map[string][]string{
		"file":       {"dir"},
		"inline":     {"values"},
		"codecommit": {"region", "endpoint", "instance_profile"},
		"ecr":        {"region", "endpoint", "instance_profile", "ca_file", "allow_networks"},
		"env":        {"prefix"},
		"kubernetes": {"address", "ca_file", "allow_networks", "token_file", "secrets"},
		"vault": {"address", "mount", "kv_version", "namespace", "ca_file", "allow_networks", "token_file", "token_env", "role", "jwt_file",
			"role_id_file", "secret_id_file", "auth_path"},
	}
	for _, name := range slices.Sorted(maps.Keys(set)) {
		if set[name] && !slices.Contains(takes[s.Kind], name) {
			return name
		}
	}
	return ""
}

// storeClient makes the HTTP client of a store that is reached over the network: it has the Station's egress guard, which refuses
// private, loopback and link-local addresses unless the store names the networks it may reach (allow_networks), and it trusts the
// certificate authority the store names, besides the system's.
func storeClient(s storeEntry, caFile string) (*httpclient.Client, error) {
	// A store is asked at one address and never sent on to another: a redirect would carry its token with it.
	hopts := []httpclient.Option{httpclient.WithMaxRedirects(0)}
	if caFile != "" {
		pem, err := os.ReadFile(filepath.Clean(caFile))
		if err != nil {
			return nil, errors.New("ca_file cannot be read")
		}
		hopts = append(hopts, httpclient.WithExtraRoots(pem))
	}
	for _, n := range s.AllowNetworks {
		prefix, err := netip.ParsePrefix(n)
		if err != nil {
			return nil, errors.New("allow_networks holds an entry that is not a network such as 10.0.0.0/8")
		}
		hopts = append(hopts, httpclient.WithAllowedRange(httpclient.Range{Name: "store " + s.Name, Prefix: prefix}))
	}
	client, err := httpclient.New(vaultTimeout, hopts...)
	if err != nil {
		return nil, errors.New("the HTTP client cannot be made")
	}
	return client, nil
}

// openKubernetes makes the reader of a store of Kubernetes Secrets. With no address it is the in-cluster API, trusted by the
// certificate authority every pod is given.
func openKubernetes(s storeEntry, opts StoreOptions) (Reader, error) {
	ca := s.CAFile
	if ca == "" && s.Address == "" {
		ca = cmp.Or(opts.kubeCA, DefaultKubernetesCAFile)
	}
	client, err := storeClient(s, ca)
	if err != nil {
		return nil, err
	}
	return NewKubernetesReader(KubernetesConfig{Address: s.Address, TokenFile: s.TokenFile, Secrets: s.Secrets, Client: client})
}

// openVault makes the Vault reader of a store.
func openVault(s storeEntry, opts StoreOptions) (Reader, error) {
	client, err := storeClient(s, s.CAFile)
	if err != nil {
		return nil, err
	}
	return NewVaultReader(VaultConfig{
		Address: s.Address, Mount: s.Mount, KVVersion: s.KVVersion, Namespace: s.Namespace, Client: client, Lookup: opts.Lookup, Clock: opts.Clock,
		Login: VaultLogin{TokenFile: s.TokenFile, TokenEnv: s.TokenEnv, Role: s.Role, JWTFile: s.JWTFile, RoleIDFile: s.RoleIDFile, SecretIDFile: s.SecretIDFile, AuthPath: s.AuthPath},
	})
}

// LoadCeiling reads the Station's ceiling file.
func LoadCeiling(path string) (Ceiling, error) {
	return loadCeiling(path, os.Getuid())
}

// loadCeiling is LoadCeiling for the Station's user uid.
func loadCeiling(path string, uid int) (Ceiling, error) {
	var cf ceilingFile
	if err := readConfig(path, &cf, false, uid); err != nil {
		return Ceiling{}, err
	}
	rules := make([]Rule, 0, len(cf.Rules))
	for _, r := range cf.Rules {
		rules = append(rules, Rule{Stores: r.Stores, Keys: r.Keys, Uses: r.Uses, Hosts: r.Hosts, Repositories: r.Repositories, Branches: r.Branches, Events: r.Events})
	}
	c, err := NewCeiling(rules)
	if err != nil {
		return Ceiling{}, fmt.Errorf("%w: %s: %w", ErrConfig, path, err)
	}
	return c, nil
}

// checkFile refuses a configuration file whose kind, mode, owner or directory could let another user read what it holds or change what
// it says.
func checkFile(path string, info fs.FileInfo, private bool, uid int) error {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s: not a regular file", ErrConfig, path)
	}
	perm := info.Mode().Perm()
	if perm&0o022 != 0 {
		return fmt.Errorf("%w: %s: writable by the group or others", ErrConfig, path)
	}
	if private && perm&0o077 != 0 {
		return fmt.Errorf("%w: %s: readable by the group or others", ErrConfig, path)
	}
	if owner, known := ownerOf(info); !known || (owner != 0 && int64(owner) != int64(uid)) {
		return fmt.Errorf("%w: %s: not owned by this Station's user or by root", ErrConfig, path)
	}
	if dir, err := os.Stat(filepath.Dir(path)); err != nil || dir.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%w: %s: in a directory the group or others can write", ErrConfig, path)
	}
	return nil
}
