package main

import (
	"bytes"
	"cmp"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
)

// Resource types (winuser.h).
const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtManifest  = 24
)

// langEnUS is the language every resource is stored under, as Windows
// resource compilers do by default.
const langEnUS = 0x0409

// resource is one Windows resource with a numeric type and ID.
type resource struct {
	typ, id uint16
	data    []byte
}

// relocation types for an image-relative 32-bit address, per machine.
var addr32NB = map[uint16]uint16{
	pe.IMAGE_FILE_MACHINE_AMD64: 3, // IMAGE_REL_AMD64_ADDR32NB
	pe.IMAGE_FILE_MACHINE_ARM64: 2, // IMAGE_REL_ARM64_ADDR32NB
	pe.IMAGE_FILE_MACHINE_I386:  7, // IMAGE_REL_I386_DIR32NB
}

// machines maps GOARCH to the COFF machine type.
var machines = map[string]uint16{
	"amd64": pe.IMAGE_FILE_MACHINE_AMD64,
	"arm64": pe.IMAGE_FILE_MACHINE_ARM64,
	"386":   pe.IMAGE_FILE_MACHINE_I386,
}

// buildRsrc lays out a .rsrc section for res: the three-level resource
// directory (type, ID, language), the data entries, then the data. It
// returns the section bytes and the offsets of the data entries' address
// fields, which hold section-relative offsets and need relocating to image
// addresses by the linker.
func buildRsrc(res []resource) (section []byte, relocs []uint32) {
	res = slices.Clone(res)
	slices.SortFunc(res, func(a, b resource) int { return cmp.Or(cmp.Compare(a.typ, b.typ), cmp.Compare(a.id, b.id)) })

	var types []uint16
	for _, r := range res {
		if len(types) == 0 || types[len(types)-1] != r.typ {
			types = append(types, r.typ)
		}
	}
	const dirSize, entrySize, dataEntrySize = 16, 8, 16
	// Offsets of each part.
	off := dirSize + entrySize*len(types)
	typeDir := make([]int, len(types))
	for i, t := range types {
		typeDir[i] = off
		n := 0
		for _, r := range res {
			if r.typ == t {
				n++
			}
		}
		off += dirSize + entrySize*n
	}
	langDir := make([]int, len(res))
	for i := range res {
		langDir[i] = off
		off += dirSize + entrySize
	}
	dataEntry := make([]int, len(res))
	for i := range res {
		dataEntry[i] = off
		off += dataEntrySize
	}
	dataAt := make([]int, len(res))
	for i, r := range res {
		off = (off + 7) &^ 7
		dataAt[i] = off
		off += len(r.data)
	}
	off = (off + 7) &^ 7

	b := make([]byte, off)
	le := binary.LittleEndian
	dir := func(at, ids int) {
		le.PutUint16(b[at+14:], uint16(ids)) // NumberOfIdEntries; the rest is zero
	}
	entry := func(at int, id uint16, target int, subdir bool) {
		le.PutUint32(b[at:], uint32(id))
		v := uint32(target)
		if subdir {
			v |= 1 << 31
		}
		le.PutUint32(b[at+4:], v)
	}
	dir(0, len(types))
	k := 0
	for i, t := range types {
		entry(dirSize+entrySize*i, t, typeDir[i], true)
		n := 0
		for k+n < len(res) && res[k+n].typ == t {
			n++
		}
		dir(typeDir[i], n)
		for j := range n {
			entry(typeDir[i]+dirSize+entrySize*j, res[k+j].id, langDir[k+j], true)
		}
		k += n
	}
	for i, r := range res {
		dir(langDir[i], 1)
		entry(langDir[i]+dirSize, langEnUS, dataEntry[i], false)
		le.PutUint32(b[dataEntry[i]:], uint32(dataAt[i])) // relocated
		le.PutUint32(b[dataEntry[i]+4:], uint32(len(r.data)))
		relocs = append(relocs, uint32(dataEntry[i]))
		copy(b[dataAt[i]:], r.data)
	}
	return b, relocs
}

// coffObject wraps a .rsrc section in a COFF object file for machine: the
// form the Go linker takes as a .syso file. The output depends only on the
// input; there is no timestamp.
func coffObject(machine uint16, res []resource) ([]byte, error) {
	relType, ok := addr32NB[machine]
	if !ok {
		return nil, fmt.Errorf("unsupported machine %#x", machine)
	}
	section, relocs := buildRsrc(res)
	const fileHeader, sectionHeader, relocSize = 20, 40, 10
	rawAt := fileHeader + sectionHeader
	relocAt := rawAt + len(section)
	symAt := relocAt + relocSize*len(relocs)
	if len(relocs) > 0xffff {
		return nil, errors.New("too many resources")
	}

	var w bytes.Buffer
	le := binary.LittleEndian
	put := func(v any) { _ = binary.Write(&w, le, v) }
	put(pe.FileHeader{
		Machine:              machine,
		NumberOfSections:     1,
		PointerToSymbolTable: uint32(symAt),
		NumberOfSymbols:      1,
	})
	sh := pe.SectionHeader32{
		SizeOfRawData:        uint32(len(section)),
		PointerToRawData:     uint32(rawAt),
		PointerToRelocations: uint32(relocAt),
		NumberOfRelocations:  uint16(len(relocs)),
		Characteristics:      pe.IMAGE_SCN_CNT_INITIALIZED_DATA | pe.IMAGE_SCN_MEM_READ,
	}
	copy(sh.Name[:], ".rsrc")
	put(sh)
	w.Write(section)
	for _, at := range relocs {
		put(pe.Reloc{VirtualAddress: at, SymbolTableIndex: 0, Type: relType})
	}
	// One symbol: the section itself, which the relocations refer to.
	sym := pe.COFFSymbol{SectionNumber: 1, StorageClass: 3} // IMAGE_SYM_CLASS_STATIC
	copy(sym.Name[:], ".rsrc")
	put(sym)
	put(uint32(4)) // empty string table
	return w.Bytes(), nil
}

// iconResources turns an .ico file into RT_ICON resources with IDs 1..n
// and one RT_GROUP_ICON resource with ID 1 that lists them.
func iconResources(ico []byte) ([]resource, error) {
	le := binary.LittleEndian
	if len(ico) < 6 || le.Uint16(ico[0:]) != 0 || le.Uint16(ico[2:]) != 1 {
		return nil, errors.New("not an .ico file")
	}
	n := int(le.Uint16(ico[4:]))
	if n == 0 || len(ico) < 6+16*n {
		return nil, errors.New("truncated .ico directory")
	}
	group := make([]byte, 6+14*n)
	copy(group, ico[:6])
	var res []resource
	for i := range n {
		e := ico[6+16*i : 6+16*(i+1)]
		size, at := le.Uint32(e[8:]), le.Uint32(e[12:])
		if uint64(at)+uint64(size) > uint64(len(ico)) {
			return nil, fmt.Errorf("icon %d lies outside the file", i)
		}
		res = append(res, resource{typ: rtIcon, id: uint16(i + 1), data: ico[at : at+size]})
		g := group[6+14*i:]
		copy(g, e[:12]) // width, height, colours, reserved, planes, bit count, size
		le.PutUint16(g[12:], uint16(i+1))
	}
	return append(res, resource{typ: rtGroupIcon, id: 1, data: group}), nil
}

// findResource returns the data of resource (typ, id) in any language from
// a linked PE file, or nil if there is none. It reads the image's resource
// directory, so it checks what the linker produced, not what we wrote.
func findResource(f *pe.File, typ, id uint16) ([]byte, error) {
	sect := f.Section(".rsrc")
	if sect == nil {
		return nil, nil
	}
	b, err := sect.Data()
	if err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	lookup := func(dirAt uint32, want uint16, any bool) (uint32, bool, error) {
		if int(dirAt)+16 > len(b) {
			return 0, false, errors.New("resource directory out of range")
		}
		n := int(le.Uint16(b[dirAt+12:])) + int(le.Uint16(b[dirAt+14:]))
		for i := range n {
			e := int(dirAt) + 16 + 8*i
			if e+8 > len(b) {
				return 0, false, errors.New("resource entry out of range")
			}
			name, target := le.Uint32(b[e:]), le.Uint32(b[e+4:])
			if any || (name&(1<<31) == 0 && uint16(name) == want) {
				return target, true, nil
			}
		}
		return 0, false, nil
	}
	t, ok, err := lookup(0, typ, false)
	if !ok || err != nil {
		return nil, err
	}
	t, ok, err = lookup(t&^(1<<31), id, false)
	if !ok || err != nil {
		return nil, err
	}
	t, ok, err = lookup(t&^(1<<31), 0, true)
	if !ok || err != nil {
		return nil, err
	}
	if int(t)+16 > len(b) {
		return nil, errors.New("data entry out of range")
	}
	rva, size := le.Uint32(b[t:]), le.Uint32(b[t+4:])
	start := int64(rva) - int64(sect.VirtualAddress)
	if start < 0 || start+int64(size) > int64(len(b)) {
		return nil, fmt.Errorf("resource data at RVA %#x is outside .rsrc", rva)
	}
	return b[start : start+int64(size)], nil
}
