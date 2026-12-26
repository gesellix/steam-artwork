package main

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"strings"
)

// artKind is one of the five places where Steam shows artwork of an app.
type artKind struct {
	key           string
	width, height int
	anyShape      bool   // the size is only a rough guide
	suffix        string // in Steam's grid folder: <app id><suffix>.<extension>
	about         string
}

var artKinds = []artKind{
	{"icon", 256, 256, false, "_icon", "small picture next to the name in the library list; picture only"},
	{"banner", 1920, 620, false, "_hero", "background of the app's page; picture only, no text (3840x1240 is fine, too)"},
	{"title", 876, 170, true, "_logo", "logo or name on top of the banner; needs a transparent background, the size can vary"},
	{"thumbnail", 600, 900, false, "p", "portrait cover in the library; should include the app's name"},
	{"splash", 920, 430, false, "", "landscape cover of the last played app; should include the app's name"},
}

// maxSide protects against images which would need gigabytes when decoded.
const maxSide = 10000

// checkImage reads an image. Warnings are about images which Steam can show,
// but not nicely; an error means that the image can't be used.
func checkImage(kind artKind, path string) (format string, size image.Point, warnings []string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", size, nil, err
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", size, nil, fmt.Errorf("%s: not a readable PNG or JPEG file%s", path, otherFormat(data))
	}
	size = image.Pt(config.Width, config.Height)
	if size.X > maxSide || size.Y > maxSide {
		return "", size, nil, fmt.Errorf("%s: %dx%d is too large", path, size.X, size.Y)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", size, nil, fmt.Errorf("%s: the image is damaged: %w", path, err)
	}

	if !kind.anyShape {
		want := float64(kind.width) / float64(kind.height)
		have := float64(size.X) / float64(size.Y)
		if math.Abs(have/want-1) > 0.02 {
			warnings = append(warnings, fmt.Sprintf("%dx%d has another shape than %dx%d, Steam will crop or pad it",
				size.X, size.Y, kind.width, kind.height))
		} else if size.X < kind.width*98/100 {
			warnings = append(warnings, fmt.Sprintf("%dx%d is smaller than %dx%d and may look blurry",
				size.X, size.Y, kind.width, kind.height))
		}
	}
	if kind.key == "title" {
		if o, ok := img.(interface{ Opaque() bool }); ok && o.Opaque() {
			warnings = append(warnings, "no transparent background, it will show as a box on the banner")
		}
	}
	return format, size, warnings, nil
}

func otherFormat(data []byte) string {
	head := string(data[:min(len(data), 512)])
	switch {
	case len(head) >= 12 && head[:4] == "RIFF" && head[8:12] == "WEBP":
		return " (it is a WebP file, convert it to PNG)"
	case strings.HasPrefix(head, "\x00\x00\x01\x00"):
		return " (it is an ICO file, convert it to PNG)"
	case strings.HasPrefix(head, "GIF8"):
		return " (it is a GIF file, convert it to PNG)"
	case strings.Contains(head, "<svg"):
		return " (it is an SVG file, export it as PNG)"
	}
	return ""
}

// extension follows the content, not the name of the source file.
func extension(format string) string {
	if format == "jpeg" {
		return ".jpg"
	}
	return ".png"
}
