package breeze

import (
	"net/http"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

const (
	// confirmedKey is the session key that holds the Unix time when the user
	// last confirmed their password, the same key Laravel uses.
	confirmedKey = "auth.password_confirmed_at"

	// intendedKey is the session key that auth.RedirectIntended reads.
	intendedKey = "url.intended"
)

// RequirePassword is a middleware that asks the logged-in user to confirm
// their password before they reach sensitive pages, such as one that changes
// billing details. It is Laravel's password.confirm middleware:
//
//	route.Middleware(auth.Authenticate{}, breeze.RequirePassword{}).Group(func(route *routing.Router) {
//		route.Get("/settings/billing", billing.Show)
//	})
//
// A user who confirmed their password within the timeout passes through.
// Others are sent to the route named "password.confirm", and a GET request's
// URL is saved so auth.RedirectIntended returns them to it. A request that
// expects JSON receives 423 Locked instead.
type RequirePassword struct {
	// Timeout overrides the package's PasswordTimeout for these routes.
	Timeout time.Duration
}

// Handle checks the session for a recent password confirmation.
func (m RequirePassword) Handle(r *web.Request, next web.Next) *web.Response {
	if err := auth.Authenticated(r); err != nil {
		return web.Fail(err)
	}

	timeout := m.Timeout
	if timeout <= 0 {
		timeout = From(r).cfg.PasswordTimeout
	}
	if PasswordConfirmedWithin(r, timeout) {
		return next(r)
	}

	if r.ExpectsJSON() || !urls.Has(r, "password.confirm") {
		return web.Fail(&web.Error{Status: http.StatusLocked, Message: "Password confirmation required."})
	}
	if r.Method == http.MethodGet && r.HasSession() {
		r.Session().Put(intendedKey, r.FullURL())
	}

	return web.RedirectRoute("password.confirm")
}

// ConfirmPassword records that the logged-in user just confirmed their
// password, so RequirePassword lets them through until the timeout passes.
// Check the password first, for example with auth.CheckPassword:
//
//	if !auth.CheckPassword(r, form.Password) {
//		return web.Invalid("password", "The provided password is incorrect.")
//	}
//	breeze.ConfirmPassword(r)
func ConfirmPassword(r *web.Request) {
	r.Session().Put(confirmedKey, date.Now(r).Unix())
}

// PasswordConfirmedWithin reports whether the user confirmed their password
// within the given duration.
func PasswordConfirmedWithin(r *web.Request, within time.Duration) bool {
	if !r.HasSession() {
		return false
	}
	at, ok := r.Session().Value[int64](confirmedKey)
	if !ok || at == 0 {
		return false
	}

	return date.Now(r).Sub(time.Unix(at, 0)) < within
}
