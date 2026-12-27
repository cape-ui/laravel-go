package datagrid_test

import (
	"encoding/json"
	"net/url"
	"testing"

	"go.laravel.com/model"

	"github.com/cape-ui/laravel-go/datagrid"
	"github.com/cape-ui/laravel-go/internal/testapp"
)

func TestTheAddressOfATableOnlyAsksForWhatIsOnOffer(t *testing.T) {
	newest := datagrid.Listing{Sortable: []string{"name", "created"}, Sort: "created", Descending: true}
	short := datagrid.Listing{Sortable: []string{"name"}, Sort: "name", PerPage: []int{15, 25}}

	for address, check := range map[string]struct {
		listing datagrid.Listing
		want    datagrid.State
	}{
		"": {newest, datagrid.State{Sort: "created", Dir: "desc", Page: 1, PerPage: 50}},
		"q=+acme+&sort=name&dir=asc&page=3&perPage=30": {newest, datagrid.State{Q: "acme", Sort: "name", Dir: "asc", Page: 3, PerPage: 30}},
		"sort=password&dir=up&page=-2&perPage=5000":    {newest, datagrid.State{Sort: "created", Dir: "desc", Page: 1, PerPage: 50}},
		"perPage=50":        {short, datagrid.State{Sort: "name", Dir: "asc", Page: 1, PerPage: 15}},
		"perPage=25&page=x": {short, datagrid.State{Sort: "name", Dir: "asc", Page: 1, PerPage: 25}},
	} {
		query, err := url.ParseQuery(address)
		if err != nil {
			t.Fatal(err)
		}
		if got := check.listing.State(query); got != check.want {
			t.Errorf("%q asks for %+v, want %+v", address, got, check.want)
		}
	}
}

func TestAPageSizeOutsideTheOfferFallsBack(t *testing.T) {
	for given, want := range map[int]int{5: 5, 200: 200, 0: 50, 1000: 50} {
		if got := datagrid.PerPage(given); got != want {
			t.Errorf("%d became %d, want %d", given, got, want)
		}
	}
}

func TestRowsCarryWhatThePaginationShows(t *testing.T) {
	client := newApp(t)
	first := testapp.Member(t, client).ID
	for range 6 {
		testapp.Member(t, client)
	}
	query := model.Query[testapp.User]().OrderBy("id")
	position := datagrid.Each(func(user testapp.User) int64 { return user.ID - first + 1 })

	for name, check := range map[string]struct {
		page int
		want string
	}{
		"the first page":      {1, `{"rows":[1,2,3,4,5],"meta":{"paginated":true,"total":7,"page":1,"perPage":5,"lastPage":2,"from":1,"to":5}}`},
		"the last page":       {2, `{"rows":[6,7],"meta":{"paginated":true,"total":7,"page":2,"perPage":5,"lastPage":2,"from":6,"to":7}}`},
		"a page past the end": {9, `{"rows":[6,7],"meta":{"paginated":true,"total":7,"page":2,"perPage":5,"lastPage":2,"from":6,"to":7}}`},
	} {
		rows, err := datagrid.Paginate(client.Context(), query.Paginate, datagrid.State{Page: check.page, PerPage: 5}, position)
		if err != nil {
			t.Fatal(err)
		}
		assertJSON(t, name, rows, check.want)
	}

	none, err := datagrid.Paginate(client.Context(), query.WhereEq("name", "Nobody").Paginate, datagrid.State{Page: 1, PerPage: 5}, position)
	if err != nil {
		t.Fatal(err)
	}
	assertJSON(t, "no rows", none, `{"rows":[],"meta":{"paginated":true,"total":0,"page":1,"perPage":5,"lastPage":1,"from":null,"to":null}}`)
	assertJSON(t, "all rows", datagrid.All([]int{4, 5}), `{"rows":[4,5],"meta":{"paginated":false,"total":2,"page":1,"perPage":2,"lastPage":1,"from":1,"to":2}}`)
}

func assertJSON(t *testing.T, name string, value any, want string) {
	t.Helper()

	got, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s: got %s, want %s", name, got, want)
	}
}
