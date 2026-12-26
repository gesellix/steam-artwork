package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// prepare asks for everything the project needs. Running it again offers the
// earlier answers.
func prepare(ui *console, dir string) error {
	p, err := loadProject(dir)
	if errors.Is(err, fs.ErrNotExist) {
		p, err = &project{dir: dir}, nil
	}
	if err != nil {
		return err
	}
	if p.Artwork == nil {
		p.Artwork = map[string]string{}
	}

	if p.Name, err = ui.ask("Name of the app, as shown in Steam", p.Name); err != nil {
		return err
	}
	if err := askLaunch(ui, p); err != nil {
		return err
	}
	if err := p.validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Saved after each step, so that stopping doesn't lose the answers.
	if err := p.save(); err != nil {
		return err
	}

	ui.printf("\nNow the artwork, as PNG or JPEG. https://www.steamgriddb.com has some for many apps.\n" +
		"Type a path or drop the file on this window. Press Enter to skip or to keep the current file.\n")
	for _, kind := range artKinds {
		if err := askImage(ui, p, kind); err != nil {
			return err
		}
		if err := p.save(); err != nil {
			return err
		}
	}

	ui.printf("\n%s:\n", p.Name)
	if _, err := p.report(ui); err != nil {
		return err
	}
	ui.printf("\nNext: \"steam-artwork pack %s\" makes a package for the Steam Deck,\n"+
		"or run \"steam-artwork install %s\" if this is the Deck.\n", dir, dir)
	return nil
}

func askLaunch(ui *console, p *project) error {
	def := ""
	switch {
	case p.Flatpak != "":
		def = "1"
	case p.AppDir != "":
		def = "3"
	case p.Exe != "":
		def = "2"
	}
	ui.printf("\nWhere does the app come from?\n" +
		"  1  Flatpak, installed from Discover on the Deck\n" +
		"  2  another program which is already on the Deck\n" +
		"  3  not on the Deck yet, put it into the package\n")
	choice, err := ui.ask("Choice", def)
	if err != nil {
		return err
	}
	if choice != def {
		p.Flatpak, p.Exe, p.AppDir, p.InstallDir, p.StartDir = "", "", "", "", ""
	}
	switch choice {
	case "1":
		p.Flatpak, err = ui.ask("Flatpak ID, for example com.spotify.Client", p.Flatpak)
	case "2":
		p.Exe, err = ui.ask("Path of the program on the Deck, for example ~/.local/bin/app", p.Exe)
	case "3":
		var appDir string
		if appDir, err = ui.ask("Folder with the Linux build of the app (all of it is packed)", p.AppDir); err != nil {
			return err
		}
		if appDir != p.AppDir {
			// Relative answers are meant from here, the file needs them from the project.
			abs, err := filepath.Abs(cleanPath(appDir))
			if err != nil {
				return err
			}
			base, err := filepath.Abs(p.dir)
			if err != nil {
				return err
			}
			if p.AppDir, err = filepath.Rel(base, abs); err != nil {
				p.AppDir = abs
			}
		}
		if p.Exe, err = ui.ask("Program to start, relative to that folder", p.Exe); err != nil {
			return err
		}
		p.InstallDir, err = ui.ask("Folder on the Deck", p.installDir())
	default:
		return errors.New("please answer 1, 2 or 3")
	}
	if err != nil {
		return err
	}
	p.LaunchOptions, err = ui.ask("Arguments for the program (optional)", p.LaunchOptions)
	return err
}

func askImage(ui *console, p *project, kind artKind) error {
	ui.printf("\n%s, %dx%d: %s\n", kind.key, kind.width, kind.height, kind.about)
	for {
		current := p.Artwork[kind.key]
		answer, err := ui.ask("File", current)
		if err != nil || answer == current {
			return err
		}
		source := cleanPath(answer)
		format, _, warnings, err := checkImage(kind, source)
		if err != nil {
			ui.printf("  %v\n", err)
			continue
		}
		if len(warnings) > 0 {
			for _, w := range warnings {
				ui.printf("  %s\n", w)
			}
			if ok, err := ui.confirm("Use it anyway?"); err != nil {
				return err
			} else if !ok {
				continue
			}
		}
		data, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		name := kind.key + extension(format)
		target := filepath.Join(p.dir, name)
		if old, err := os.ReadFile(target); err == nil && !bytes.Equal(old, data) {
			if ok, err := ui.confirm(target + " exists. Replace it?"); err != nil {
				return err
			} else if !ok {
				continue
			}
		}
		if err := writeFile(target, data, 0o644); err != nil {
			return err
		}
		p.Artwork[kind.key] = name
		return nil
	}
}
