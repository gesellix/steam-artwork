package main

import (
	"bytes"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const projectFile = "steam-artwork.json"

// project describes one app. Its folder holds the artwork as well.
type project struct {
	Name string `json:"name"`

	// Either Flatpak or Exe says how to start the app.
	Flatpak string `json:"flatpak,omitempty"`
	Exe     string `json:"exe,omitempty"`

	LaunchOptions string `json:"launch_options,omitempty"`
	StartDir      string `json:"start_dir,omitempty"`

	// AppDir is a folder with the app itself, for apps which aren't on the
	// Deck yet. It is copied to InstallDir, and Exe is relative to it.
	AppDir     string `json:"app_dir,omitempty"`
	InstallDir string `json:"install_dir,omitempty"`

	Artwork map[string]string `json:"artwork"`

	dir string
}

func loadProject(dir string) (*project, error) {
	data, err := os.ReadFile(filepath.Join(dir, projectFile))
	if err != nil {
		return nil, err
	}
	p := &project{dir: dir}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(p); err != nil {
		return nil, fmt.Errorf("%s: %w", projectFile, err)
	}
	return p, nil
}

func (p *project) encode() ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	err := e.Encode(p)
	return b.Bytes(), err
}

func (p *project) save() error {
	data, err := p.encode()
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(p.dir, projectFile), data, 0o644)
}

// path resolves a path of the project file.
func (p *project) path(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(p.dir, name)
}

var (
	flatpakID = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+){2,}$`)
	notSlug   = regexp.MustCompile(`[^a-z0-9]+`)
)

func (p *project) slug() string {
	if s := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(p.Name), "-"), "-"); s != "" {
		return s
	}
	return "app"
}

func (p *project) installDir() string {
	if p.InstallDir != "" {
		return p.InstallDir
	}
	return "~/Applications/" + p.slug()
}

// validate checks everything except for the images.
func (p *project) validate() error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if strings.TrimSpace(p.Name) == "" {
		fail("the name is missing")
	}
	for _, s := range []string{p.Name, p.Exe, p.StartDir, p.LaunchOptions, p.InstallDir} {
		if strings.ContainsAny(s, "\x00\n\r") {
			fail("%q contains a line break or a NUL", s)
		}
	}
	for _, s := range []string{p.Exe, p.StartDir, p.InstallDir} {
		if strings.Contains(s, `"`) {
			fail("%q must not contain quotes", s)
		}
	}
	onDeck := func(s string) bool { return strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~/") }
	if p.StartDir != "" && !onDeck(p.StartDir) {
		fail("start_dir must start with / or ~/")
	}
	switch {
	case p.Flatpak != "" && (p.Exe != "" || p.AppDir != ""):
		fail("use either flatpak or exe, not both")
	case p.Flatpak != "":
		if !flatpakID.MatchString(p.Flatpak) {
			fail("%q is not a Flatpak ID such as com.spotify.Client", p.Flatpak)
		}
	case p.Exe == "":
		fail("flatpak or exe is missing, Steam needs to know what to start")
	case p.AppDir == "":
		if !onDeck(p.Exe) {
			fail("exe must be the path on the Steam Deck and start with / or ~/ (or set app_dir)")
		}
	default:
		if !onDeck(p.installDir()) || filepath.Clean(p.installDir()) == "/" || filepath.Clean(p.installDir()) == "~" {
			fail("install_dir must be a folder below / or ~/")
		}
		if !filepath.IsLocal(p.Exe) {
			fail("exe must be relative to app_dir")
		} else if err := checkProgram(filepath.Join(p.path(p.AppDir), p.Exe)); err != nil {
			errs = append(errs, err)
		}
	}
	for key := range p.Artwork {
		if kindByKey(key) == nil {
			fail("unknown artwork %q", key)
		}
	}
	return errors.Join(errs...)
}

func kindByKey(key string) *artKind {
	for i := range artKinds {
		if artKinds[i].key == key {
			return &artKinds[i]
		}
	}
	return nil
}

// checkProgram catches the easy mistake of packing the build for one's own
// computer instead of the one for Linux.
func checkProgram(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if bytes.HasPrefix(data, []byte("#!")) {
		return nil
	}
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("%s is neither a Linux program nor a script", path)
	}
	if f.Machine != elf.EM_X86_64 && f.Machine != elf.EM_386 {
		return fmt.Errorf("%s is a Linux program for %s, the Steam Deck needs x86-64", path, f.Machine)
	}
	return nil
}

// launch returns the command with absolute paths for this machine.
func (p *project) launch(home string) launch {
	l := launch{options: p.LaunchOptions}
	switch {
	case p.Flatpak != "":
		l.exe = "/usr/bin/flatpak"
		l.options = strings.TrimSpace("run " + p.Flatpak + " " + p.LaunchOptions)
	case p.AppDir != "":
		l.exe = filepath.Join(expandHome(p.installDir(), home), p.Exe)
	default:
		l.exe = expandHome(p.Exe, home)
	}
	l.startDir = filepath.Dir(l.exe)
	if p.StartDir != "" {
		l.startDir = expandHome(p.StartDir, home)
	}
	return l
}

func expandHome(path, home string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[1:])
	}
	return filepath.Clean(path)
}

// report prints the result of all checks, and fails on what can't be used.
func (p *project) report(ui *console) (warnings int, err error) {
	bad := false
	if err := p.validate(); err != nil {
		bad = true
		ui.printf("  error    %s\n", strings.ReplaceAll(err.Error(), "\n", "\n  error    "))
	}
	for _, kind := range artKinds {
		name := p.Artwork[kind.key]
		if name == "" {
			warnings++
			ui.printf("  missing  %-9s %dx%d, %s\n", kind.key, kind.width, kind.height, kind.about)
			continue
		}
		_, size, warns, err := checkImage(kind, p.path(name))
		if err != nil {
			bad = true
			ui.printf("  error    %-9s %v\n", kind.key, err)
			continue
		}
		if len(warns) == 0 {
			ui.printf("  ok       %-9s %s, %dx%d\n", kind.key, name, size.X, size.Y)
		}
		for _, w := range warns {
			warnings++
			ui.printf("  warning  %-9s %s: %s\n", kind.key, name, w)
		}
	}
	if bad {
		return warnings, errors.New("please fix the errors above first")
	}
	return warnings, nil
}
