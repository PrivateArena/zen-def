package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Windows icon is a build artifact with no runtime check behind it: Gio
// registers its window class with the icon resource numbered 1 (iconID in
// gioui.org/app/os_windows.go) and discards the error when that load fails. So
// the entire contract is "the .syso committed beside this file defines a group
// icon whose id is 1" - and if the resource generator ever numbers it
// differently, the shipped app shows a generic tile and nothing, anywhere,
// reports it.
//
// There is no build tag on purpose: the artifact is produced by a cross build but
// committed from any host, so the check has to run wherever the tests run.
func TestWindowsResourcePublishesIconOne(t *testing.T) {
	names, err := filepath.Glob("*.syso")
	if err != nil {
		t.Fatalf("looking for a committed resource: %v", err)
	}
	if len(names) == 0 {
		t.Skip("no .syso beside this test; see the go:generate line for the one to commit")
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			// A name without an architecture is linked into every Windows build,
			// including the ones whose machine it does not match.
			if !strings.Contains(name, "_windows_") {
				t.Errorf("%s: the name must carry the architecture (_windows_amd64, "+
					"_windows_arm64): a bare _windows.syso is linked into every Windows build", name)
			}
			obj, err := os.ReadFile(name)
			if err != nil {
				t.Fatalf("%s: %v\nregenerate it: go generate ./...", name, err)
			}
			checkIconOne(t, name, obj)
		})
	}
}

func checkIconOne(t *testing.T, name string, obj []byte) {
	t.Helper()
	rsrc, err := coffSection(obj, ".rsrc")
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	types, err := resourceChildren(rsrc, 0)
	if err != nil {
		t.Fatalf("%s: resource directory: %v", name, err)
	}
	const (
		rtIcon      = 3
		rtGroupIcon = 14
	)
	var group, images int
	for _, typ := range types {
		if !typ.isDir {
			continue
		}
		entries, err := resourceChildren(rsrc, typ.offset)
		if err != nil {
			t.Fatalf("%s: resource type %d: %v", name, typ.id, err)
		}
		switch typ.id {
		case rtGroupIcon:
			for _, g := range entries {
				if g.id == 1 {
					group++
				} else {
					t.Errorf("group icon id = %d; Gio only ever loads id 1", g.id)
				}
			}
		case rtIcon:
			images += len(entries)
		}
	}
	if group != 1 {
		t.Errorf("%s: found %d group icons with id 1, want exactly 1 (RT_GROUP_ICON=%d, RT_ICON images=%d)",
			name, group, rtGroupIcon, images)
	}
	if images == 0 {
		t.Errorf("%s: the resource carries no RT_ICON images to assemble", name)
	}
}

// coffSection returns the raw data of a named COFF section.
func coffSection(obj []byte, name string) ([]byte, error) {
	if len(obj) < 20 {
		return nil, errors.New("object file is too short to hold a COFF header")
	}
	sections := int(binary.LittleEndian.Uint16(obj[2:]))
	table := 20 + int(binary.LittleEndian.Uint16(obj[16:]))
	for i := 0; i < sections; i++ {
		h := table + i*40
		if h+40 > len(obj) {
			return nil, errors.New("section table runs past the object file")
		}
		if string(bytes.TrimRight(obj[h:h+8], "\x00")) != name {
			continue
		}
		size := int(binary.LittleEndian.Uint32(obj[h+16:]))
		start := int(binary.LittleEndian.Uint32(obj[h+20:]))
		if start+size > len(obj) {
			return nil, errors.New("section data runs past the object file")
		}
		return obj[start : start+size], nil
	}
	return nil, errors.New("no " + name + " section")
}

type resourceRef struct {
	id     uint32
	offset uint32
	isDir  bool
}

// resourceChildren reads the entries of one resource directory. Offsets are
// relative to the start of the section, and the high bit of an offset marks a
// nested directory rather than a leaf.
func resourceChildren(data []byte, dir uint32) ([]resourceRef, error) {
	if int(dir)+16 > len(data) {
		return nil, errors.New("directory header runs past the section")
	}
	named := binary.LittleEndian.Uint16(data[dir+12:])
	ids := binary.LittleEndian.Uint16(data[dir+14:])
	total := int(named) + int(ids)
	if int(dir)+16+total*8 > len(data) {
		return nil, errors.New("directory entries run past the section")
	}
	out := make([]resourceRef, 0, total)
	for i := 0; i < total; i++ {
		e := int(dir) + 16 + i*8
		name, ref := binary.LittleEndian.Uint32(data[e:]), binary.LittleEndian.Uint32(data[e+4:])
		if name&0x80000000 != 0 {
			// A long name we do not expect from a generated resource.
			return nil, errors.New("named resource entries are not supported by this check")
		}
		out = append(out, resourceRef{id: name, offset: ref & 0x7fffffff, isDir: ref&0x80000000 != 0})
	}
	return out, nil
}
