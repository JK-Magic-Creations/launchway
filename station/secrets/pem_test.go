package secrets

import "encoding/pem"

// pemEncode is a certificate in DER form as the PEM text of a ca_file.
func pemEncode(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}
