package breeze

import (
	"context"
	"html/template"
	"path"

	"go.laravel.com/web"
)

type routeKey struct{}

// RouteName is web middleware that makes the matched route's name available
// to the routeIs template function. Breeze adds it to the web group.
type RouteName struct{}

// Handle records the route's name in the request's context.
func (RouteName) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r.WithContext(context.WithValue(r.Context(), routeKey{}, r.Route().Name)))
}

// viewFuncs are the template functions Breeze gives every view.
func viewFuncs(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		// routeIs reports whether the current route's name matches any of
		// the patterns, where * matches any characters, like Blade's
		// request()->routeIs():
		//
		//	{{if routeIs "dashboard"}}...{{end}}
		"routeIs": func(patterns ...string) bool {
			return RouteIs(ctx, patterns...)
		},
	}
}

// RouteIs reports whether the name of the route that ctx's request matched
// fits any of the patterns, where * matches any characters.
func RouteIs(ctx context.Context, patterns ...string) bool {
	name, _ := ctx.Value(routeKey{}).(string)
	if name == "" {
		return false
	}
	for _, pattern := range patterns {
		if ok, _ := path.Match(pattern, name); ok {
			return true
		}
	}

	return false
}
