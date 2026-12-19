package api

import (
	"context"
	_ "embed"
	"encoding/json"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

//go:embed mcp.yaml
var mcpContract []byte

// mcpModule is the operation of the tools endpoint, which the server serves only when it was given an endpoint (Config.MCP): without
// one the contract has no such route. It is a module of the API part with one operation and no database.
type mcpModule struct{ endpoint MCPEndpoint }

func (mcpModule) Name() string { return "mcp" }

func (mcpModule) Contract() contract.Fragment {
	return contract.Fragment{Name: "mcp", Data: mcpContract}
}

func (m mcpModule) Register(r *Registry) error {
	return HandleOrg(r, "mcpCall", func(ctx context.Context, oc *OrgCall, message json.RawMessage) (json.RawMessage, error) {
		in := innerOf(ctx)
		if in == nil {
			return nil, notFound()
		}
		status, body, err := m.endpoint.Serve(ctx, in, message)
		if err != nil {
			return nil, err
		}
		oc.SetStatus(status)
		return body, nil
	})
}
