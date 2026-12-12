package migcheck

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

// The encryption a kind of store declares.
const (
	// StoreEnvelopePerOrganization means every object is sealed under the data key of the Organization that owns it, before it is
	// written (kernel/crypt), so the store holds ciphertext it cannot read.
	StoreEnvelopePerOrganization = "envelope-per-organization"
	// StoreProviderManaged means the store encrypts what it holds with a key the operator manages (server-side encryption): the
	// operator, not the Organization, holds the key. A store that says this cannot give a customer custody of their own key.
	StoreProviderManaged = "provider-managed"
	// StoreNotEncrypted means the store holds bytes as they are. Only public and operational objects may be in it.
	StoreNotEncrypted = "none"
)

// StoreKind is one kind of stored object that is not a database column: logs, artifacts, uploads. The part that builds the storage
// registers each kind in quality/stores.json with the class it may hold and how it is encrypted; a column that holds the key of an
// object (enc=blob) names the kind it lives in.
type StoreKind struct {
	// Name is the kind, lower case with hyphens.
	Name string `json:"name"`
	// Class is the strictest class an object of this kind may be.
	Class Class `json:"class"`
	// Encryption is one of the three constants above.
	Encryption string `json:"encryption"`
	// KeyCustody is who holds the keys: "platform" (the operator's key service) or "customer-capable" (an Organization may bring its
	// own key-encryption key, and the object is unreadable to the platform once the customer revokes it).
	KeyCustody string `json:"key_custody"`
	// Reason says what the kind is for and why it holds the class it does.
	Reason string `json:"reason"`
}

// StoreFile is the content of quality/stores.json.
type StoreFile struct {
	Kinds []StoreKind `json:"kinds"`
}

func storeName() *regexp.Regexp { return regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`) }

// ParseStores reads a stores file. An unknown field is refused, so a kind cannot grow a second way of saying it is safe.
func ParseStores(name string, text []byte) ([]StoreKind, error) {
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.DisallowUnknownFields()
	var file StoreFile
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	seen := map[string]bool{}
	for _, k := range file.Kinds {
		switch {
		case !storeName().MatchString(k.Name):
			return nil, fmt.Errorf("%s: the store kind %q is not lower case words joined by hyphens", name, k.Name)
		case seen[k.Name]:
			return nil, fmt.Errorf("%s: the store kind %s is registered twice", name, k.Name)
		case !slices.Contains(Classes(), k.Class):
			return nil, fmt.Errorf("%s: %s has the class %q, which is none of %v", name, k.Name, k.Class, Classes())
		case !slices.Contains([]string{StoreEnvelopePerOrganization, StoreProviderManaged, StoreNotEncrypted}, k.Encryption):
			return nil, fmt.Errorf("%s: %s declares the encryption %q, which is none of %s, %s, %s", name, k.Name, k.Encryption, StoreEnvelopePerOrganization, StoreProviderManaged, StoreNotEncrypted)
		case k.Encryption == StoreNotEncrypted && k.Class.sensitive():
			return nil, fmt.Errorf("%s: %s is class %s and declares no encryption: a store without encryption holds public and operational objects only", name, k.Name, k.Class)
		case k.Encryption == StoreProviderManaged && k.Class.sensitive():
			return nil, fmt.Errorf("%s: %s is class %s with encryption the operator manages: secret, personal and customer-content objects are sealed per Organization, so that shredding an Organization's keys destroys them (%s)", name, k.Name, k.Class, StoreEnvelopePerOrganization)
		case !slices.Contains([]string{"platform", "customer-capable"}, k.KeyCustody):
			return nil, fmt.Errorf("%s: %s names the key custody %q, which is none of platform, customer-capable", name, k.Name, k.KeyCustody)
		case k.KeyCustody == "customer-capable" && k.Encryption != StoreEnvelopePerOrganization:
			return nil, fmt.Errorf("%s: %s says customer-capable but does not seal per Organization: a customer's key can be used only for what is sealed under its Organization's data key", name, k.Name)
		case k.Reason == "":
			return nil, fmt.Errorf("%s: %s has no reason", name, k.Name)
		}
		seen[k.Name] = true
	}
	return file.Kinds, nil
}

// LoadStores reads the file of store kinds. A file that is not there is an empty list: no store has registered.
func LoadStores(path string) ([]StoreKind, error) {
	text, err := os.ReadFile(filepath.Clean(path))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the store kinds: %w", err)
	}
	return ParseStores(path, text)
}

func (r Rules) storeKind(name string) (StoreKind, bool) {
	for _, k := range r.Stores {
		if k.Name == name {
			return k, true
		}
	}
	return StoreKind{}, false
}

// WrappedKeyTable is a table that may hold a column of wrapped keys (enc=wrapped), with the reason.
type WrappedKeyTable struct {
	Table  string `json:"table"`
	Reason string `json:"reason"`
}

func (r Rules) wrappedKeyTable(key string) bool {
	return slices.ContainsFunc(r.WrappedKeyTables, func(w WrappedKeyTable) bool { return w.Table == key })
}
