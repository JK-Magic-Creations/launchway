package mcp

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// listed returns the tools the caller may list: the ones the server's own Authorizer allows the token to call here. A destructive
// tool is allowed only to one who has the right, and a decision is in no set. The answer is kept for the cache's time.
func (e *Endpoint) listed(ctx context.Context, in *api.Inner, set *toolSet) ([]*tool, error) {
	key := cacheKey{token: in.Principal().TokenRef.String(), organization: in.Organization(), contract: in.ContractVersion()}
	if names, ok := e.cache.get(key); ok {
		return pick(set, names), nil
	}
	var names []string
	for _, t := range set.ordered {
		ok, err := in.May(ctx, t.op)
		if err != nil {
			return nil, err
		}
		if ok {
			names = append(names, t.name)
		}
	}
	e.cache.put(key, names)
	return pick(set, names), nil
}

func pick(set *toolSet, names []string) []*tool {
	out := make([]*tool, 0, len(names))
	for _, n := range names {
		if t := set.byName[n]; t != nil {
			out = append(out, t)
		}
	}
	return out
}

func (e *Endpoint) listResult(m message, v string, tools []*tool, contractVersion string) answer {
	items := make([]any, len(tools))
	for i, t := range tools {
		items[i] = t.listed(v)
	}
	result := map[string]any{"tools": items}
	if stateless(v) {
		result["ttlMs"] = int(e.opts.ListTTL.Milliseconds())
		result["cacheScope"] = "private"
	}
	return succeed(m.ID, e.finish(v, contractVersion, result))
}
