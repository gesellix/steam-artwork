package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// findSteam returns Steam's data folder.
func findSteam(home string) (string, error) {
	candidates := []string{
		".local/share/Steam",
		".steam/steam",
		".var/app/com.valvesoftware.Steam/.local/share/Steam",
	}
	if runtime.GOOS == "darwin" {
		candidates = []string{"Library/Application Support/Steam"}
	}
	for _, c := range candidates {
		dir := filepath.Join(home, c)
		if info, err := os.Stat(filepath.Join(dir, "userdata")); err == nil && info.IsDir() {
			return dir, nil
		}
	}
	return "", errors.New("can't find Steam, start it and sign in once, or pass its folder with -steam-dir")
}

type steamUser struct{ id, name string }

var personaName = regexp.MustCompile(`"PersonaName"\s+"([^"]*)"`)

func steamUsers(steamDir string) ([]steamUser, error) {
	entries, err := os.ReadDir(filepath.Join(steamDir, "userdata"))
	if err != nil {
		return nil, err
	}
	var users []steamUser
	for _, e := range entries {
		if n, err := strconv.ParseUint(e.Name(), 10, 64); err != nil || n == 0 || !e.IsDir() {
			continue
		}
		u := steamUser{id: e.Name()}
		if data, err := os.ReadFile(filepath.Join(steamDir, "userdata", u.id, "config", "localconfig.vdf")); err == nil {
			if m := personaName.FindSubmatch(data); m != nil {
				u.name = string(m[1])
			}
		}
		users = append(users, u)
	}
	return users, nil
}

// configDir returns the folder with the settings of one user. An empty ID is
// fine as long as there is only one.
func configDir(steamDir, userID string) (string, error) {
	users, err := steamUsers(steamDir)
	if err != nil {
		return "", err
	}
	if len(users) == 0 {
		return "", errors.New("no Steam user found, sign in to Steam once")
	}
	if userID == "" && len(users) == 1 {
		userID = users[0].id
	}
	var known []string
	for _, u := range users {
		if u.id == userID {
			return filepath.Join(steamDir, "userdata", u.id, "config"), nil
		}
		known = append(known, fmt.Sprintf("  %s  %s", u.id, u.name))
	}
	return "", fmt.Errorf("choose a Steam user with -user:\n%s", strings.Join(known, "\n"))
}

// steamRunning matters because Steam keeps its list of apps in memory and
// overwrites changes to the file.
func steamRunning() (bool, error) {
	if runtime.GOOS == "linux" {
		names, err := filepath.Glob("/proc/[0-9]*/comm")
		if err != nil {
			return false, err
		}
		for _, name := range names {
			// Processes may end at any time, an error isn't interesting.
			if data, err := os.ReadFile(name); err == nil && strings.TrimSpace(string(data)) == "steam" {
				return true, nil
			}
		}
		return false, nil
	}
	err := exec.Command("pgrep", "-x", "steam_osx").Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

func flatpakInstalled(id, home string) bool {
	for _, dir := range []string{"/var/lib/flatpak/app", filepath.Join(home, ".local/share/flatpak/app")} {
		if _, err := os.Stat(filepath.Join(dir, id)); err == nil {
			return true
		}
	}
	return false
}
