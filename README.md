# Breeze for Laravel for Go

A port of [Laravel Breeze](https://github.com/laravel/breeze) to [Laravel for Go](https://go.laravel.com): a minimal, simple implementation of authentication with login, registration, password reset, email verification, password confirmation, and a profile page where users update their name, email address, and password, or delete their account.

Like the PHP original, Breeze publishes the handlers, routes, pages, and tests into your application, so you own and can customize all of that code.

## Install

In a new Laravel for Go application, add the module and scaffold a stack:

```shell
go get github.com/reusserdesign/laravel-go-breeze
go run github.com/reusserdesign/laravel-go-breeze/cmd/breeze install react
```

The installer lists the package in `bootstrap/app.go` for you. Once it is listed, you may also run the installer through your application:

```shell
laravel breeze:install react
```

Then run your migrations and start the development server:

```shell
laravel migrate
npm run dev
```

`breeze install` takes `--dir` to scaffold an application in another directory.

## Stacks

`breeze:install` takes the stack as its argument, or asks for one:

| Stack | |
| --- | --- |
| `react` | Inertia pages in React and TypeScript, the default of new Laravel for Go applications. |
| `vue` | Inertia pages in Vue and TypeScript. Replaces the application's React entry point and pages. |
| `html` | Server-rendered `html/template` views with Alpine.js, the counterpart of Breeze's Blade stack (`blade` is accepted too). The application's Inertia setup stays in place for its error page. |
| `api` | JSON endpoints for a separate frontend, such as a Next.js or Nuxt application, which authenticates with the session cookie. Set `FRONTEND_URL` to its origin. |

Pass `--dark` to keep Tailwind's `dark:` classes, and `--skip-npm` to skip `npm install` and `npm run build`.

## What gets published

Every stack publishes:

- Handlers in `handlers/sessions`, `handlers/registrations`, `handlers/passwords`, and `handlers/verification`.
- The routes in `routes/auth.go`.
- Feature tests in `tests/feature` that port Breeze's own.

The page stacks also publish `handlers/profile` and `handlers/dashboard`, replace `routes/web.go` and the welcome page, and add their pages, components, and layouts. The installer adds a `MailAddress` method to `models.User`, which password reset and verification emails need, and the Inertia stacks share the logged-in user with every page as `auth.user`.

New users are sent a verification email, and the dashboard requires a verified email address, as in a Laravel application whose `User` implements `MustVerifyEmail`. Remove `auth.RequireVerifiedEmail` from the dashboard route in `routes/web.go` to let unverified users in. Verification and password reset emails are queued, so run a queue worker (`npm run dev` starts one).

Failed logins are limited to five a minute for each account and IPv4 address or IPv6 /64 network, counted by the matched user's ID so that differently spelled addresses of one account share a limit.

## Routes

| Route | Name | |
| --- | --- | --- |
| `GET`, `POST /register` | `register` | Guests |
| `GET`, `POST /login` | `login` | Guests |
| `GET`, `POST /forgot-password` | `password.request`, `password.email` | Guests |
| `GET /reset-password/{token}`, `POST /reset-password` | `password.reset`, `password.store` | Guests |
| `GET /verify-email` | `verification.notice` | Signed in |
| `GET /verify-email/{id}/{hash}` | `verification.verify` | Signed in, 6 a minute |
| `POST /email/verification-notification` | `verification.send` | Signed in, 6 a minute |
| `GET`, `POST /confirm-password` | `password.confirm` | Signed in |
| `PUT /password` | `password.update` | Signed in |
| `POST /logout` | `logout` | Signed in |
| `GET /dashboard` | `dashboard` | Signed in and verified |
| `GET`, `PATCH`, `DELETE /profile` | `profile.edit`, `profile.update`, `profile.destroy` | Signed in |

The `api` stack keeps the `POST` routes, the reset link, and verification, without pages, the dashboard, or the profile.

## What stays in the package

The package remains installed after scaffolding, because it provides what Laravel for Go doesn't:

- `breeze.RequirePassword`, Laravel's `password.confirm` middleware, and `breeze.ConfirmPassword`, which the confirm password page calls. Protect any route with it to make users confirm their password first:

  ```go
  route.Middleware(auth.Authenticate{}, breeze.RequirePassword{}).Group(func(route *routing.Router) {
  	route.Get("/settings/billing", billing.Show)
  })
  ```

- The `routeIs` template function, which the html stack's navigation uses to highlight the current page, like Blade's `request()->routeIs()`.
- For the api stack, credentialed CORS for `FRONTEND_URL`, and `breeze.FrontendURL` to build links to the frontend.

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `AUTH_PASSWORD_TIMEOUT` | `10800` | How long a password confirmation lasts, in seconds |
| `FRONTEND_URL` | none | The api stack's frontend origin, allowed to call every path with credentials |

Change them in code with `breeze.New(func(cfg *breeze.Config) { ... })`.

## Differences from Laravel Breeze

- The `html` stack uses Go's `html/template` with Alpine.js in place of Blade.
- No Livewire stacks, Pest, or server-side rendering option. The pages are TypeScript only.
- Password confirmation and `routeIs` live in this package rather than the framework, so it stays installed after scaffolding.
- Scaffolded handlers are plain functions grouped by package rather than controllers and form requests.

## Testing this package

```shell
go test ./...
```

## License

MIT. See [LICENSE](LICENSE).
