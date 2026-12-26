package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

type installOptions struct {
	steamDir, user string
	appID          uint64
	updateLaunch   bool
	dryRun, yes    bool

	home    string
	running func() (bool, error)
}

// change is one file to write, or with nil data one to move away.
type change struct {
	path string
	data []byte
	mode fs.FileMode
	kept string // name in the backup folder
}

func install(ui *console, dir string, o installOptions) error {
	p, err := loadProject(dir)
	if err != nil {
		return err
	}
	ui.printf("%s:\n", p.Name)
	if _, err := p.report(ui); err != nil {
		return err
	}
	if o.steamDir == "" {
		if o.steamDir, err = findSteam(o.home); err != nil {
			return err
		}
	}
	config, err := configDir(o.steamDir, o.user)
	if err != nil {
		return err
	}
	if !o.dryRun {
		if err := waitForExit(ui, o); err != nil {
			return err
		}
	}

	// Read only now: Steam writes the file when it exits.
	shortcutsPath := filepath.Join(config, "shortcuts.vdf")
	list, err := readShortcuts(shortcutsPath)
	if err != nil {
		return err
	}
	l := p.launch(o.home)
	entry, err := list.find(p.Name, l.exe, uint32(o.appID))
	if err != nil {
		return err
	}

	ui.printf("\nSteam settings: %s\n", config)
	switch {
	case entry == nil:
		entry = list.add(p.Name, l)
		ui.printf("  add %q to the library\n", p.Name)
	case o.updateLaunch:
		l.apply(entry)
		ui.printf("  update the existing %q and how it starts\n", entry.text("AppName"))
	default:
		ui.printf("  update the existing %q\n", entry.text("AppName"))
		if !l.matches(entry) {
			ui.printf("  note: it starts %s %s, and that stays so. Use -update-launch to change it to %s %s\n",
				entry.text("Exe"), entry.text("LaunchOptions"), quote(l.exe), l.options)
		}
	}
	id := entry.uint32("appid")
	if id == 0 {
		id = list.newAppID(entry.text("AppName"), unquote(entry.text("Exe")))
		entry.setUint32("appid", id)
	}

	var changes []change
	if p.AppDir != "" {
		app, err := appChanges(p, expandHome(p.installDir(), o.home))
		if err != nil {
			return err
		}
		changes = append(changes, app...)
	}
	grid := filepath.Join(config, "grid")
	for _, kind := range artKinds {
		if p.Artwork[kind.key] == "" {
			continue
		}
		art, target, err := artChanges(p, kind, filepath.Join(grid, fmt.Sprint(id)+kind.suffix))
		if err != nil {
			return err
		}
		changes = append(changes, art...)
		if kind.key == "icon" {
			entry.setText("icon", target)
		}
	}
	// Last, so that the entry never points to missing files.
	changes = append(changes, change{shortcutsPath, list.root.encode(), 0o644, "shortcuts.vdf"})
	if changes, err = pending(changes); err != nil {
		return err
	}

	for _, c := range changes {
		verb := "write"
		if c.data == nil {
			verb = "move to the backup:"
		} else if _, err := os.Stat(c.path); err == nil {
			verb = "replace"
		}
		ui.printf("  %s %s\n", verb, c.path)
	}
	warnMissing(ui, p, l, o.home)
	if len(changes) == 0 {
		ui.printf("\nEverything is up to date.\n")
		return nil
	}
	if o.dryRun {
		ui.printf("\nDry run, nothing was changed.\n")
		return nil
	}
	if !o.yes {
		if ok, err := ui.confirm("Continue?"); err != nil {
			return err
		} else if !ok {
			return errors.New("stopped, nothing was changed")
		}
		// Steam may have been started while the question was open.
		if running, err := o.running(); err != nil {
			return err
		} else if running {
			return errors.New("steam was started in the meantime, nothing was changed; please exit it and try again")
		}
	}

	backup := filepath.Join(config, "steam-artwork-backup", time.Now().Format("20060102-150405.000"))
	saved, err := apply(changes, backup)
	if saved {
		ui.printf("\nThe previous files are in %s\n", backup)
	}
	if err != nil {
		return err
	}
	ui.printf("\nDone. Start Steam to see the result.\n")
	return nil
}

func waitForExit(ui *console, o installOptions) error {
	for {
		running, err := o.running()
		if err != nil {
			return fmt.Errorf("can't tell whether Steam is running: %w", err)
		}
		if !running {
			return nil
		}
		if o.yes {
			return errors.New("steam is running, please exit it first")
		}
		ui.printf("\nSteam is running and would undo the changes. Please exit it (in Desktop Mode: Steam > Exit).\n")
		if _, err := ui.ask("Press Enter to continue", ""); err != nil {
			return err
		}
	}
}

// appChanges copies the app. Files which are only on the Deck stay, they may
// be the user's own.
func appChanges(p *project, target string) ([]change, error) {
	files, err := appFiles(p.path(p.AppDir))
	if err != nil {
		return nil, err
	}
	var changes []change
	for _, f := range files {
		data, err := os.ReadFile(f.path)
		if err != nil {
			return nil, err
		}
		if f.rel == filepath.Clean(p.Exe) {
			f.mode |= 0o755
		}
		changes = append(changes, change{filepath.Join(target, f.rel), nonNil(data), f.mode, filepath.Join("app", f.rel)})
	}
	return changes, nil
}

// artChanges also clears the same artwork with another extension, otherwise
// Steam could keep showing that one.
func artChanges(p *project, kind artKind, stem string) ([]change, string, error) {
	source := p.path(p.Artwork[kind.key])
	format, _, _, err := checkImage(kind, source)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return nil, "", err
	}
	target := stem + extension(format)
	changes := []change{{target, data, 0o644, filepath.Join("grid", filepath.Base(target))}}
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".tga", ".ico", ".webp"} {
		if old := stem + ext; old != target {
			changes = append(changes, change{path: old, kept: filepath.Join("grid", filepath.Base(old))})
		}
	}
	return changes, target, nil
}

// pending drops the changes which wouldn't change anything.
func pending(changes []change) ([]change, error) {
	var left []change
	for _, c := range changes {
		old, err := os.ReadFile(c.path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		exists := err == nil
		same := exists && c.data != nil && bytes.Equal(old, c.data)
		if same {
			info, err := os.Stat(c.path)
			if err != nil {
				return nil, err
			}
			same = info.Mode().Perm()&0o111 == c.mode&0o111 || c.mode&0o111 == 0
		}
		if same || (c.data == nil && !exists) {
			continue
		}
		left = append(left, c)
	}
	return left, nil
}

// apply saves every existing file before the first one is changed.
func apply(changes []change, backup string) (saved bool, err error) {
	for _, c := range changes {
		data, err := os.ReadFile(c.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return saved, err
		}
		info, err := os.Stat(c.path)
		if err != nil {
			return saved, err
		}
		target := filepath.Join(backup, c.kept)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return saved, err
		}
		if err := writeFile(target, data, info.Mode().Perm()); err != nil {
			return saved, err
		}
		saved = true
	}
	for _, c := range changes {
		if c.data == nil {
			if err := os.Remove(c.path); err != nil {
				return saved, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
			return saved, err
		}
		if err := writeFile(c.path, c.data, c.mode); err != nil {
			return saved, err
		}
	}
	return saved, nil
}

// nonNil keeps an empty file apart from one to move away.
func nonNil(data []byte) []byte {
	if data == nil {
		return []byte{}
	}
	return data
}

func warnMissing(ui *console, p *project, l launch, home string) {
	if p.Flatpak != "" {
		if !flatpakInstalled(p.Flatpak, home) {
			ui.printf("  note: %s isn't installed yet, get it from Discover or with: flatpak install flathub %s\n", p.Flatpak, p.Flatpak)
		}
	} else if p.AppDir == "" {
		if _, err := os.Stat(l.exe); err != nil {
			ui.printf("  note: %s isn't there yet, the app won't start without it\n", l.exe)
		}
	}
}
