package migcheck

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Class is what a table, a column or a kind of stored object holds, as far as the harm of showing it goes. Every table and every
// column has exactly one, declared in the migration that makes it (docs/classification.md).
type Class string

// The five classes, strictest first.
const (
	// ClassSecret is a value that grants access or proves identity: a key, a token, a password. Held only sealed, or as a reference
	// to where the customer keeps it.
	ClassSecret Class = "secret"
	// ClassPersonal is data about a person. Held sealed (or as a reference or a blind index), with a purpose and a retention.
	ClassPersonal Class = "personal"
	// ClassCustomerContent is what a customer made or sent to the platform: code, logs, artifacts, files. Held sealed, or in a
	// store whose encryption is declared.
	ClassCustomerContent Class = "customer-content"
	// ClassOperational is what the platform itself produces to run: ids, states, counters, timestamps. Held in the clear.
	ClassOperational Class = "operational"
	// ClassPublic is what anyone may see: it is shown to everyone who asks.
	ClassPublic Class = "public"
)

// Classes lists the classes, strictest first.
func Classes() []Class {
	return []Class{ClassSecret, ClassPersonal, ClassCustomerContent, ClassOperational, ClassPublic}
}

// rank is how strict a class is: a higher number is stricter.
func (c Class) rank() int {
	i := slices.Index(Classes(), c)
	if i < 0 {
		return -1
	}
	return len(Classes()) - i
}

// sensitive says the class may not be held in the clear.
func (c Class) sensitive() bool { return c.rank() >= ClassCustomerContent.rank() }

// Enc is how a column of a sensitive class is protected.
type Enc string

// The ways a column is protected. A column of class operational or public has none (Enc is empty): it is in the clear.
const (
	// EncSealed is a crypt.Sealed: an envelope under the Organization's data key, bound to its row.
	EncSealed Enc = "sealed"
	// EncBlind is a blind index of a sealed column: a keyed HMAC for lookup by equality.
	EncBlind Enc = "blind"
	// EncRef is a reference with no value: the platform holds where the customer keeps the thing, never the thing.
	EncRef Enc = "ref"
	// EncWrapped is a data key wrapped by a key-encryption key, in a table listed for it in quality/rules.json.
	EncWrapped Enc = "wrapped"
	// EncBlob is the key of an object in a blob store whose encryption is declared in quality/stores.json.
	EncBlob Enc = "blob"
)

// Encs lists the ways, for messages.
func Encs() []Enc { return []Enc{EncSealed, EncBlind, EncRef, EncWrapped, EncBlob} }

// suffix is the ending a column has to end in for each way: the name is what the queries, the generated types and this check
// recognise a sealed column by, in both directions.
func (e Enc) suffix() string {
	switch e {
	case EncSealed:
		return "_sealed"
	case EncBlind:
		return "_bidx"
	case EncRef:
		return "_ref"
	case EncWrapped:
		return "_wrapped"
	case EncBlob:
		return "_object"
	}
	return ""
}

// allowed lists the ways each class may be protected; a class that may be in the clear lists none.
func (c Class) allowed() []Enc {
	switch c {
	case ClassSecret:
		return []Enc{EncSealed, EncRef, EncWrapped}
	case ClassPersonal:
		return []Enc{EncSealed, EncBlind, EncRef}
	case ClassCustomerContent:
		return []Enc{EncSealed, EncBlind, EncBlob}
	}
	return nil
}

// Declaration is what one COMMENT says: the grammar is `key=value` pairs, separated by a semicolon and a space.
//
//	class=personal; enc=sealed; purpose=signing in; retention=30d
//
// A table says its class and what it is about; a column says its class and, as the class needs, how it is protected, what for
// and for how long.
type Declaration struct {
	Class     Class
	Enc       Enc
	About     string
	Purpose   string
	Retention string
	Note      string
	BlindOf   string
	Store     string
	Reencrypt string
}

func declarationKeys() []string {
	return []string{"class", "enc", "about", "purpose", "retention", "note", "blind_of", "store", "reencrypt"}
}

func valueText() *regexp.Regexp {
	return regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ,.:/()+_-]{0,299}$`)
}

func retentionText() *regexp.Regexp {
	return regexp.MustCompile(`^([1-9][0-9]{0,3}[hdy]|org-lifetime|row-lifetime)$`)
}

// ParseDeclaration reads the text of a COMMENT. It is strict: an unknown key, a key twice, an empty value, a character outside
// letters, digits, spaces and , . : / ( ) + _ - , or a missing class is refused, with the reason.
func ParseDeclaration(text string) (Declaration, error) {
	pairs, err := declarationPairs(text)
	if err != nil {
		return Declaration{}, err
	}
	d := Declaration{
		Class: Class(pairs["class"]), Enc: Enc(pairs["enc"]), About: pairs["about"], Purpose: pairs["purpose"], Retention: pairs["retention"],
		Note: pairs["note"], BlindOf: pairs["blind_of"], Store: pairs["store"], Reencrypt: pairs["reencrypt"],
	}
	if _, ok := pairs["class"]; !ok {
		return d, fmt.Errorf("there is no class=")
	}
	if !slices.Contains(Classes(), d.Class) {
		return d, fmt.Errorf("the class %q is none of %v", d.Class, Classes())
	}
	if d.Enc != "" && !slices.Contains(Encs(), d.Enc) {
		return d, fmt.Errorf("enc=%s is none of %v", d.Enc, Encs())
	}
	return d, nil
}

// declarationPairs splits the text into its key=value pairs, refusing what the grammar does not allow.
func declarationPairs(text string) (map[string]string, error) {
	pairs := map[string]string{}
	for _, part := range strings.Split(text, "; ") {
		key, value, ok := strings.Cut(part, "=")
		_, twice := pairs[key]
		switch {
		case !ok || !slices.Contains(declarationKeys(), key):
			return nil, fmt.Errorf("%q is not key=value with one of the keys %s", part, strings.Join(declarationKeys(), ", "))
		case twice:
			return nil, fmt.Errorf("the key %s is given twice", key)
		case !valueText().MatchString(value) || strings.HasSuffix(value, " "):
			return nil, fmt.Errorf("the value of %s is empty or has a character the grammar does not allow (letters, digits, spaces and , . : / ( ) + _ -)", key)
		}
		pairs[key] = value
	}
	return pairs, nil
}
