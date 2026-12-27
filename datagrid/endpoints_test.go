package datagrid_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/cape-ui/laravel-go/datagrid"
	"github.com/cape-ui/laravel-go/internal/testapp"
)

var views = datagrid.ViewProfiles{
	Section: "invoices",
	Fields:  []datagrid.Field{datagrid.Text("q"), datagrid.OneOf("status", []string{"open", "paid"})},
	Limit:   2,
}

var preferences = datagrid.Preferences{
	Section: "invoices",
	Settings: []datagrid.Setting{
		datagrid.Columns("number", "customer", "total"),
		datagrid.Number("perPage", 10, 100, 30),
		datagrid.Toggle("dense", false),
	},
}

func newApp(t *testing.T) *laraveltest.Client {
	t.Helper()

	return testapp.New(t, func(route *routing.Router) {
		register(route, "/invoices", views)
		route.Put("/invoices/preferences", preferences.Update)

		elsewhere := views
		elsewhere.Table, elsewhere.RefLength = "table_views", 8
		register(route, "/elsewhere", elsewhere)

		closed := views
		closed.Authorize = func(*web.Request) error { return auth.Deny("Closed.") }
		register(route, "/closed", closed)
	})
}

func register(route *routing.Router, prefix string, views datagrid.ViewProfiles) {
	route.Post(prefix+"/views", views.Store)
	route.Patch(prefix+"/views/{profile}", views.Update)
	route.Delete(prefix+"/views/{profile}", views.Destroy)
}

func save(t *testing.T, client *laraveltest.Client, name string) string {
	t.Helper()

	var ref string
	client.PostJSON("/invoices/views", map[string]any{"name": name, "payload": map[string]any{}}).
		AssertOK().
		AssertJSONPathWhere("data.profile.ref", func(given string) bool {
			ref = given

			return len(given) == 10
		})

	return ref
}

func TestSavingAViewAnswersWithTheViewAndTheCompleteList(t *testing.T) {
	client := newApp(t)
	member := client.ActingAs(testapp.Member(t, client))

	member.PostJSON("/invoices/views", map[string]any{
		"name":    " Open this month ",
		"payload": map[string]any{"status": "open", "secret": "x"},
	}).
		AssertOK().
		AssertJSONPath("data.profile.name", "Open this month").
		AssertJSONPath("data.profile.is_default", false).
		AssertJSONPath("data.profile.payload", map[string]any{"status": "open"}).
		AssertJSONCount("data.profiles", 1)
}

func TestAPayloadHasToBeAnObject(t *testing.T) {
	client := newApp(t)
	member := client.ActingAs(testapp.Member(t, client))

	for _, payload := range []any{nil, "text", 5} {
		member.PostJSON("/invoices/views", map[string]any{"name": "View", "payload": payload}).AssertInvalid("payload")
	}
	member.PostJSON("/invoices/views", map[string]any{"name": "View"}).AssertInvalid("payload")
	member.PostJSON("/invoices/views", map[string]any{"payload": map[string]any{}}).AssertInvalid("name")
	member.PostJSON("/invoices/views", map[string]any{"name": strings.Repeat("x", 61), "payload": map[string]any{}}).AssertInvalid("name")

	member.PostJSON("/invoices/views", map[string]any{"name": "View", "payload": []any{}}).
		AssertOK().
		AssertJSONPath("data.profile.payload", map[string]any{})
}

func TestAViewIsRenamedAndOverwritten(t *testing.T) {
	client := newApp(t)
	member := client.ActingAs(testapp.Member(t, client))
	ref := save(t, member, "First")

	member.PatchJSON("/invoices/views/"+ref, map[string]any{"payload": map[string]any{"q": "acme"}}).
		AssertOK().
		AssertJSONPath("data.profile.name", "First").
		AssertJSONPath("data.profile.payload", map[string]any{"q": "acme"})
	member.PatchJSON("/invoices/views/"+ref, map[string]any{"name": "Acme"}).
		AssertOK().
		AssertJSONPath("data.profile.name", "Acme").
		AssertJSONPath("data.profiles.0.payload", map[string]any{"q": "acme"})

	member.PatchJSON("/invoices/views/"+ref, map[string]any{"name": ""}).AssertInvalid("name")
	member.PatchJSON("/invoices/views/"+ref, map[string]any{"payload": nil}).AssertInvalid("payload")
	member.PatchJSON("/invoices/views/"+ref, map[string]any{}).AssertOK()
}

func TestAtMostOneViewPerPersonAndTableIsTheDefault(t *testing.T) {
	client := newApp(t)
	user := testapp.Member(t, client)
	member := client.ActingAs(user)
	first, second := save(t, member, "First"), save(t, member, "Second")

	member.PatchJSON("/invoices/views/"+first, map[string]any{"is_default": true}).AssertOK()
	member.PatchJSON("/invoices/views/"+second, map[string]any{"is_default": true}).
		AssertOK().
		AssertJSONPath("data.profiles.0.is_default", false).
		AssertJSONPath("data.profiles.1.is_default", true)

	opened, err := views.Default(client.Context(), user.ID)
	if err != nil || opened == nil || opened.Ref != second {
		t.Fatalf("the table opens on %v (%v), want %s", opened, err, second)
	}

	member.PatchJSON("/invoices/views/"+second, map[string]any{"is_default": false}).AssertOK()
	if opened, err = views.Default(client.Context(), user.ID); err != nil || opened != nil {
		t.Fatalf("the table opens on %v (%v), want none", opened, err)
	}
}

func TestOnlyTheOwnerMayChangeOrRemoveAView(t *testing.T) {
	client := newApp(t)
	owner := testapp.Member(t, client)
	other := testapp.Member(t, client)
	ref := save(t, client.ActingAs(owner), "Mine")

	client.ActingAs(other).PatchJSON("/invoices/views/"+ref, map[string]any{"name": "Taken"}).AssertForbidden()
	client.ActingAs(other).DeleteJSON("/invoices/views/" + ref).AssertForbidden()
	client.ActingAs(owner).DeleteJSON("/elsewhere/views/" + ref).AssertForbidden()
	client.ActingAs(owner).DeleteJSON("/invoices/views/unknown").AssertForbidden()

	shared, err := views.Shared(client.Context(), ref, other.ID)
	if err != nil || shared == nil || shared.Name != "Mine" || shared.Owned {
		t.Fatalf("the link opened %v (%v)", shared, err)
	}
	if own, err := views.Shared(client.Context(), ref, owner.ID); err != nil || own != nil {
		t.Fatalf("the owner's own view counts as shared: %v (%v)", own, err)
	}
	if list, err := views.For(client.Context(), other.ID); err != nil || len(list) != 0 {
		t.Fatalf("the view shows up in somebody else's list: %v (%v)", list, err)
	}
}

func TestRemovingAViewAnswersWithTheRemainingListAndTheLimitIsEnforced(t *testing.T) {
	client := newApp(t)
	member := client.ActingAs(testapp.Member(t, client))
	ref := save(t, member, "One")
	save(t, member, "Two")

	member.PostJSON("/invoices/views", map[string]any{"name": "Three", "payload": map[string]any{}}).
		AssertInvalidMessage("name", "You have reached the maximum number of saved views.")
	member.DeleteJSON("/invoices/views/"+ref).
		AssertOK().
		AssertJSONCount("data.profiles", 1).
		AssertJSONMissingPath("data.profile")
}

func TestViewsMayLiveInATableOfTheApplicationsOwn(t *testing.T) {
	client := newApp(t)
	member := client.ActingAs(testapp.Member(t, client))

	member.PostJSON("/elsewhere/views", map[string]any{"name": "Mine", "payload": map[string]any{}}).
		AssertOK().
		AssertJSONPathWhere("data.profile.ref", func(ref string) bool { return len(ref) == 8 })
	client.AssertDatabaseCount("table_views", 1).AssertDatabaseEmpty(datagrid.ViewProfilesTable)
}

func TestGuestsAndRefusedRequestsWriteNothing(t *testing.T) {
	client := newApp(t)
	view := map[string]any{"name": "Mine", "payload": map[string]any{}}

	client.PostJSON("/invoices/views", view).AssertUnauthorized()
	client.PutJSON("/invoices/preferences", map[string]any{"key": "perPage", "value": 50}).AssertUnauthorized()
	client.ActingAs(testapp.Member(t, client)).PostJSON("/closed/views", view).AssertForbidden()
	client.AssertDatabaseEmpty(datagrid.ViewProfilesTable).AssertDatabaseEmpty(datagrid.PreferencesTable)
}

func TestViewsAndPreferencesWrittenByThePHPPackageStayValid(t *testing.T) {
	client := newApp(t)
	user := testapp.Member(t, client)
	err := errors.Join(
		db.Table(datagrid.ViewProfilesTable).Insert(client.Context(),
			db.Values{"public_ref": "k3J9xQ2mPa", "user_id": user.ID, "section": "invoices", "name": "All", "payload": `[]`, "is_default": false},
			db.Values{"public_ref": "a3J9xQ2mPb", "user_id": user.ID, "section": "invoices", "name": "Open", "payload": `{"status":"open"}`, "is_default": true},
		),
		db.Table(datagrid.PreferencesTable).Insert(client.Context(),
			db.Values{"user_id": user.ID, "section": "invoices", "key": "columns", "value": `"-total"`},
			db.Values{"user_id": user.ID, "section": "invoices", "key": "perPage", "value": `50`},
			db.Values{"user_id": user.ID, "section": "invoices", "key": "dense", "value": nil},
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	list, err := views.For(client.Context(), user.ID)
	want := []datagrid.Profile{
		{Ref: "k3J9xQ2mPa", Name: "All", Payload: datagrid.Payload{}},
		{Ref: "a3J9xQ2mPb", Name: "Open", IsDefault: true, Payload: datagrid.Payload{"status": "open"}},
	}
	if err != nil || !reflect.DeepEqual(list, want) {
		t.Fatalf("got %v (%v), want %v", list, err, want)
	}

	chosen, err := preferences.For(client.Context(), user.ID)
	if err != nil || !reflect.DeepEqual(chosen, map[string]any{"columns": "-total", "perPage": 50, "dense": false}) {
		t.Fatalf("got %v (%v)", chosen, err)
	}
}

func TestAPreferenceIsKeptPerPersonAndRefusedWhenItDoesNotFit(t *testing.T) {
	client := newApp(t)
	user := testapp.Member(t, client)
	member := client.ActingAs(user)

	member.PutJSON("/invoices/preferences", map[string]any{"key": "perPage", "value": 50}).AssertOK().AssertExactJSON(map[string]any{"data": map[string]any{"perPage": 50}})
	member.PutJSON("/invoices/preferences", map[string]any{"key": "perPage", "value": 100}).AssertOK()
	member.PutJSON("/invoices/preferences", map[string]any{"key": "perPage", "value": 5000}).AssertInvalidMessage("value", "Not a valid value for perPage.")
	member.PutJSON("/invoices/preferences", map[string]any{"key": "perPage", "value": []int{50}}).AssertInvalid("value")
	member.PutJSON("/invoices/preferences", map[string]any{"key": "perPage"}).AssertInvalid("value")
	member.PutJSON("/invoices/preferences", map[string]any{"key": "unknown", "value": 1}).AssertInvalid("key")
	member.PutJSON("/invoices/preferences", map[string]any{"key": "columns", "value": "-total, customer"}).AssertOK().AssertJSONPath("data.columns", "-total,customer")
	member.PutJSON("/invoices/preferences", map[string]any{"key": "columns", "value": ""}).AssertOK().AssertJSONPath("data.columns", "")

	client.AssertDatabaseCount(datagrid.PreferencesTable, 2)

	chosen, err := preferences.For(client.Context(), user.ID)
	if err != nil || !reflect.DeepEqual(chosen, map[string]any{"columns": "", "perPage": 100, "dense": false}) {
		t.Fatalf("got %v (%v)", chosen, err)
	}
	if others, err := preferences.For(client.Context(), user.ID+1); err != nil || others["perPage"] != 30 {
		t.Fatalf("somebody else got %v (%v)", others, err)
	}
}
