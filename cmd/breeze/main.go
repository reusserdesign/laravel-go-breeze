// Command breeze installs Laravel Breeze into a Laravel for Go application
// without listing the package in bootstrap/app.go first:
//
//	go run github.com/reusserdesign/laravel-go-breeze/cmd/breeze@latest install react
//
// It does the same as running laravel breeze:install in an application that
// already installed the package.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	breeze "github.com/reusserdesign/laravel-go-breeze"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "breeze:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] != "install" {
		return usage()
	}

	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	dark := flags.Bool("dark", false, "install dark mode support")
	skipNPM := flags.Bool("skip-npm", false, "don't run npm install and npm run build")
	dir := flags.String("dir", ".", "the application's root directory")
	// Flags may come before or after the stack.
	var positional []string
	rest := args[1:]
	for {
		if err := flags.Parse(rest); err != nil {
			return err
		}
		if flags.NArg() == 0 {
			break
		}
		positional = append(positional, flags.Arg(0))
		rest = flags.Args()[1:]
	}
	if len(positional) != 1 {
		return usage()
	}

	err := breeze.Install(breeze.Options{
		Stack:   positional[0],
		Dark:    *dark,
		Dir:     *dir,
		SkipNPM: *skipNPM,
		Version: version(),
		Log:     logger{},
	})
	if err != nil {
		return err
	}

	fmt.Println("\n  Breeze scaffolding installed successfully.")

	return nil
}

func usage() error {
	return fmt.Errorf("usage: breeze install [--dark] [--skip-npm] [--dir path] <%s>", strings.Join(breeze.Stacks, "|"))
}

// version is the version of this module that go run built, so the
// application requires the same one.
func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && strings.HasPrefix(info.Main.Version, "v") {
		return info.Main.Version
	}

	return "latest"
}

type logger struct{}

func (logger) Step(message string) { fmt.Println("  ◇ " + message) }
func (logger) Warn(message string) { fmt.Println("  ▲ " + message) }
func (logger) Info(message string) { fmt.Println("  ● " + message) }
