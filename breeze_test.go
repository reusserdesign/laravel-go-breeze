package breeze_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/schema"
	"go.laravel.com/web"

	breeze "github.com/reusserdesign/laravel-go-breeze"
)

type User struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	return u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}

	return *u.RememberToken
}

func (u User) HasVerifiedEmail() bool {
	return u.EmailVerifiedAt != nil
}

func (u User) EmailForVerification() string {
	return u.Email
}

func createUsersTable(ctx context.Context) error {
	return schema.Create(ctx, "users", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("email").Unique()
		table.Timestamp("email_verified_at").Nullable()
		table.String("password")
		table.RememberToken()
		table.Timestamps()
	})
}

func newApp(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"DATABASE_URL":   "sqlite::memory:",
			"SESSION_DRIVER": "memory",
			"CACHE_STORE":    "memory",
			"BCRYPT_ROUNDS":  "4",
		}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, laravel.Options{
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: []db.Migration{{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable}},
		Packages:   []laravel.Package{breeze.New()},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Web.Append(auth.Session[User]{})
		},
		Views: fstest.MapFS{
			"page.html": {Data: []byte(`{{if routeIs "dash*"}}on dashboard{{else}}elsewhere{{end}}`)},
		},
		Routes: laravel.Routes{
			Web: func(route *routing.Router, _ *config.Config) {
				route.Get("/login", text("login")).Name("login")
				route.Get("/dashboard", view).Name("dashboard")
				route.Get("/profile", view).Name("profile")

				route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
					route.Get("/confirm-password", text("confirm")).Name("password.confirm")
					route.Post("/confirm-password", func(r *web.Request) *web.Response {
						breeze.ConfirmPassword(r)

						return auth.RedirectIntended("/dashboard")
					})

					route.Middleware(breeze.RequirePassword{}).Get("/billing", text("billing"))
					route.Middleware(breeze.RequirePassword{Timeout: time.Minute}).Get("/danger", text("danger"))
				})
			},
		},
	}, with...)
}

func text(body string) web.Handler {
	return func(*web.Request) *web.Response { return web.Text(body) }
}

func view(*web.Request) *web.Response {
	return web.View("page", nil)
}

func createUser(t *testing.T, client *laraveltest.Client) User {
	t.Helper()

	user := User{
		Name:     "Taylor",
		Email:    "taylor@example.com",
		Password: "$2a$04$1ccOQNvDy1FR.6zFzbV7deLyaTIQ0ZLUqHd8IWBlx3G3e8n6c2cOy",
	}
	if err := model.Create(client.Context(), &user); err != nil {
		t.Fatal(err)
	}

	return user
}

func TestRequirePasswordSendsUnconfirmedUsersToConfirmTheirPassword(t *testing.T) {
	client := newApp(t)
	user := createUser(t, client)

	client.ActingAs(&user).Get("/billing").AssertRedirect("/confirm-password")
}

func TestRequirePasswordAnswersJSONWith423(t *testing.T) {
	client := newApp(t)
	user := createUser(t, client)

	client.ActingAs(&user).WithHeader("Accept", "application/json").Get("/billing").AssertStatus(http.StatusLocked)
}

func TestRequirePasswordSendsGuestsToLogIn(t *testing.T) {
	client := newApp(t)

	client.Get("/billing").AssertRedirect("/login")
}

func TestAConfirmedPasswordLetsTheUserThroughUntilTheTimeout(t *testing.T) {
	client := newApp(t)
	user := createUser(t, client)

	client.ActingAs(&user).Get("/billing").AssertRedirect("/confirm-password")
	client.ActingAs(&user).Post("/confirm-password", nil).AssertRedirectContains("/billing")
	client.ActingAs(&user).Get("/billing").AssertOK().AssertSee("billing")

	client.Travel(2 * time.Hour)
	client.ActingAs(&user).Get("/billing").AssertOK()

	client.Travel(2 * time.Hour)
	client.ActingAs(&user).Get("/billing").AssertRedirect("/confirm-password")
}

func TestARouteMayShortenTheTimeout(t *testing.T) {
	client := newApp(t)
	user := createUser(t, client)

	client.ActingAs(&user).Post("/confirm-password", nil)
	client.ActingAs(&user).Get("/danger").AssertOK()

	client.Travel(2 * time.Minute)
	client.ActingAs(&user).Get("/danger").AssertRedirect("/confirm-password")
}

func TestThePasswordTimeoutComesFromTheEnvironment(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"AUTH_PASSWORD_TIMEOUT": "60"}))
	user := createUser(t, client)

	client.ActingAs(&user).Post("/confirm-password", nil)
	client.Travel(2 * time.Minute)
	client.ActingAs(&user).Get("/billing").AssertRedirect("/confirm-password")
}

func TestRouteIsMatchesTheCurrentRoutesName(t *testing.T) {
	client := newApp(t)

	client.Get("/dashboard").AssertOK().AssertSee("on dashboard")
	client.Get("/profile").AssertOK().AssertSee("elsewhere")
}

func TestFrontendURLAllowsCredentialedCORSFromTheFrontend(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"FRONTEND_URL": "http://localhost:3000/"}))

	client.Do(preflight(t, "http://localhost:3000")).
		AssertHeader("Access-Control-Allow-Origin", "http://localhost:3000").
		AssertHeader("Access-Control-Allow-Credentials", "true")

	client.Do(preflight(t, "https://evil.example")).
		AssertHeaderMissing("Access-Control-Allow-Origin")

	if got := breeze.FrontendURL(client.Context(), "dashboard"); got != "http://localhost:3000/dashboard" {
		t.Fatalf("FrontendURL = %q, want http://localhost:3000/dashboard", got)
	}
}

func preflight(t *testing.T, origin string) *http.Request {
	t.Helper()

	req, err := http.NewRequest(http.MethodOptions, "/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", origin)
	req.Header.Set("Access-Control-Request-Method", "POST")

	return req
}

func TestAnInvalidFrontendURLStopsTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(map[string]string{"FRONTEND_URL": "localhost:3000"}),
		Packages: []laravel.Package{breeze.New()},
	})

	if err == nil || !strings.Contains(err.Error(), "FRONTEND_URL") {
		t.Fatalf("got %v, want an error about FRONTEND_URL", err)
	}
}

func TestTheInstallCommandIsRegistered(t *testing.T) {
	client := newApp(t)

	client.Command("breeze:install --help").AssertSuccessful().AssertOutputContains("react, vue, html, or api")
}
