package breeze

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
)

//go:embed all:stubs
var stubs embed.FS

// ModulePath is this package's import path, which the scaffolded handlers
// import for RequirePassword and ConfirmPassword.
const ModulePath = "github.com/reusserdesign/laravel-go-breeze"

// The stacks breeze:install offers.
const (
	// StackReact scaffolds Inertia pages written in React and TypeScript.
	StackReact = "react"
	// StackVue scaffolds Inertia pages written in Vue and TypeScript.
	StackVue = "vue"
	// StackHTML scaffolds server-rendered html/template views with Alpine.js,
	// Laravel for Go's counterpart to Breeze's Blade stack.
	StackHTML = "html"
	// StackAPI scaffolds JSON endpoints for a separate frontend, such as a
	// Next.js or Nuxt application.
	StackAPI = "api"
)

// Stacks lists every stack, in the order the installer offers them.
var Stacks = []string{StackReact, StackVue, StackHTML, StackAPI}

// Logger receives the installer's progress. *console.Console satisfies it.
type Logger interface {
	Step(message string)
	Warn(message string)
	Info(message string)
}

// Options configure Install.
type Options struct {
	// Stack is one of Stacks. "blade" is accepted as an alias of "html".
	Stack string
	// Dark keeps Tailwind's dark: classes in the scaffolded pages.
	Dark bool
	// Dir is the application's root directory, the one with go.mod.
	Dir string
	// SkipNPM skips npm install and npm run build.
	SkipNPM bool
	// Version is the version of this module that the application should
	// require when its go.mod doesn't yet. Empty means "latest".
	Version string
	// Log receives progress messages. Nil discards them.
	Log Logger
}

// InstallCommand is the breeze:install console command.
type InstallCommand struct {
	dark    bool
	skipNPM bool
}

// Name returns the command's name.
func (*InstallCommand) Name() string { return "breeze:install" }

// Description returns the command's summary.
func (*InstallCommand) Description() string {
	return "Install the Breeze handlers, routes, pages, and tests"
}

// Flags declares the command's options.
func (i *InstallCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&i.dark, "dark", false, "Install dark mode support")
	flags.BoolVar(&i.skipNPM, "skip-npm", false, "Don't run npm install and npm run build")
}

// Arguments describes the command's arguments.
func (*InstallCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{
		Name:        "stack",
		Description: "The stack to install: react, vue, html, or api",
	}}
}

// Run installs the chosen stack into the application in the working directory.
func (i *InstallCommand) Run(ctx context.Context, c *console.Console) error {
	stack := ""
	if len(c.Args) > 0 {
		stack = c.Args[0]
	} else {
		chosen, err := c.Select(ctx, "Which Breeze stack would you like to install?", []console.Item[string]{
			{Value: StackReact, Label: "React with Inertia"},
			{Value: StackVue, Label: "Vue with Inertia"},
			{Value: StackHTML, Label: "Server-rendered HTML with Alpine"},
			{Value: StackAPI, Label: "API only"},
		})
		if err != nil {
			return err
		}
		stack = chosen

		if stack != StackAPI && !i.dark {
			if i.dark, err = c.Confirm(ctx, "Would you like dark mode support?", false); err != nil {
				return err
			}
		}
	}

	dir, err := os.Getwd()
	if err != nil {
		return err
	}

	if err := Install(Options{Stack: stack, Dark: i.dark, Dir: dir, SkipNPM: i.skipNPM, Log: c}); err != nil {
		return err
	}

	c.Success("Breeze scaffolding installed successfully.")
	c.Note("Next steps", nextSteps(stack))

	return nil
}

func nextSteps(stack string) string {
	steps := []string{"laravel migrate"}
	if stack != StackAPI {
		steps = append(steps, "npm run dev")
	} else {
		steps = append(steps, "Set FRONTEND_URL in .env to your frontend's URL")
	}

	return "  " + strings.Join(steps, "\n  ")
}

// Install scaffolds a Breeze stack into the application in opts.Dir.
func Install(opts Options) error {
	if opts.Stack == "blade" {
		opts.Stack = StackHTML
	}
	if !slices.Contains(Stacks, opts.Stack) {
		return fmt.Errorf("invalid stack %q: choose react, vue, html, or api", opts.Stack)
	}
	if opts.Dir == "" {
		opts.Dir = "."
	}
	if opts.Log == nil {
		opts.Log = discard{}
	}

	module, err := modulePath(opts.Dir)
	if err != nil {
		return err
	}

	in := &installer{opts: opts, module: module}

	return in.run()
}

type installer struct {
	opts   Options
	module string
}

func (in *installer) run() error {
	stack := in.opts.Stack
	log := in.opts.Log

	var trees []tree
	switch stack {
	case StackReact:
		trees = []tree{{"go/inertia", false}, {"common", true}, {"react", true}}
	case StackVue:
		trees = []tree{{"go/inertia", false}, {"common", true}, {"vue", true}}
	case StackHTML:
		trees = []tree{{"go/html", false}, {"common", true}, {"html", true}}
	case StackAPI:
		trees = []tree{{"go/api", false}}
	}

	for _, t := range trees {
		if err := in.copyTree(t); err != nil {
			return err
		}
	}
	log.Step("Published handlers, routes, and tests")

	if stack == StackVue {
		in.removeReactFiles()
	}

	if err := in.patch("models/user.go", addMailAddress); err != nil {
		return err
	}
	if err := in.patch("bootstrap/app.go", addPackage(stack != StackAPI && stack != StackHTML)); err != nil {
		return err
	}
	log.Step("Updated models/user.go and bootstrap/app.go")

	switch stack {
	case StackAPI:
		in.addEnv("FRONTEND_URL", "http://localhost:3000")
	default:
		if err := in.updatePackageJSON(stack); err != nil {
			return err
		}
		if err := in.patch("vite.config.ts", viteConfig(stack)); err != nil {
			return err
		}
		log.Step("Updated package.json and vite.config.ts")
	}

	if err := in.requireModule(); err != nil {
		log.Warn("go get " + ModulePath + " failed: " + err.Error())
	}
	if err := in.goModTidy(); err != nil {
		log.Warn("go mod tidy failed: " + err.Error())
	}

	if stack != StackAPI && !in.opts.SkipNPM {
		in.npm()
	}

	return nil
}

// tree is a directory of stubs; frontend trees get their dark: classes
// removed unless Dark is set.
type tree struct {
	dir      string
	frontend bool
}

var darkClass = regexp.MustCompile("\\sdark:[^\\s\"'`{}<>]+")

func (in *installer) copyTree(t tree) error {
	root := path.Join("stubs", t.dir)

	return fs.WalkDir(stubs, root, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		body, err := stubs.ReadFile(name)
		if err != nil {
			return err
		}

		rel := strings.TrimPrefix(name, root+"/")
		if strings.HasSuffix(rel, ".stub") {
			rel = strings.TrimSuffix(rel, ".stub")
			body = in.rewriteImports(body)
		}
		if t.frontend && !in.opts.Dark {
			body = darkClass.ReplaceAll(body, nil)
		}

		return in.write(rel, body)
	})
}

// rewriteImports points the stubs' imports of the "app" module at the
// application's own module path.
func (in *installer) rewriteImports(body []byte) []byte {
	if in.module == "app" {
		return body
	}

	return []byte(strings.ReplaceAll(string(body), `"app/`, `"`+in.module+`/`))
}

func (in *installer) path(rel string) string {
	return filepath.Join(in.opts.Dir, filepath.FromSlash(rel))
}

func (in *installer) write(rel string, body []byte) error {
	dest := in.path(rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}

	return os.WriteFile(dest, body, 0o644)
}

// removeReactFiles deletes the React files of a new application, which the
// Vue stack replaces.
func (in *installer) removeReactFiles() {
	for _, rel := range []string{
		"resources/js/app.tsx",
		"resources/js/pages/Welcome.tsx",
		"resources/js/pages/Error.tsx",
		"resources/js/welcome/terrain.ts",
		"resources/js/welcome/terrain.wgsl",
	} {
		_ = os.Remove(in.path(rel))
	}
	_ = os.Remove(in.path("resources/js/welcome"))
}

// patch rewrites a file of the application with change. A missing file is
// skipped with a warning, so a customized application still installs.
func (in *installer) patch(rel string, change func(src []byte) ([]byte, error)) error {
	src, err := os.ReadFile(in.path(rel))
	if errors.Is(err, fs.ErrNotExist) {
		in.opts.Log.Warn(rel + " is missing, so it wasn't updated")

		return nil
	}
	if err != nil {
		return err
	}

	out, err := change(src)
	if err != nil {
		return fmt.Errorf("updating %s: %w", rel, err)
	}

	return os.WriteFile(in.path(rel), out, 0o644)
}

// addEnv adds a variable to .env and .env.example unless they set it.
func (in *installer) addEnv(name, value string) {
	for _, rel := range []string{".env", ".env.example"} {
		src, err := os.ReadFile(in.path(rel))
		if err != nil || regexp.MustCompile(`(?m)^`+name+`=`).Match(src) {
			continue
		}
		if len(src) > 0 && src[len(src)-1] != '\n' {
			src = append(src, '\n')
		}
		src = append(src, []byte("\n"+name+"="+value+"\n")...)
		_ = os.WriteFile(in.path(rel), src, 0o644)
	}
}

// requireModule adds this module to the application's go.mod, for an
// application that ran the installer with go run before listing the package.
func (in *installer) requireModule() error {
	mod, err := os.ReadFile(in.path("go.mod"))
	if err != nil {
		return err
	}
	if bytes.Contains(mod, []byte(ModulePath+" ")) {
		return nil
	}

	version := in.opts.Version
	if version == "" {
		version = "latest"
	}

	return in.goCommand("get", ModulePath+"@"+version)
}

func (in *installer) goModTidy() error {
	return in.goCommand("mod", "tidy")
}

// runGo turns off go get and go mod tidy in tests.
var runGo = true

func (in *installer) goCommand(args ...string) error {
	if !runGo {
		return nil
	}

	cmd := exec.Command("go", args...)
	cmd.Dir = in.opts.Dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}

	return nil
}

func (in *installer) npm() {
	if _, err := exec.LookPath("npm"); err != nil {
		in.opts.Log.Warn("npm isn't installed: run npm install && npm run build yourself")

		return
	}

	commands := [][]string{{"npm", "install"}, {"npm", "run", "build"}}
	if !in.opts.Dark {
		// Removing the dark: classes shortens lines, so reformat the pages
		// with the application's formatter before building.
		commands = slices.Insert(commands, 1, []string{"npx", "--no-install", "vp", "fmt", "resources/js"})
	}

	for _, args := range commands {
		in.opts.Log.Info("Running " + strings.Join(args, " "))
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = in.opts.Dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			in.opts.Log.Warn(strings.Join(args, " ") + " failed:\n" + lastLines(string(out), 20))
			if args[0] == "npm" {
				return
			}
		}
	}
}

func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}

	return strings.Join(lines, "\n")
}

// modulePath reads the module path from the application's go.mod.
func modulePath(dir string) (string, error) {
	f, err := os.Open(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("run breeze:install from your application's root directory: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`), nil
		}
	}

	return "", errors.New("go.mod has no module line")
}

type discard struct{}

func (discard) Step(string) {}
func (discard) Warn(string) {}
func (discard) Info(string) {}
