package mcp

import (
	"context"
	"slices"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// listed returns the tools the caller may list: the ones the server's own Authorizer allows the token to call here. A destructive
// tool is allowed only to one who has the right, and a decision is in no set. The answer is kept for the cache's time.
//
// The grouping assumes that the Authorizer's answer is the same for every operation with one permission and safety; an Authorizer that
// reads the operation's id or method (api.PerOperationAuthorizer) is asked about each tool instead, so a list never shows what the
// call would refuse. The server's own Authorizer reads neither (a test reads its source to keep it so).
//
// What a miss costs: one question to the Authorizer for each distinct pair of permission and safety among the tools (a few dozen
// for the contract today, however many tools there are), never one for each tool; the Authorizer's own cost for one question (one
// read of the caller's roles, in the access part) is then paid that many times. A hit costs one lookup under the cache's lock.
func (e *Endpoint) listed(ctx context.Context, in *api.Inner, set *toolSet) ([]*tool, error) {
	key := cacheKey{token: in.Principal().TokenRef.String(), organization: in.Organization(), contract: in.ContractVersion()}
	if names, ok := e.cache.get(key); ok {
		return pick(set, names), nil
	}
	var names []string
	grouped := in.GroupsAuthorization()
	for _, g := range set.groups {
		if grouped {
			ok, err := in.May(ctx, g.op)
			if err != nil {
				return nil, err
			}
			if ok {
				for _, t := range g.tools {
					names = append(names, t.name)
				}
			}
			continue
		}
		// The Authorizer reads more than the permission and the safety: each tool is asked about by itself.
		for _, t := range g.tools {
			ok, err := in.May(ctx, t.op)
			if err != nil {
				return nil, err
			}
			if ok {
				names = append(names, t.name)
			}
		}
	}
	slices.Sort(names)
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
