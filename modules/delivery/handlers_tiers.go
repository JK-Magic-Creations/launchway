package delivery

import (
	"context"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

func tierBodyOf(t Tier) TierBody {
	return TierBody{Key: t.Key, Label: t.Label, ProductionLike: t.ProductionLike, CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC()}
}

func (h *handlers) listTiers(ctx context.Context, call *api.OrgCall, _ api.None) (TierPage, error) {
	page, err := call.Page()
	if err != nil {
		return TierPage{}, err
	}
	after := ""
	if len(page.After) > 0 {
		after = page.After[0]
	}
	rows, err := h.ListTiers(ctx, call.Unit, after, page.Fetch())
	if err != nil {
		return TierPage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(t Tier) []string { return []string{t.Key} })
	out := TierPage{Items: make([]TierBody, 0, len(rows)), BuiltIn: []TierBody{}, NextCursor: next}
	defined := map[string]bool{}
	for _, t := range rows {
		out.Items = append(out.Items, tierBodyOf(t))
	}
	if after == "" {
		// The built-in tiers are listed with the first page, less the ones the Organization replaced, which the page or a later one lists.
		all, aerr := h.ListTiers(ctx, call.Unit, "", int32(MaxListedTiers))
		if aerr != nil {
			return TierPage{}, problem(aerr)
		}
		for _, t := range all {
			defined[t.Key] = true
		}
		for _, b := range BuiltInTiers() {
			if !defined[b.Key] {
				out.BuiltIn = append(out.BuiltIn, TierBody{Key: b.Key, Label: b.Label, ProductionLike: b.ProductionLike, BuiltIn: true})
			}
		}
	}
	return out, err
}

// MaxListedTiers is the most tiers read to say which built-in tiers an Organization replaced; the setting's maximum is the same.
const MaxListedTiers = 500

func (h *handlers) createTier(ctx context.Context, call *api.OrgCall, in NewTierBody) (TierBody, error) {
	t, err := h.CreateTier(ctx, call.Unit, in.Key, in.Label, in.ProductionLike)
	if err != nil {
		return TierBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetETag(tierETag(t))
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/delivery/tiers/" + t.Key)
	return tierBodyOf(t), nil
}

func (h *handlers) currentTier(ctx context.Context, call *api.OrgCall) (Tier, error) {
	t, err := h.FindTier(ctx, call.Unit, call.Path("tier"))
	if err != nil {
		return Tier{}, problem(err)
	}
	return t, call.CheckIfMatch(tierETag(t))
}

func (h *handlers) updateTier(ctx context.Context, call *api.OrgCall, in TierChangeBody) (TierBody, error) {
	t, err := h.currentTier(ctx, call)
	if err != nil {
		return TierBody{}, err
	}
	t, err = h.UpdateTier(ctx, call.Unit, t.Key, t.Version, TierChange{Label: in.Label, ProductionLike: in.ProductionLike})
	if err != nil {
		return TierBody{}, problem(err)
	}
	call.SetETag(tierETag(t))
	return tierBodyOf(t), nil
}

func (h *handlers) deleteTier(ctx context.Context, call *api.OrgCall, _ api.None) (api.None, error) {
	t, err := h.currentTier(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	if err = h.DeleteTier(ctx, call.Unit, t.Key, t.Version); err != nil {
		return api.None{}, problem(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (h *handlers) listFreezes(ctx context.Context, call *api.OrgCall, _ api.None) (FreezePage, error) {
	page, err := call.Page()
	if err != nil {
		return FreezePage{}, err
	}
	after := FirstFreezePage()
	if len(page.After) == 2 {
		end, perr := time.Parse(time.RFC3339Nano, page.After[0])
		id, uerr := parseUUID(page.After[1])
		if perr != nil || uerr != nil {
			return FreezePage{}, api.ErrCursor
		}
		after = FreezeCursor{End: end, ID: id}
	}
	env, _ := call.Query("environment")
	state, _ := call.Query("state")
	rows, err := h.ListFreezes(ctx, call.Unit, env, state == "current", after, page.Fetch())
	if err != nil {
		return FreezePage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(f Freeze) []string { return []string{f.EndsAt.UTC().Format(time.RFC3339Nano), f.ID.String()} })
	out := FreezePage{Items: make([]FreezeBody, 0, len(rows)), NextCursor: next}
	names, nerr := h.environmentNames(ctx, call, rows)
	if nerr != nil {
		return FreezePage{}, problem(nerr)
	}
	now := call.Unit.Now()
	for _, f := range rows {
		out.Items = append(out.Items, freezeBodyOf(f, names[f.EnvironmentID], now))
	}
	return out, err
}

func (h *handlers) createFreeze(ctx context.Context, call *api.OrgCall, in NewFreezeBody) (FreezeBody, error) {
	f, env, err := h.CreateFreeze(ctx, call.Unit, NewFreeze{Environment: in.Environment, Reason: strings.TrimSpace(in.Reason), StartsAt: in.StartsAt, EndsAt: in.EndsAt})
	if err != nil {
		return FreezeBody{}, problem(err)
	}
	call.SetStatus(201)
	return freezeBodyOf(f, env, call.Unit.Now()), nil
}

func (h *handlers) liftFreeze(ctx context.Context, call *api.OrgCall, _ EmptyBody) (FreezeBody, error) {
	id, err := parseUUID(call.Path("freeze"))
	if err != nil {
		return FreezeBody{}, problem(ErrNotFound)
	}
	f, err := h.LiftFreeze(ctx, call.Unit, id)
	if err != nil {
		return FreezeBody{}, problem(err)
	}
	names, nerr := h.environmentNames(ctx, call, []Freeze{f})
	if nerr != nil {
		return FreezeBody{}, problem(nerr)
	}
	return freezeBodyOf(f, names[f.EnvironmentID], call.Unit.Now()), nil
}
