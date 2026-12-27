package testapp

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/schema"
)

type User struct {
	model.Model

	ID        int64
	Name      string `search:"text"`
	Email     string `search:"text"`
	Password  string
	IsAdmin   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (u User) AuthIdentifier() string  { return strconv.FormatInt(u.ID, 10) }
func (u User) AuthPassword() string    { return u.Password }
func (User) AuthRememberToken() string { return "" }

var members atomic.Int64

func New(t testing.TB, routes func(route *routing.Router), with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{"DATABASE_URL": cmp.Or(os.Getenv("DATABASE_URL"), "sqlite::memory:")}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, laravel.Options{
		Drivers:    []db.Driver{sqlite.Driver, mysql.Driver, postgres.Driver},
		Migrations: []db.Migration{{Name: "2026_01_01_000000_create_test_tables", Run: createTables}},
		Searchable: []any{User{}},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Web.Append(auth.Session[User]{})
		},
		Routes: laravel.Routes{
			Web: func(route *routing.Router, _ *config.Config) {
				routes(route.Middleware(auth.Authenticate{}))
			},
		},
	}, with...)
}

func Member(t testing.TB, client *laraveltest.Client, change ...func(user *User)) *User {
	t.Helper()

	number := members.Add(1)
	user := User{Name: fmt.Sprintf("Member %d", number), Email: fmt.Sprintf("member%d@example.com", number), Password: "secret"}
	for _, apply := range change {
		apply(&user)
	}
	if err := model.Create(client.Context(), &user); err != nil {
		t.Fatal(err)
	}

	return &user
}

func createTables(ctx context.Context) error {
	err := schema.Create(ctx, "users", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("email").Unique()
		table.String("password")
		table.Boolean("is_admin").Default(false)
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	for _, name := range []string{"datatable_view_profiles", "table_views"} {
		err = schema.Create(ctx, name, func(table *schema.Blueprint) {
			table.ID()
			table.String("public_ref").Length(10).Unique()
			table.ForeignID("user_id").Nullable()
			table.String("section").Length(60)
			table.String("name").Length(60)
			table.JSON("payload")
			table.Boolean("is_default").Default(false)
			table.Timestamps()
		})
		if err != nil {
			return err
		}
	}

	return schema.Create(ctx, "datatable_preferences", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id")
		table.String("section").Length(60)
		table.String("key").Length(60)
		table.JSON("value").Nullable()
		table.Timestamps()
		table.Unique("user_id", "section", "key")
	})
}
