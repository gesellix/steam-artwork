package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const deckBinary = "steam-artwork-linux-amd64"

const installScript = `#!/bin/sh
# Adds the app and its artwork to Steam. Run it in Desktop Mode.
cd "$(dirname "$0")" || exit 1
./steam-artwork install "$@" .
status=$?
if [ -t 0 ]; then
	printf 'Press Enter to close. '
	read -r _
fi
exit $status
`

const packageReadme = `%s for Steam

1. Switch the Steam Deck to Desktop Mode (Steam button > Power).
2. Exit Steam (right-click its icon in the panel > Exit Steam).
3. Open a terminal (Konsole) in this folder and run:

     ./install.sh

   "./install.sh -dry-run" only shows what would change.
4. Start Steam again, or return to Gaming Mode.

Replaced files are kept in a backup folder, its path is shown at the end.
`

// pack writes a package which installs everything on the Steam Deck.
func pack(ui *console, dir, output, binary string) error {
	p, err := loadProject(dir)
	if err != nil {
		return err
	}
	ui.printf("%s:\n", p.Name)
	if _, err := p.report(ui); err != nil {
		return err
	}
	if binary == "" {
		if binary, err = findDeckBinary(); err != nil {
			return err
		}
	}
	if err := checkProgram(binary); err != nil {
		return err
	}
	name := p.slug() + "-steam"
	if output == "" {
		output = name + ".tar.gz"
	}

	tmp, err := os.CreateTemp(filepath.Dir(output), ".steam-artwork-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // fails after the rename, as intended
	defer tmp.Close()
	z := gzip.NewWriter(tmp)
	a := &archive{tar: tar.NewWriter(z), root: name}

	packed := *p
	packed.Artwork = map[string]string{}
	for _, kind := range artKinds {
		source := p.Artwork[kind.key]
		if source == "" {
			continue
		}
		format, _, _, err := checkImage(kind, p.path(source))
		if err != nil {
			return err
		}
		packed.Artwork[kind.key] = kind.key + extension(format)
		a.file(packed.Artwork[kind.key], p.path(source), 0o644)
	}
	if p.AppDir != "" {
		packed.AppDir = "app"
		files, err := appFiles(p.path(p.AppDir))
		if err != nil {
			return err
		}
		for _, f := range files {
			mode := f.mode
			if f.rel == filepath.Clean(p.Exe) {
				mode |= 0o755
			}
			a.file("app/"+filepath.ToSlash(f.rel), f.path, int64(mode))
		}
	}
	manifest, err := packed.encode()
	if err != nil {
		return err
	}
	a.data(projectFile, manifest, 0o644)
	a.data("install.sh", []byte(installScript), 0o755)
	a.data("README.txt", fmt.Appendf(nil, packageReadme, p.Name), 0o644)
	a.file("steam-artwork", binary, 0o755)

	if err := errors.Join(a.err, a.tar.Close(), z.Close(), tmp.Chmod(0o644), tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), output); err != nil {
		return err
	}
	ui.printf("\nWrote %s. On the Steam Deck, in Desktop Mode:\n\n  tar xzf %s\n  ./%s/install.sh\n",
		output, filepath.Base(output), name)
	return nil
}

// findDeckBinary returns this program itself on Linux, and otherwise the
// Linux build next to it.
func findDeckBinary() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "linux" && runtime.GOARCH == "amd64" {
		return self, nil
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return "", err
	}
	path := filepath.Join(filepath.Dir(self), deckBinary)
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("the package needs the Linux build of this tool: run \"make build\", or pass it with -binary (looked for %s)", path)
	}
	return path, nil
}

// archive remembers the first error.
type archive struct {
	tar  *tar.Writer
	root string
	err  error
}

func (a *archive) header(name string, size, mode int64) {
	if a.err == nil {
		a.err = a.tar.WriteHeader(&tar.Header{
			Typeflag: tar.TypeReg, Name: a.root + "/" + name, Size: size, Mode: mode, ModTime: time.Now(),
		})
	}
}

func (a *archive) data(name string, data []byte, mode int64) {
	a.header(name, int64(len(data)), mode)
	if a.err == nil {
		_, a.err = a.tar.Write(data)
	}
}

func (a *archive) file(name, path string, mode int64) {
	if a.err != nil {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		a.err = err
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		a.err = err
		return
	}
	a.header(name, info.Size(), mode)
	if a.err == nil {
		_, a.err = io.Copy(a.tar, f)
	}
}
