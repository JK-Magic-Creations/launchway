package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Provider kinds.
const (
	KindBuiltin    = "builtin"
	KindServiceNow = "servicenow"
	KindREST       = "rest"
	KindCode       = "code"
)

// Kinds lists what can be in charge.
var Kinds = []string{KindBuiltin, KindServiceNow, KindREST, KindCode}

// CodeRunner runs the step of a code connection: the operation and its payload go in, JSON comes out.
type CodeRunner func(ctx context.Context, cfg CodeConfig, op string, payload json.RawMessage) (json.RawMessage, error)

func strict(raw []byte, into any) error {
	if len(strings.TrimSpace(string(raw))) == 0 {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	return dec.Decode(into)
}

// NewProvider builds the provider a connection names. config is the connection's settings, secret its credentials
// (both JSON); client reaches the CMDB (the egress guard's); run runs a code connection's step.
func NewProvider(kind string, config, secret []byte, client *http.Client, run CodeRunner) (Provider, error) {
	switch kind {
	case KindServiceNow:
		var cfg ServiceNowConfig
		var sec ServiceNowSecret
		if err := strict(config, &cfg); err != nil {
			return nil, fmt.Errorf("the ServiceNow settings: %v", err)
		}
		if err := strict(secret, &sec); err != nil {
			return nil, fmt.Errorf("the ServiceNow credentials: %v", err)
		}
		return NewServiceNow(cfg, sec, client)
	case KindREST:
		var cfg RESTConfig
		var sec RESTSecret
		if err := strict(config, &cfg); err != nil {
			return nil, fmt.Errorf("the connection's settings: %v", err)
		}
		if err := strict(secret, &sec); err != nil {
			return nil, fmt.Errorf("the connection's credentials: %v", err)
		}
		return NewREST(cfg, sec, client)
	case KindCode:
		var cfg CodeConfig
		if err := strict(config, &cfg); err != nil {
			return nil, fmt.Errorf("the connection's settings: %v", err)
		}
		if cfg.Flight == "" || cfg.Step == "" {
			return nil, errors.New("a code connection names the Repository and the step that answers")
		}
		if run == nil {
			return nil, errors.New("running code is not available on this server")
		}
		return NewCode(func(ctx context.Context, op string, payload json.RawMessage) (json.RawMessage, error) {
			return run(ctx, cfg, op, payload)
		}), nil
	}
	return nil, fmt.Errorf("%q is not a kind of connection: use one of %s", kind, strings.Join(Kinds, ", "))
}

// CheckConnection checks settings and credentials before they are saved, without reaching the CMDB.
func CheckConnection(kind string, config, secret []byte) error {
	if kind == KindBuiltin {
		return nil
	}
	_, err := NewProvider(kind, config, secret, http.DefaultClient, func(context.Context, CodeConfig, string, json.RawMessage) (json.RawMessage, error) {
		return nil, errors.New("not run when checking")
	})
	return err
}
