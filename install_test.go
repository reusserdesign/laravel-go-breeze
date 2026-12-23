package breeze

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newFixture copies testdata/app, a new Laravel for Go application whose
// module is example.com/shop, into a temporary directory.
func newFixture(t *testing.T) string {
	t.Helper()
	runGo = false
	t.Cleanup(func() { runGo = true })

	dir := t.TempDir()
	err := filepath.WalkDir("testdata/app", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("testdata/app", path)
		rel = strings.TrimSuffix(rel, ".txt")
		dest := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}

		return os.WriteFile(dest, body, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}

	return dir
}

func read(t *testing.T, dir, rel string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatal(err)
	}

	return string(body)
}

func assertContains(t *testing.T, haystack, needle, what string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Fatalf("%s doesn't contain %q:\n%s", what, needle, haystack)
	}
}

func assertCount(t *testing.T, haystack, needle string, want int, what string) {
	t.Helper()
	if got := strings.Count(haystack, needle); got != want {
		t.Fatalf("%s contains %q %d times, want %d", what, needle, got, want)
	}
}

func install(t *testing.T, dir, stack string, dark bool) {
	t.Helper()
	if err := Install(Options{Stack: stack, Dir: dir, Dark: dark, SkipNPM: true}); err != nil {
		t.Fatal(err)
	}
}

func TestInstallingReactPublishesTheStackAndPatchesTheApplication(t *testing.T) {
	dir := newFixture(t)
	install(t, dir, StackReact, false)

	sessions := read(t, dir, "handlers/sessions/sessions.go")
	assertContains(t, sessions, `inertia.Render("auth/Login"`, "sessions.go")
	assertContains(t, sessions, `"login:user:" + user.AuthIdentifier()`, "sessions.go")

	passwords := read(t, dir, "handlers/passwords/passwords.go")
	assertContains(t, passwords, `"example.com/shop/models"`, "passwords.go")
	assertContains(t, passwords, `breeze "`+ModulePath+`"`, "passwords.go")
	if strings.Contains(passwords, `"app/`) {
		t.Fatal(`passwords.go still imports "app/..."`)
	}

	read(t, dir, "tests/feature/authentication_test.go")
	read(t, dir, "resources/js/pages/auth/Login.tsx")
	read(t, dir, "resources/css/app.css")

	bootstrap := read(t, dir, "bootstrap/app.go")
	assertContains(t, bootstrap, "Packages: []laravel.Package{breeze.New()},", "bootstrap/app.go")
	assertContains(t, bootstrap, `"auth.user": models.CurrentUser(r),`, "bootstrap/app.go")

	user := read(t, dir, "models/user.go")
	assertContains(t, user, "func (u User) MailAddress() mail.Address", "models/user.go")
	assertContains(t, user, `"go.laravel.com/mail"`, "models/user.go")
	assertContains(t, user, "func (u User) HasVerifiedEmail() bool", "models/user.go")
	assertContains(t, user, "func (u User) EmailForVerification() string", "models/user.go")

	var pkg struct {
		Dependencies    map[string]string
		DevDependencies map[string]string
	}
	raw := read(t, dir, "package.json")
	if err := json.Unmarshal([]byte(raw), &pkg); err != nil {
		t.Fatal(err)
	}
	if pkg.Dependencies["@headlessui/react"] == "" || pkg.DevDependencies["@tailwindcss/forms"] == "" {
		t.Fatalf("package.json lacks the React stack's packages:\n%s", raw)
	}
	if strings.Index(raw, `"private"`) > strings.Index(raw, `"scripts"`) {
		t.Fatal("package.json's keys were reordered")
	}
	assertContains(t, raw, `"dev": "concurrently --kill-others`, "package.json")
}

func TestInstallingTwiceChangesNothing(t *testing.T) {
	dir := newFixture(t)
	install(t, dir, StackReact, false)
	first := map[string]string{}
	for _, rel := range []string{"bootstrap/app.go", "models/user.go", "package.json", "vite.config.ts"} {
		first[rel] = read(t, dir, rel)
	}

	install(t, dir, StackReact, false)

	for rel, want := range first {
		if got := read(t, dir, rel); got != want {
			t.Fatalf("installing again changed %s:\n%s", rel, got)
		}
	}
	assertCount(t, read(t, dir, "bootstrap/app.go"), "breeze.New()", 1, "bootstrap/app.go")
}

func TestDarkClassesAreRemovedUnlessDarkIsSet(t *testing.T) {
	light := newFixture(t)
	install(t, light, StackReact, false)
	if strings.Contains(read(t, light, "resources/js/layouts/GuestLayout.tsx"), "dark:") {
		t.Fatal("GuestLayout.tsx kept its dark: classes")
	}

	dark := newFixture(t)
	install(t, dark, StackReact, true)
	assertContains(t, read(t, dark, "resources/js/layouts/GuestLayout.tsx"), "dark:bg-gray-900", "GuestLayout.tsx")
}

func TestDarkClassRemovalLeavesTemplateActionsAlone(t *testing.T) {
	dir := newFixture(t)
	install(t, dir, StackHTML, false)

	label := read(t, dir, "resources/views/components/input-label.html")
	assertContains(t, label, "{{with .Class}}", "input-label.html")
	if strings.Contains(label, "dark:") {
		t.Fatal("input-label.html kept its dark: classes")
	}
}

func TestInstallingVueReplacesReact(t *testing.T) {
	dir := newFixture(t)
	if err := os.MkdirAll(filepath.Join(dir, "resources/js/pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"resources/js/app.tsx", "resources/js/pages/Welcome.tsx"} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte("react"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	install(t, dir, StackVue, false)

	for _, rel := range []string{"resources/js/app.tsx", "resources/js/pages/Welcome.tsx"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
			t.Fatalf("%s wasn't removed", rel)
		}
	}
	read(t, dir, "resources/js/app.ts")
	read(t, dir, "resources/js/pages/Welcome.vue")

	vite := read(t, dir, "vite.config.ts")
	assertContains(t, vite, "import vue from '@vitejs/plugin-vue';", "vite.config.ts")
	assertContains(t, vite, "'resources/js/app.ts'", "vite.config.ts")
	if strings.Contains(vite, "react()") {
		t.Fatal("vite.config.ts still uses the React plugin")
	}

	raw := read(t, dir, "package.json")
	assertContains(t, raw, `"vue":`, "package.json")
	if strings.Contains(raw, `"react":`) {
		t.Fatal("package.json still requires react")
	}

	assertContains(t, read(t, dir, "resources/views/app.html"), `".vue"`, "app.html")
}

func TestInstallingHTMLAddsTheAlpineEntryPoint(t *testing.T) {
	dir := newFixture(t)
	install(t, dir, StackHTML, false)

	assertContains(t, read(t, dir, "vite.config.ts"), "'resources/js/app.tsx', 'resources/js/breeze.ts']", "vite.config.ts")
	assertContains(t, read(t, dir, "handlers/sessions/sessions.go"), `web.View("auth.login"`, "sessions.go")
	assertContains(t, read(t, dir, "package.json"), `"alpinejs"`, "package.json")

	bootstrap := read(t, dir, "bootstrap/app.go")
	if strings.Contains(bootstrap, "auth.user") {
		t.Fatal("the html stack shared auth.user with Inertia pages")
	}
}

func TestInstallingTheAPIAddsTheFrontendURL(t *testing.T) {
	dir := newFixture(t)
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("APP_NAME=Shop"), 0o644); err != nil {
		t.Fatal(err)
	}

	install(t, dir, StackAPI, false)
	install(t, dir, StackAPI, false)

	env := read(t, dir, ".env")
	assertContains(t, env, "APP_NAME=Shop\n", ".env")
	assertCount(t, env, "FRONTEND_URL=http://localhost:3000", 1, ".env")
	assertContains(t, read(t, dir, "handlers/sessions/sessions.go"), "web.NoContent()", "sessions.go")
	if _, err := os.Stat(filepath.Join(dir, "resources/js")); !os.IsNotExist(err) {
		t.Fatal("the API stack published frontend files")
	}
}

func TestBladeIsAnAliasOfHTML(t *testing.T) {
	dir := newFixture(t)
	install(t, dir, "blade", false)

	read(t, dir, "resources/views/auth/login.html")
}

func TestAnUnknownStackFails(t *testing.T) {
	err := Install(Options{Stack: "livewire", Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "invalid stack") {
		t.Fatalf("got %v, want an invalid stack error", err)
	}
}

func TestInstallingOutsideAnApplicationFails(t *testing.T) {
	err := Install(Options{Stack: StackReact, Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Fatalf("got %v, want an error about go.mod", err)
	}
}

func TestPackagesAreAppendedToAnExistingList(t *testing.T) {
	src := []byte(`package bootstrap

import laravel "go.laravel.com"

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{other.New()},
	}
}
`)

	out, err := addPackage(false)(src)
	if err != nil {
		t.Fatal(err)
	}

	assertContains(t, string(out), "Packages: []laravel.Package{other.New(), breeze.New()},", "bootstrap")
	assertContains(t, string(out), `breeze "`+ModulePath+`"`, "bootstrap")
}

func TestUserMethodsTheModelHasAreKept(t *testing.T) {
	src := []byte(`package models

type User struct{ Email string }

func (u User) EmailForVerification() string {
	return u.Email
}
`)

	out, err := addUserMethods(src)
	if err != nil {
		t.Fatal(err)
	}

	assertCount(t, string(out), "func (u User) EmailForVerification()", 1, "models/user.go")
	assertCount(t, string(out), "func (u User) HasVerifiedEmail()", 1, "models/user.go")
	assertCount(t, string(out), "func (u User) MailAddress()", 1, "models/user.go")
	assertContains(t, string(out), `"go.laravel.com/mail"`, "models/user.go")
}
