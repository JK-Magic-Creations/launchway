package api_test

import (
	"context"
	"io/fs"
	"net/http"
	"os"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// widgetsModule keeps its objects in the database (the widgets table of the test fixture), so that the tests of the wall use real
// stored rows in two Organizations and not a list in memory.
type widgetsModule struct{}

type widget struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	// Secret is a field the contract does not have; it is left out when empty, so the start-up check of the examples cannot see it.
	Secret string `json:"secret,omitempty"`
}

type newWidget struct {
	Name string `json:"name"`
}

type widgetPage struct {
	Items      []widget `json:"items"`
	NextCursor *string  `json:"next_cursor"`
}

func (widgetsModule) Name() string { return "widgets" }

func (widgetsModule) Contract() contract.Fragment {
	data, err := fs.ReadFile(os.DirFS("."), "contract/testdata/widgets.yaml")
	if err != nil {
		return contract.Fragment{Name: "widgets"}
	}
	return contract.Fragment{Name: "widgets", Data: data}
}

func (widgetsModule) Register(r *api.Registry) error {
	for _, step := range []error{
		api.HandleOrg(r, "listWidgets", listWidgets),
		api.HandleOrg(r, "createWidget", createWidget),
		api.HandleOrg(r, "getWidget", getWidget),
		api.HandleOrg(r, "renameWidget", renameWidget),
		api.HandleOrg(r, "deleteWidget", deleteWidget),
		api.HandleOrgStream(r, "watchWidgets", watchWidgets),
		api.HandleOrgStream(r, "stampWidgets", stampWidgets),
		api.Handle(r, "pingWidgets", pingWidgets),
	} {
		if step != nil {
			return step
		}
	}
	return nil
}

func asWidget(w fixturedb.FixtureWidget) widget {
	return widget{ID: w.ID.String(), Name: w.Name, State: "open"}
}

func widgetID(call *api.OrgCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("widget"))
	if err != nil {
		return uuid.Nil, api.NewError("not_found", "There is no such widget.")
	}
	return id, nil
}

func listWidgets(ctx context.Context, call *api.OrgCall, _ api.None) (widgetPage, error) {
	page, err := call.Page()
	if err != nil {
		return widgetPage{}, err
	}
	rows, err := fixturedb.New(call.Tx).ListWidgets(ctx, call.Scope.Organization().ID())
	if err != nil {
		return widgetPage{}, err
	}
	var after []fixturedb.FixtureWidget
	for _, row := range rows {
		if page.After == nil || row.Name > page.After[0] {
			after = append(after, row)
		}
	}
	after = after[:min(len(after), int(page.Fetch()))]
	items, next, err := api.Paginate(page, after, func(w fixturedb.FixtureWidget) []string { return []string{w.Name, w.ID.String()} })
	out := widgetPage{Items: []widget{}, NextCursor: next}
	for _, row := range items {
		out.Items = append(out.Items, asWidget(row))
	}
	return out, err
}

func createWidget(ctx context.Context, call *api.OrgCall, in newWidget) (widget, error) {
	row, err := fixturedb.New(call.Tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: call.Scope.Organization().ID(), ID: uuid.New(), Name: in.Name})
	if err != nil {
		return widget{}, err
	}
	call.SetStatus(http.StatusCreated)
	return asWidget(row), nil
}

func getWidget(ctx context.Context, call *api.OrgCall, _ api.None) (widget, error) {
	id, err := widgetID(call)
	if err != nil {
		return widget{}, err
	}
	row, err := fixturedb.New(call.Tx).GetWidget(ctx, fixturedb.GetWidgetParams{OrgID: call.Scope.Organization().ID(), ID: id})
	return asWidget(row), err
}

func renameWidget(ctx context.Context, call *api.OrgCall, in newWidget) (widget, error) {
	id, err := widgetID(call)
	if err != nil {
		return widget{}, err
	}
	row, err := fixturedb.New(call.Tx).RenameWidget(ctx, fixturedb.RenameWidgetParams{OrgID: call.Scope.Organization().ID(), ID: id, Name: in.Name})
	out := asWidget(row)
	if in.Name == "leak" {
		out.Secret = "s3cret-value"
	}
	return out, err
}

func deleteWidget(ctx context.Context, call *api.OrgCall, _ api.None) (api.None, error) {
	id, err := widgetID(call)
	if err != nil {
		return api.None{}, err
	}
	gone, err := fixturedb.New(call.Tx).DeleteWidget(ctx, fixturedb.DeleteWidgetParams{OrgID: call.Scope.Organization().ID(), ID: id})
	if err == nil && gone == 0 {
		err = api.NewError("not_found", "There is no such widget.")
	}
	call.SetStatus(http.StatusNoContent)
	return api.None{}, err
}

// watchWidgets says hello, sends one event for each widget the Organization has when it opens, and then waits to be told to stop.
func watchWidgets(ctx context.Context, call *api.StreamCall, st *api.Stream) error {
	if err := st.Send("hello", map[string]string{"principal": nameOf(call.Principal.ID)}); err != nil {
		return err
	}
	var rows []fixturedb.FixtureWidget
	err := call.Work(ctx, true, func(ctx context.Context, tx tenancy.Tx) (err error) {
		rows, err = fixturedb.New(tx).ListWidgets(ctx, call.Scope.Organization().ID())
		return err
	})
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err = st.Send("widget", asWidget(row)); err != nil {
			return err
		}
	}
	<-ctx.Done()
	return nil
}

// stampWidgets makes a widget through the stream's own door, says so, and waits to be told to stop.
func stampWidgets(ctx context.Context, call *api.StreamCall, st *api.Stream) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	err = call.Work(ctx, false, func(ctx context.Context, tx tenancy.Tx) error {
		_, cerr := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: call.Scope.Organization().ID(), ID: id, Name: "stamped"})
		return cerr
	})
	if err != nil {
		return err
	}
	if err = st.Send("stamped", map[string]string{"name": "stamped"}); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}

// pingWidgets changes something outside every Organization, through the one door a global handler has.
func pingWidgets(ctx context.Context, call *api.Call, _ struct{}) (api.None, error) {
	call.SetStatus(http.StatusNoContent)
	err := call.Platform(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := fixturedb.New(tx).CountVisibleWidgets(ctx)
		return err
	})
	return api.None{}, err
}
