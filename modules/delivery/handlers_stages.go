package delivery

import (
	"context"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

func stageBodyOf(t Stage) StageBody {
	return StageBody{Key: t.Key, Label: t.Label, ProductionLike: t.ProductionLike, CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC()}
}

func (h *handlers) listStages(ctx context.Context, call *api.OrgCall, _ api.None) (StagePage, error) {
	page, err := call.Page()
	if err != nil {
		return StagePage{}, err
	}
	after := ""
	if len(page.After) > 0 {
		after = page.After[0]
	}
	rows, err := h.ListStages(ctx, call.Unit, after, page.Fetch())
	if err != nil {
		return StagePage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(t Stage) []string { return []string{t.Key} })
	out := StagePage{Items: make([]StageBody, 0, len(rows)), BuiltIn: []StageBody{}, NextCursor: next}
	defined := map[string]bool{}
	for _, t := range rows {
		out.Items = append(out.Items, stageBodyOf(t))
	}
	if after == "" {
		// The built-in tiers are listed with the first page, less the ones the Organization replaced, which the page or a later one lists.
		all, aerr := h.ListStages(ctx, call.Unit, "", int32(MaxListedStages))
		if aerr != nil {
			return StagePage{}, problem(aerr)
		}
		for _, t := range all {
			defined[t.Key] = true
		}
		for _, b := range BuiltInStages() {
			if !defined[b.Key] {
				out.BuiltIn = append(out.BuiltIn, StageBody{Key: b.Key, Label: b.Label, ProductionLike: b.ProductionLike, BuiltIn: true})
			}
		}
	}
	return out, err
}

// MaxListedStages is the most tiers read to say which built-in tiers an Organization replaced; the setting's maximum is the same.
const MaxListedStages = 500

func (h *handlers) createStage(ctx context.Context, call *api.OrgCall, in NewStageBody) (StageBody, error) {
	t, err := h.CreateStage(ctx, call.Unit, in.Key, in.Label, in.ProductionLike)
	if err != nil {
		return StageBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetETag(stageETag(t))
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/delivery/tiers/" + t.Key)
	return stageBodyOf(t), nil
}

func (h *handlers) currentStage(ctx context.Context, call *api.OrgCall) (Stage, error) {
	t, err := h.FindStage(ctx, call.Unit, call.Path("tier"))
	if err != nil {
		return Stage{}, problem(err)
	}
	return t, call.CheckIfMatch(stageETag(t))
}

func (h *handlers) updateStage(ctx context.Context, call *api.OrgCall, in StageChangeBody) (StageBody, error) {
	t, err := h.currentStage(ctx, call)
	if err != nil {
		return StageBody{}, err
	}
	t, err = h.UpdateStage(ctx, call.Unit, t.Key, t.Version, StageChange(in))
	if err != nil {
		return StageBody{}, problem(err)
	}
	call.SetETag(stageETag(t))
	return stageBodyOf(t), nil
}

func (h *handlers) deleteStage(ctx context.Context, call *api.OrgCall, _ api.None) (api.None, error) {
	t, err := h.currentStage(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	if err = h.DeleteStage(ctx, call.Unit, t.Key, t.Version); err != nil {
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
	now := call.Unit.Now()
	for _, f := range rows {
		out.Items = append(out.Items, freezeBodyOf(f, now))
	}
	return out, err
}

func (h *handlers) createFreeze(ctx context.Context, call *api.OrgCall, in NewFreezeBody) (FreezeBody, error) {
	f, _, err := h.CreateFreeze(ctx, call.Unit, NewFreeze{Environment: in.Environment, Reason: strings.TrimSpace(in.Reason), StartsAt: in.StartsAt, EndsAt: in.EndsAt})
	if err != nil {
		return FreezeBody{}, problem(err)
	}
	call.SetStatus(201)
	return freezeBodyOf(f, call.Unit.Now()), nil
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
	return freezeBodyOf(f, call.Unit.Now()), nil
}

func (h *handlers) setEnvironmentStage(ctx context.Context, call *api.OrgCall, in StageSetBody) (EnvironmentBody, error) {
	e, err := h.current(ctx, call)
	if err != nil {
		return EnvironmentBody{}, err
	}
	e, err = h.SetStage(ctx, call.Unit, e.ID, e.Version, in.Stage)
	if err != nil {
		return EnvironmentBody{}, problem(err)
	}
	call.SetETag(etagOf(e))
	return h.view(ctx, call, e)
}

func (h *handlers) getDefaults(ctx context.Context, call *api.OrgCall, _ api.None) (DefaultsBody, error) {
	d, err := h.Defaults(ctx, call.Unit)
	return defaultsBody(d), problem(err)
}

func (h *handlers) setDefaults(ctx context.Context, call *api.OrgCall, in DefaultsBody) (DefaultsBody, error) {
	d, err := h.SetDefaults(ctx, call.Unit, Defaults{ChangeMode: in.Change, SelfApproval: in.SelfApproval, EmergencyRollback: in.EmergencyRollback})
	return defaultsBody(d), problem(err)
}

func defaultsBody(d Defaults) DefaultsBody {
	return DefaultsBody{Change: d.ChangeMode, SelfApproval: d.SelfApproval, EmergencyRollback: d.EmergencyRollback}
}
