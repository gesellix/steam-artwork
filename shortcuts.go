package main

import (
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// shortcuts is the list of non-Steam apps of one Steam user.
type shortcuts struct {
	root *vdfField
	list *vdfField
}

func readShortcuts(path string) (*shortcuts, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(data) == 0) {
		list := &vdfField{kind: vdfMap, key: "shortcuts"}
		return &shortcuts{root: &vdfField{kind: vdfMap, fields: []*vdfField{list}}, list: list}, nil
	}
	if err != nil {
		return nil, err
	}
	root, err := parseVDF(data)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s, nothing was changed: %w", path, err)
	}
	// If this tool can't reproduce the file, it must not write it.
	if !bytes.Equal(root.encode(), data) {
		return nil, fmt.Errorf("%s has an unexpected format, nothing was changed", path)
	}
	list := root.get("shortcuts")
	if list == nil || list.kind != vdfMap {
		return nil, fmt.Errorf("%s has no list of shortcuts, nothing was changed", path)
	}
	return &shortcuts{root: root, list: list}, nil
}

// entries returns the apps. Anything else in the list is left alone.
func (s *shortcuts) entries() []*vdfField {
	var apps []*vdfField
	for _, f := range s.list.fields {
		if f.kind == vdfMap {
			apps = append(apps, f)
		}
	}
	return apps
}

// find returns the existing entry of an app, or nil. An app ID other than 0
// selects the entry directly.
func (s *shortcuts) find(name, exe string, appID uint32) (*vdfField, error) {
	var found []*vdfField
	for _, e := range s.entries() {
		if appID != 0 {
			if e.uint32("appid") == appID {
				return e, nil
			}
		} else if strings.EqualFold(e.text("AppName"), name) {
			found = append(found, e)
		}
	}
	if appID != 0 {
		return nil, fmt.Errorf("there is no non-Steam app with the ID %d", appID)
	}
	if len(found) > 1 {
		var sameExe []*vdfField
		for _, e := range found {
			if unquote(e.text("Exe")) == exe {
				sameExe = append(sameExe, e)
			}
		}
		if len(sameExe) != 1 {
			return nil, fmt.Errorf("%q is in the library %d times, choose one with -appid (see \"steam-artwork list\")", name, len(found))
		}
		found = sameExe
	}
	if len(found) == 0 {
		return nil, nil
	}
	return found[0], nil
}

// add appends an app with the fields Steam writes for a new one.
func (s *shortcuts) add(name string, l launch) *vdfField {
	index := 0
	for _, f := range s.list.fields {
		if n, err := strconv.Atoi(f.key); err == nil && n >= index {
			index = n + 1
		}
	}
	e := &vdfField{kind: vdfMap, key: strconv.Itoa(index)}
	e.setUint32("appid", s.newAppID(name, l.exe))
	e.setText("AppName", name)
	l.apply(e)
	e.setText("icon", "")
	e.setText("ShortcutPath", "")
	e.setUint32("IsHidden", 0)
	e.setUint32("AllowDesktopConfig", 1)
	e.setUint32("AllowOverlay", 1)
	e.setUint32("OpenVR", 0)
	e.setUint32("Devkit", 0)
	e.setText("DevkitGameID", "")
	e.setUint32("DevkitOverrideAppID", 0)
	e.setUint32("LastPlayTime", 0)
	e.setText("FlatpakAppID", "")
	e.fields = append(e.fields, &vdfField{kind: vdfMap, key: "tags"})
	s.list.fields = append(s.list.fields, e)
	return e
}

// newAppID derives the ID the way other tools do. Steam accepts any ID with
// the highest bit set, it only has to be unique.
func (s *shortcuts) newAppID(name, exe string) uint32 {
	id := crc32.ChecksumIEEE([]byte(quote(exe)+name)) | 0x80000000
	for {
		used := false
		for _, e := range s.entries() {
			used = used || e.uint32("appid") == id
		}
		if !used {
			return id
		}
		id = (id + 1) | 0x80000000
	}
}

// launch is how Steam starts an app.
type launch struct {
	exe, startDir, options string
}

func (l launch) apply(e *vdfField) {
	e.setText("Exe", quote(l.exe))
	e.setText("StartDir", quote(l.startDir))
	e.setText("LaunchOptions", l.options)
}

func (l launch) matches(e *vdfField) bool {
	return unquote(e.text("Exe")) == l.exe &&
		strings.TrimRight(unquote(e.text("StartDir")), "/") == strings.TrimRight(l.startDir, "/") &&
		e.text("LaunchOptions") == l.options
}

func quote(s string) string { return `"` + s + `"` }

func unquote(s string) string { return strings.Trim(s, `"`) }
