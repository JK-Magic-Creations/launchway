package webauthn

import (
	"encoding/base64"
	"errors"
	"testing"
)

// The client data is read by the exact names of its members: a member twice in another case, a member that differs only in case
// from a checked one, text that is not UTF-8, a top origin even when null, and a checked member of the wrong type are refused, so
// two readers of the same bytes cannot see two different values.
func TestTheClientDataIsReadByTheExactNamesOfItsMembers(t *testing.T) {
	rp := RelyingParty{ID: "launchway.test", Origin: "https://launchway.test"}
	challenge := []byte("the-challenge-of-the-ceremony-32")
	c := base64.RawURLEncoding.EncodeToString(challenge)
	good := `{"type":"webauthn.get","challenge":"` + c + `","origin":"https://launchway.test","crossOrigin":false,"other":1}`
	if err := rp.clientData([]byte(good), "webauthn.get", challenge); err != nil {
		t.Fatalf("good client data: %v", err)
	}
	for name, text := range map[string]string{
		"a member twice":                   `{"type":"webauthn.get","challenge":"` + c + `","origin":"https://launchway.test","origin":"https://launchway.test"}`,
		"a member twice in another case":   `{"type":"webauthn.get","challenge":"` + c + `","origin":"https://evil.test","Origin":"https://launchway.test"}`,
		"a checked member in another case": `{"type":"webauthn.get","challenge":"` + c + `","origin":"https://launchway.test","TopOrigin":"https://evil.test"}`,
		"an unchecked member twice":        `{"type":"webauthn.get","challenge":"` + c + `","origin":"https://launchway.test","x":1,"X":2}`,
		"a null top origin":                `{"type":"webauthn.get","challenge":"` + c + `","origin":"https://launchway.test","topOrigin":null}`,
		"a top origin":                     `{"type":"webauthn.get","challenge":"` + c + `","origin":"https://launchway.test","topOrigin":"https://launchway.test"}`,
		"cross origin":                     `{"type":"webauthn.get","challenge":"` + c + `","origin":"https://launchway.test","crossOrigin":true}`,
		"cross origin null":                `{"type":"webauthn.get","challenge":"` + c + `","origin":"https://launchway.test","crossOrigin":null}`,
		"a null origin":                    `{"type":"webauthn.get","challenge":"` + c + `","origin":null}`,
		"a type that is not text":          `{"type":1,"challenge":"` + c + `","origin":"https://launchway.test"}`,
		"invalid UTF-8":                    `{"type":"webauthn.get","challenge":"` + c + `","origin":"https://launchway.test","x":"` + "\xff" + `"}`,
		"not an object":                    `["webauthn.get"]`,
	} {
		if err := rp.clientData([]byte(text), "webauthn.get", challenge); !errors.Is(err, ErrClientData) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
