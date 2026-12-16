package keys

import (
	"encoding/json"
	"reflect"
	"testing"
)

// A reference names a secret and never holds one: its fields are the store, the key and the field, and no other. A value
// field would let a configuration hold a secret's text, so the test names the fields it has.
func TestASecretReferenceHoldsNoValue(t *testing.T) {
	var names []string
	typ := reflect.TypeFor[SecretRef]()
	for i := range typ.NumField() {
		names = append(names, typ.Field(i).Name)
	}
	if got := names; !reflect.DeepEqual(got, []string{"Store", "Key", "Field"}) {
		t.Errorf("the fields of a reference: %v", got)
	}
}

// The reference has the same wire form for every module: the store, the key and the field, the field left out when it is empty.
func TestASecretReferenceHasOneWireForm(t *testing.T) {
	b, err := json.Marshal(SecretRef{Store: "vault", Key: "apps/git/robot"})
	if err != nil || string(b) != `{"store":"vault","key":"apps/git/robot"}` {
		t.Errorf("the wire form: %s, %v", b, err)
	}
}
