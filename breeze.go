package breeze

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/middleware"
)

// Config holds the package's settings.
type Config struct {
	// PasswordTimeout is how long a confirmed password stays confirmed before
	// RequirePassword asks for it again. AUTH_PASSWORD_TIMEOUT sets it in
	// seconds, and it is three hours unless set, as in Laravel.
	PasswordTimeout time.Duration

	// FrontendURL is the origin of a separate frontend, such as a Next.js
	// application, that authenticates against the API stack with cookies.
	// FRONTEND_URL sets it. When it is set, Breeze lets that origin call every
	// path with credentials, and the API stack's handlers send users there
	// after they verify their email or open a password reset link.
	FrontendURL string
}

// Breeze is the Laravel for Go package. Install it with laravel.Options.Packages.
type Breeze struct {
	configure []func(cfg *Config)
	cfg       Config
}

// New returns the package. Each configure function changes the settings that
// the package read from the environment.
func New(configure ...func(cfg *Config)) *Breeze {
	return &Breeze{configure: configure}
}

// Register installs the package in an application.
func (b *Breeze) Register(app *laravel.Registrar) error {
	env := app.Env()
	b.cfg = Config{
		PasswordTimeout: time.Duration(env.Int("AUTH_PASSWORD_TIMEOUT", 10800)) * time.Second,
		FrontendURL:     strings.TrimRight(env.String("FRONTEND_URL", ""), "/"),
	}
	for _, change := range b.configure {
		change(&b.cfg)
	}

	if b.cfg.PasswordTimeout <= 0 {
		return fmt.Errorf("the password timeout must be positive: set AUTH_PASSWORD_TIMEOUT to a number of seconds")
	}
	if b.cfg.FrontendURL != "" {
		u, err := url.Parse(b.cfg.FrontendURL)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return fmt.Errorf("FRONTEND_URL %q is not an absolute URL like https://app.example.com", b.cfg.FrontendURL)
		}

		origin := u.Scheme + "://" + u.Host
		app.Middleware(func(m *laravel.Middleware) {
			m.Replace(middleware.HandleCORS{
				Paths:            []string{"*"},
				AllowedOrigins:   []string{origin},
				AllowCredentials: true,
			})
		})
	}

	app.Services(b)
	app.Commands(&InstallCommand{})
	app.Middleware(func(m *laravel.Middleware) {
		m.Web.Append(RouteName{})
	})
	app.ViewFuncs(viewFuncs)

	return nil
}

// Config returns the settings the package registered with.
func (b *Breeze) Config() Config {
	return b.cfg
}

// From returns the Breeze package that ctx's application installed. It panics
// if the application didn't list the package in laravel.Options.Packages.
func From(ctx context.Context) *Breeze {
	return laravel.ServicesOf[*Breeze](ctx)
}

// FrontendURL returns the FRONTEND_URL joined with path, such as
// FrontendURL(r, "/dashboard?verified=1"), or path alone when no frontend URL
// is set.
func FrontendURL(ctx context.Context, path string) string {
	base := From(ctx).cfg.FrontendURL
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	return base + path
}
