package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// steamEntry is laid out like Steam writes it, with a field this tool doesn't
// know, and with a key in the lower case some versions use.
const steamEntry = "\x00shortcuts\x00" +
	"\x000\x00" +
	"\x02appid\x00\x01\x02\x03\x84" +
	"\x01appname\x00Spotify\x00" +
	"\x01Exe\x00\"/usr/bin/flatpak\"\x00" +
	"\x01StartDir\x00\"/usr/bin/\"\x00" +
	"\x01icon\x00\x00" +
	"\x01LaunchOptions\x00run --branch=stable com.spotify.Client\x00" +
	"\x02LastPlayTime\x00\x10\x20\x30\x40" +
	"\x07Future\x00\x01\x02\x03\x04\x05\x06\x07\x08" +
	"\x00tags\x00\x010\x00Music\x00\x08" +
	"\x08" +
	"\x08\x08"

const steamEntryID = "2214789633" // 0x84030201

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, data string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(data), 0o644))
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	return string(data)
}

func picture(t *testing.T, w, h int, format string, alpha uint8) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = alpha
	}
	img.Set(0, 0, color.NRGBA{200, 10, 10, 255})
	var b bytes.Buffer
	if format == "jpeg" {
		must(t, jpeg.Encode(&b, img, nil))
	} else {
		must(t, png.Encode(&b, img))
	}
	return b.String()
}

func answers(lines ...string) (*console, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &console{in: bufio.NewReader(strings.NewReader(strings.Join(lines, "\n") + "\n")), out: out}, out
}

func newProject(t *testing.T) *project {
	t.Helper()
	p := &project{Name: "Spotify", Flatpak: "com.spotify.Client", Artwork: map[string]string{}, dir: t.TempDir()}
	for _, k := range artKinds {
		p.Artwork[k.key] = k.key + ".png"
		write(t, filepath.Join(p.dir, k.key+".png"), picture(t, k.width, k.height, "png", 0))
	}
	must(t, p.save())
	return p
}

func newSteam(t *testing.T, shortcuts string) (installOptions, string) {
	t.Helper()
	home := t.TempDir()
	config := filepath.Join(home, "steam", "userdata", "42", "config")
	must(t, os.MkdirAll(config, 0o755))
	must(t, os.MkdirAll(filepath.Join(home, "steam", "userdata", "0", "config"), 0o755))
	if shortcuts != "" {
		write(t, filepath.Join(config, "shortcuts.vdf"), shortcuts)
	}
	return installOptions{
		steamDir: filepath.Join(home, "steam"), home: home, yes: true,
		running: func() (bool, error) { return false, nil },
	}, config
}

func TestInstallKeepsExistingEntry(t *testing.T) {
	p := newProject(t)
	o, config := newSteam(t, steamEntry)
	write(t, filepath.Join(config, "grid", steamEntryID+"p.jpg"), "old cover")
	write(t, filepath.Join(config, "grid", steamEntryID+"_hero.png"), "old banner")
	write(t, filepath.Join(config, "grid", "1234p.png"), "another app")

	ui, out := answers()
	must(t, install(ui, p.dir, o))

	icon := filepath.Join(config, "grid", steamEntryID+"_icon.png")
	want := strings.Replace(steamEntry, "\x01icon\x00\x00", "\x01icon\x00"+icon+"\x00", 1)
	if got := read(t, filepath.Join(config, "shortcuts.vdf")); got != want {
		t.Errorf("more than the icon changed:\n%q\n%q", got, want)
	}
	for _, k := range artKinds {
		if read(t, filepath.Join(config, "grid", steamEntryID+k.suffix+".png")) != read(t, filepath.Join(p.dir, k.key+".png")) {
			t.Errorf("%s is not installed", k.key)
		}
	}
	if _, err := os.Stat(filepath.Join(config, "grid", steamEntryID+"p.jpg")); !errors.Is(err, os.ErrNotExist) {
		t.Error("the old cover is still there")
	}
	if read(t, filepath.Join(config, "grid", "1234p.png")) != "another app" {
		t.Error("another app was changed")
	}
	backups, _ := filepath.Glob(filepath.Join(config, "steam-artwork-backup", "*"))
	if len(backups) != 1 {
		t.Fatalf("backups: %v", backups)
	}
	for name, want := range map[string]string{
		"shortcuts.vdf":                      steamEntry,
		"grid/" + steamEntryID + "p.jpg":     "old cover",
		"grid/" + steamEntryID + "_hero.png": "old banner",
	} {
		if read(t, filepath.Join(backups[0], name)) != want {
			t.Errorf("backup of %s differs", name)
		}
	}
	if !strings.Contains(out.String(), "-update-launch") {
		t.Error("the different command isn't mentioned")
	}

	ui, out = answers()
	must(t, install(ui, p.dir, o))
	if !strings.Contains(out.String(), "up to date") {
		t.Errorf("the second run isn't a no-op:\n%s", out)
	}

	o.updateLaunch = true
	ui, _ = answers()
	must(t, install(ui, p.dir, o))
	list, err := readShortcuts(filepath.Join(config, "shortcuts.vdf"))
	must(t, err)
	if e := list.entries()[0]; e.text("LaunchOptions") != "run com.spotify.Client" || e.uint32("LastPlayTime") != 0x40302010 {
		t.Errorf("launch options %q", e.text("LaunchOptions"))
	}
}

func TestInstallNewEntry(t *testing.T) {
	for name, before := range map[string]string{"no file": "", "other app": strings.Replace(steamEntry, "Spotify", "Other", 1)} {
		t.Run(name, func(t *testing.T) {
			p := newProject(t)
			o, config := newSteam(t, before)
			ui, _ := answers()
			must(t, install(ui, p.dir, o))

			list, err := readShortcuts(filepath.Join(config, "shortcuts.vdf"))
			must(t, err)
			apps := list.entries()
			e := apps[len(apps)-1]
			if e.text("AppName") != "Spotify" || e.text("Exe") != `"/usr/bin/flatpak"` || e.text("LaunchOptions") != "run com.spotify.Client" {
				t.Errorf("entry: %q", e.encode())
			}
			if e.uint32("appid")&0x80000000 == 0 {
				t.Errorf("app ID %d", e.uint32("appid"))
			}
			if read(t, e.text("icon")) == "" {
				t.Error("no icon")
			}
			if before != "" {
				if after := read(t, filepath.Join(config, "shortcuts.vdf")); e.key != "1" || !strings.HasPrefix(after, strings.TrimSuffix(before, "\x08\x08")) {
					t.Errorf("the other app changed, or the key %q is wrong", e.key)
				}
			}
		})
	}
}

func TestInstallChangesNothing(t *testing.T) {
	twice := strings.TrimSuffix(steamEntry, "\x08\x08") +
		strings.TrimPrefix(strings.Replace(steamEntry, "\x000\x00", "\x001\x00", 1), "\x00shortcuts\x00")
	for name, c := range map[string]struct {
		shortcuts string
		change    func(*installOptions)
		fails     string
	}{
		"dry run":       {steamEntry, func(o *installOptions) { o.dryRun, o.yes = true, false }, ""},
		"answer no":     {steamEntry, func(o *installOptions) { o.yes = false }, "stopped"},
		"steam running": {steamEntry, func(o *installOptions) { o.running = func() (bool, error) { return true, nil } }, "running"},
		"damaged":       {steamEntry[:60], func(*installOptions) {}, "nothing was changed"},
		"trailing data": {steamEntry + "x", func(*installOptions) {}, "nothing was changed"},
		"ambiguous":     {twice, func(*installOptions) {}, "-appid"},
		"wrong app ID":  {steamEntry, func(o *installOptions) { o.appID = 5 }, "no non-Steam app"},
		"wrong user":    {steamEntry, func(o *installOptions) { o.user = "7" }, "-user"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProject(t)
			o, config := newSteam(t, c.shortcuts)
			c.change(&o)
			ui, _ := answers("n")
			err := install(ui, p.dir, o)
			if c.fails == "" {
				must(t, err)
			} else if err == nil || !strings.Contains(err.Error(), c.fails) {
				t.Errorf("error: %v", err)
			}
			files, _ := os.ReadDir(config)
			if len(files) != 1 || read(t, filepath.Join(config, "shortcuts.vdf")) != c.shortcuts {
				t.Errorf("something changed: %v", files)
			}
		})
	}
}

func TestCheckImage(t *testing.T) {
	for name, c := range map[string]struct {
		kind, data, warning, err string
	}{
		"exact":       {"icon", picture(t, 256, 256, "png", 0), "", ""},
		"larger":      {"banner", picture(t, 3840, 1240, "jpeg", 255), "", ""},
		"small":       {"icon", picture(t, 64, 64, "png", 0), "smaller", ""},
		"shape":       {"thumbnail", picture(t, 920, 430, "png", 0), "shape", ""},
		"title":       {"title", picture(t, 700, 300, "png", 0), "", ""},
		"solid title": {"title", picture(t, 876, 170, "jpeg", 255), "transparent", ""},
		"webp":        {"icon", "RIFF\x00\x00\x00\x00WEBPVP8 ", "", "WebP"},
		"truncated":   {"icon", picture(t, 256, 256, "png", 9)[:200], "", "damaged"},
		"text":        {"icon", "hello", "", "not a readable"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "image.png")
			write(t, path, c.data)
			_, _, warnings, err := checkImage(*kindByKey(c.kind), path)
			if (c.err == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.err)) {
				t.Errorf("error: %v", err)
			}
			if got := strings.Join(warnings, "\n"); (c.warning == "") != (got == "") || !strings.Contains(got, c.warning) {
				t.Errorf("warnings: %v", got)
			}
		})
	}
}

// The whole way: answer the questions, pack, unpack, install.
func TestPrepareAndPackApp(t *testing.T) {
	work := t.TempDir()
	write(t, filepath.Join(work, "build", "game"), "#!/bin/sh\n")
	write(t, filepath.Join(work, "build", "data", "level 1"), "level")
	write(t, filepath.Join(work, "my icon.jpg"), picture(t, 256, 256, "png", 0)) // wrong extension
	write(t, filepath.Join(work, "wide.png"), picture(t, 920, 430, "png", 0))
	dir := filepath.Join(work, "steam")

	ui, out := answers("My Game", "3", filepath.Join(work, "build"), "game", "", "-fullscreen",
		strings.ReplaceAll(filepath.Join(work, "my icon.jpg"), " ", `\ `), // icon, dropped on the terminal
		"", "", // no banner, no title
		filepath.Join(work, "wide.png"), "n", "", // thumbnail: declined
		"'"+filepath.Join(work, "wide.png")+"'") // splash
	if err := prepare(ui, dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	p, err := loadProject(dir)
	must(t, err)
	if p.AppDir != "../build" || len(p.Artwork) != 2 || p.Artwork["icon"] != "icon.png" {
		t.Fatalf("project: %+v", p)
	}

	output := filepath.Join(work, "out.tar.gz")
	ui, _ = answers()
	must(t, pack(ui, dir, output, filepath.Join(work, "build", "game")))
	unpacked := t.TempDir()
	f, err := os.Open(output)
	must(t, err)
	defer f.Close()
	z, err := gzip.NewReader(f)
	must(t, err)
	for r := tar.NewReader(z); ; {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		must(t, err)
		data, err := io.ReadAll(r)
		must(t, err)
		target := filepath.Join(unpacked, h.Name)
		write(t, target, string(data))
		must(t, os.Chmod(target, h.FileInfo().Mode()))
	}

	o, _ := newSteam(t, "")
	target := filepath.Join(o.home, "Applications", "my-game")
	write(t, filepath.Join(target, "savegame"), "mine")
	write(t, filepath.Join(target, "data", "level 1"), "old level")
	ui, _ = answers()
	must(t, install(ui, filepath.Join(unpacked, "my-game-steam"), o))
	if info, err := os.Stat(filepath.Join(target, "game")); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("the program can't be started: %v", err)
	}
	if read(t, filepath.Join(target, "savegame")) != "mine" || read(t, filepath.Join(target, "data", "level 1")) != "level" {
		t.Error("the app's files are wrong")
	}
	backups, _ := filepath.Glob(filepath.Join(o.steamDir, "userdata/42/config/steam-artwork-backup/*/app/data/level 1"))
	if len(backups) != 1 || read(t, backups[0]) != "old level" {
		t.Errorf("backups: %v", backups)
	}
}

func TestValidate(t *testing.T) {
	for name, p := range map[string]project{
		"no name":         {Flatpak: "com.spotify.Client"},
		"nothing":         {Name: "A"},
		"both":            {Name: "A", Flatpak: "com.spotify.Client", Exe: "/bin/a"},
		"flatpak options": {Name: "A", Flatpak: "com.spotify.Client --x"},
		"relative":        {Name: "A", Exe: "bin/a"},
		"NUL":             {Name: "A\x00", Exe: "/bin/a"},
		"outside":         {Name: "A", Exe: "../a", AppDir: "."},
		"home itself":     {Name: "A", Exe: "a", AppDir: ".", InstallDir: "~/"},
		"artwork":         {Name: "A", Exe: "/bin/a", Artwork: map[string]string{"cover": "a.png"}},
	} {
		if p.validate() == nil {
			t.Errorf("%s: no error", name)
		}
	}
	good := project{Name: "A", Exe: "~/bin/a"}
	must(t, good.validate())
	if l := good.launch("/home/deck"); l.exe != "/home/deck/bin/a" || l.startDir != "/home/deck/bin" {
		t.Errorf("launch: %+v", l)
	}
}
