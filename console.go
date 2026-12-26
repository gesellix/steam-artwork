package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type console struct {
	in  *bufio.Reader
	out io.Writer
}

func (c *console) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(c.out, format, args...)
}

// ask returns the default for an empty answer.
func (c *console) ask(question, def string) (string, error) {
	if def != "" {
		c.printf("%s [%s]: ", question, def)
	} else {
		c.printf("%s: ", question)
	}
	line, err := c.in.ReadString('\n')
	if err != nil && (line == "" || !errors.Is(err, io.EOF)) {
		c.printf("\n")
		return "", errors.New("no answer, stopped")
	}
	if line = strings.TrimSpace(line); line == "" {
		return def, nil
	}
	return line, nil
}

func (c *console) confirm(question string) (bool, error) {
	a, err := c.ask(question+" (y/n)", "n")
	return strings.EqualFold(a, "y") || strings.EqualFold(a, "yes"), err
}

// cleanPath understands what terminals paste when a file is dropped on them:
// quotes, escaped spaces or a file:// address.
func cleanPath(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	} else if u, err := url.Parse(s); err == nil && u.Scheme == "file" {
		return u.Path
	} else if _, err := os.Stat(s); err != nil {
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			if s[i] == '\\' && i+1 < len(s) {
				i++
			}
			b.WriteByte(s[i])
		}
		s = b.String()
	}
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(s, "~/") {
		s = filepath.Join(home, s[2:])
	}
	return s
}
