package keys

// SecretRef names where a secret is kept: the store, the key in it and, when the store holds several values under one key, the
// field. It is a reference and never the value. It has no field that can hold a value, so a configuration that holds one can
// never hold a secret's text, whoever writes it.
type SecretRef struct {
	Store string `json:"store"`
	Key   string `json:"key"`
	Field string `json:"field,omitempty"`
}
