package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// Steam's binary VDF format, as used by shortcuts.vdf. Every field is a type
// byte, a NUL terminated key and the value.
const (
	vdfMap    = 0x00
	vdfString = 0x01
	vdfInt32  = 0x02
	vdfFloat  = 0x03
	vdfUint64 = 0x07
	vdfEnd    = 0x08
	vdfInt64  = 0x0a
)

// vdfField keeps the order and the exact keys, so that everything this tool
// doesn't know about is written back unchanged.
type vdfField struct {
	kind   byte
	key    string
	str    string      // vdfString
	raw    []byte      // numbers, little endian
	fields []*vdfField // vdfMap
}

func parseVDF(data []byte) (*vdfField, error) {
	p := &vdfParser{data: data}
	root := &vdfField{kind: vdfMap}
	if err := p.fields(root, 0); err != nil {
		return nil, fmt.Errorf("offset %d: %w", p.pos, err)
	}
	if p.pos != len(data) {
		return nil, fmt.Errorf("offset %d: unexpected data after the end", p.pos)
	}
	return root, nil
}

type vdfParser struct {
	data []byte
	pos  int
}

func (p *vdfParser) fields(parent *vdfField, depth int) error {
	if depth > 32 {
		return errors.New("nested too deeply")
	}
	for {
		if p.pos >= len(p.data) {
			return errors.New("unexpected end of file")
		}
		kind := p.data[p.pos]
		p.pos++
		if kind == vdfEnd {
			return nil
		}
		key, err := p.text()
		if err != nil {
			return err
		}
		f := &vdfField{kind: kind, key: key}
		switch kind {
		case vdfMap:
			err = p.fields(f, depth+1)
		case vdfString:
			f.str, err = p.text()
		case vdfInt32, vdfFloat:
			f.raw, err = p.take(4)
		case vdfUint64, vdfInt64:
			f.raw, err = p.take(8)
		default:
			err = fmt.Errorf("unknown field type 0x%02x", kind)
		}
		if err != nil {
			return err
		}
		parent.fields = append(parent.fields, f)
	}
}

func (p *vdfParser) text() (string, error) {
	n := bytes.IndexByte(p.data[p.pos:], 0)
	if n < 0 {
		return "", errors.New("unterminated text")
	}
	s := string(p.data[p.pos : p.pos+n])
	p.pos += n + 1
	return s, nil
}

func (p *vdfParser) take(n int) ([]byte, error) {
	if len(p.data)-p.pos < n {
		return nil, errors.New("unexpected end of file")
	}
	b := bytes.Clone(p.data[p.pos : p.pos+n])
	p.pos += n
	return b, nil
}

// encode returns the content of a map, including its end marker.
func (f *vdfField) encode() []byte {
	var b []byte
	for _, c := range f.fields {
		b = append(b, c.kind)
		b = append(b, c.key...)
		b = append(b, 0)
		switch c.kind {
		case vdfMap:
			b = append(b, c.encode()...)
		case vdfString:
			b = append(b, c.str...)
			b = append(b, 0)
		default:
			b = append(b, c.raw...)
		}
	}
	return append(b, vdfEnd)
}

// get ignores the case of the key: Steam itself isn't consistent about it.
func (f *vdfField) get(key string) *vdfField {
	for _, c := range f.fields {
		if strings.EqualFold(c.key, key) {
			return c
		}
	}
	return nil
}

func (f *vdfField) text(key string) string {
	if c := f.get(key); c != nil && c.kind == vdfString {
		return c.str
	}
	return ""
}

func (f *vdfField) setText(key, value string) {
	if c := f.get(key); c != nil {
		c.kind, c.str, c.raw, c.fields = vdfString, value, nil, nil
		return
	}
	f.fields = append(f.fields, &vdfField{kind: vdfString, key: key, str: value})
}

func (f *vdfField) uint32(key string) uint32 {
	if c := f.get(key); c != nil && c.kind == vdfInt32 {
		return binary.LittleEndian.Uint32(c.raw)
	}
	return 0
}

func (f *vdfField) setUint32(key string, value uint32) {
	raw := binary.LittleEndian.AppendUint32(nil, value)
	if c := f.get(key); c != nil {
		c.kind, c.raw, c.str, c.fields = vdfInt32, raw, "", nil
		return
	}
	f.fields = append(f.fields, &vdfField{kind: vdfInt32, key: key, raw: raw})
}
