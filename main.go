// steam-artwork adds an app with all of its artwork to Steam.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

const usage = `steam-artwork adds a non-Steam app with all of its artwork to Steam.

  steam-artwork prepare [folder]           ask for the app and its artwork
  steam-artwork check [-strict] [folder]   check the artwork
  steam-artwork pack [flags] [folder]      make a package for the Steam Deck
  steam-artwork install [flags] [folder]   add the app to Steam on this machine
  steam-artwork list [flags]               show the non-Steam apps

The folder holds steam-artwork.json and the images, default is the current one.
"steam-artwork <command> -h" shows the flags.
`

func main() {
	ui := &console{in: bufio.NewReader(os.Stdin), out: os.Stdout}
	err := run(ui, os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "steam-artwork:", err)
		os.Exit(1)
	}
}

func run(ui *console, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		ui.printf("%s", usage)
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	o := installOptions{home: home, running: steamRunning}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	steamFlags := func() {
		flags.StringVar(&o.steamDir, "steam-dir", "", "Steam's data `folder` (default: found automatically)")
		flags.StringVar(&o.user, "user", "", "`ID` of the Steam user, if there are several")
	}

	switch args[0] {
	case "prepare":
		dir, err := parseFolder(flags, args[1:])
		if err != nil {
			return err
		}
		return prepare(ui, dir)

	case "check":
		strict := flags.Bool("strict", false, "fail on warnings and missing artwork, too")
		dir, err := parseFolder(flags, args[1:])
		if err != nil {
			return err
		}
		p, err := loadProject(dir)
		if err != nil {
			return err
		}
		ui.printf("%s:\n", p.Name)
		warnings, err := p.report(ui)
		if err == nil && *strict && warnings > 0 {
			err = errors.New("there are warnings")
		}
		return err

	case "pack":
		output := flags.String("o", "", "`file` to write (default: <app>-steam.tar.gz)")
		binary := flags.String("binary", "", "Linux build of this tool (default: "+deckBinary+" next to it)")
		dir, err := parseFolder(flags, args[1:])
		if err != nil {
			return err
		}
		return pack(ui, dir, *output, *binary)

	case "install":
		steamFlags()
		flags.Uint64Var(&o.appID, "appid", 0, "`ID` of an existing entry (see \"steam-artwork list\")")
		flags.BoolVar(&o.updateLaunch, "update-launch", false, "also change how an existing entry starts the app")
		flags.BoolVar(&o.dryRun, "dry-run", false, "only show what would change")
		flags.BoolVar(&o.yes, "yes", false, "don't ask")
		dir, err := parseFolder(flags, args[1:])
		if err != nil {
			return err
		}
		if o.appID > 0xffffffff {
			return errors.New("-appid is too large")
		}
		return install(ui, dir, o)

	case "list":
		steamFlags()
		if _, err := parseFolder(flags, args[1:]); err != nil {
			return err
		}
		if o.steamDir == "" {
			if o.steamDir, err = findSteam(home); err != nil {
				return err
			}
		}
		config, err := configDir(o.steamDir, o.user)
		if err != nil {
			return err
		}
		apps, err := readShortcuts(filepath.Join(config, "shortcuts.vdf"))
		if err != nil {
			return err
		}
		for _, e := range apps.entries() {
			ui.printf("%10d  %s  (%s %s)\n", e.uint32("appid"), e.text("AppName"), e.text("Exe"), e.text("LaunchOptions"))
		}
		return nil
	}
	return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
}

func parseFolder(flags *flag.FlagSet, args []string) (string, error) {
	if err := flags.Parse(args); err != nil {
		return "", err
	}
	switch flags.NArg() {
	case 0:
		return ".", nil
	case 1:
		return flags.Arg(0), nil
	}
	return "", errors.New("only one folder is possible, and flags come before it")
}
