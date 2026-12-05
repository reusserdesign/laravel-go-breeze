// Package breeze is a port of Laravel Breeze to Laravel for Go.
//
// Breeze is a minimal, simple implementation of Laravel's authentication
// features: login, registration, password reset, email verification, password
// confirmation, and a profile page where users update their name, email
// address, and password, or delete their account. Like the PHP original, it
// publishes the handlers, routes, pages, and tests into your application, so
// you own and can customize all of that code.
//
// # Installation
//
// In a new Laravel for Go application, add the module and scaffold a stack:
//
//	go get github.com/reusserdesign/laravel-go-breeze
//	go run github.com/reusserdesign/laravel-go-breeze/cmd/breeze install react
//
// The installer lists the package in bootstrap/app.go for you. Once it is
// listed, you may also run the installer through your application:
//
//	laravel breeze:install react
//
// Then run your migrations and start the development server:
//
//	laravel migrate
//	npm run dev
//
// # Stacks
//
// breeze:install takes the stack as its argument, or asks for one:
//
//   - react: Inertia pages in React and TypeScript, the default of new
//     Laravel for Go applications.
//   - vue: Inertia pages in Vue and TypeScript. Replaces the application's
//     React entry point and pages.
//   - html: server-rendered html/template views with Alpine.js, the
//     counterpart of Breeze's Blade stack ("blade" is accepted too). The
//     application's Inertia setup stays in place for its error page.
//   - api: JSON endpoints for a separate frontend, such as a Next.js or Nuxt
//     application, which authenticates with the session cookie. Set
//     FRONTEND_URL to its origin.
//
// Pass --dark to keep Tailwind's dark: classes, and --skip-npm to skip npm
// install and npm run build. Breeze's Livewire stacks have no counterpart in
// Laravel for Go.
//
// # What gets published
//
// Every stack publishes handlers in handlers/sessions, handlers/registrations,
// handlers/passwords, and handlers/verification, the routes in routes/auth.go,
// and feature tests in tests/feature that port Breeze's own. The page stacks
// also publish handlers/profile and handlers/dashboard, replace routes/web.go
// and the welcome page, and add their pages, components, and layouts. The
// installer adds a MailAddress method to models.User, which password reset
// and verification emails need, and the Inertia stacks share the logged-in
// user with every page as auth.user.
//
// New users are sent a verification email, and the dashboard requires a
// verified email address, as in a Laravel application whose User implements
// MustVerifyEmail. Remove auth.RequireVerifiedEmail from the dashboard route
// in routes/web.go to let unverified users in. Verification and password
// reset emails are queued, so run a queue worker (npm run dev starts one).
//
// # What stays in the package
//
// The package remains installed after scaffolding, because it provides what
// Laravel for Go doesn't:
//
//   - [RequirePassword], Laravel's password.confirm middleware, and
//     [ConfirmPassword], which the confirm password page calls. Protect any
//     route with it to make users confirm their password first.
//     AUTH_PASSWORD_TIMEOUT sets how long a confirmation lasts, in seconds.
//   - The routeIs template function, which the html stack's navigation uses to
//     highlight the current page, like Blade's request()->routeIs().
//   - For the api stack, credentialed CORS for FRONTEND_URL, and
//     [FrontendURL] to build links to the frontend.
package breeze
