package main

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"math"
	"testing"
)

const (
	// AArch64 encodings, checked with clang -target aarch64-linux-gnu.
	insnAddW0W2Imm = 0x11048c40 // add w0, w2, #0x123
	insnMovW0Zero  = 0x2a1f03e0 // mov w0, wzr
	insnRet        = 0xd65f03c0 // ret

	fixtureAddend     = 0x123
	fixtureDispatcher = 0x2000
	fixtureCodeOffset = 0x1000
)

// buildShiftedELF returns an AArch64 shared object whose executable segment
// is loaded 0x1000 bytes above its file offset, as in libraries linked
// without page-padded segments. The dispatcher at virtual address 0x2000
// returns protocol+0x123. The bytes at file offset 0x2000 hold a different
// function returning 0, which is what a loader that ignores PT_LOAD and maps
// the file flat would execute instead.
func buildShiftedELF(t *testing.T) []byte {
	t.Helper()
	const (
		headerSize  = 64
		programSize = 56
		pageAlign   = 0x1000
		codeVaddr   = fixtureDispatcher
		decoyOffset = fixtureDispatcher
		imageSize   = decoyOffset + 8
		codeSize    = imageSize - fixtureCodeOffset
	)
	programs := []elf.Prog64{
		{Type: uint32(elf.PT_LOAD), Flags: uint32(elf.PF_R), Off: 0, Vaddr: 0, Paddr: 0, Filesz: fixtureCodeOffset, Memsz: fixtureCodeOffset, Align: pageAlign},
		{Type: uint32(elf.PT_LOAD), Flags: uint32(elf.PF_R | elf.PF_X), Off: fixtureCodeOffset, Vaddr: codeVaddr, Paddr: codeVaddr, Filesz: codeSize, Memsz: codeSize, Align: pageAlign},
	}
	header := elf.Header64{
		Type:      uint16(elf.ET_DYN),
		Machine:   uint16(elf.EM_AARCH64),
		Version:   uint32(elf.EV_CURRENT),
		Phoff:     headerSize,
		Ehsize:    headerSize,
		Phentsize: programSize,
		Phnum:     uint16(len(programs)),
	}
	copy(header.Ident[:], elf.ELFMAG)
	header.Ident[elf.EI_CLASS] = byte(elf.ELFCLASS64)
	header.Ident[elf.EI_DATA] = byte(elf.ELFDATA2LSB)
	header.Ident[elf.EI_VERSION] = byte(elf.EV_CURRENT)

	var buffer bytes.Buffer
	if err := binary.Write(&buffer, binary.LittleEndian, header); err != nil {
		t.Fatalf("encode ELF header: %v", err)
	}
	if err := binary.Write(&buffer, binary.LittleEndian, programs); err != nil {
		t.Fatalf("encode program headers: %v", err)
	}
	image := make([]byte, imageSize)
	copy(image, buffer.Bytes())
	binary.LittleEndian.PutUint32(image[fixtureCodeOffset:], insnAddW0W2Imm)
	binary.LittleEndian.PutUint32(image[fixtureCodeOffset+4:], insnRet)
	binary.LittleEndian.PutUint32(image[decoyOffset:], insnMovW0Zero)
	binary.LittleEndian.PutUint32(image[decoyOffset+4:], insnRet)
	return image
}

func TestExtractRunsDispatcherAtVirtualAddress(t *testing.T) {
	image := buildShiftedELF(t)
	protocols := []uint32{1, 7, math.MaxUint32}

	result, err := extract(image, fixtureDispatcher, protocols)
	if err != nil {
		t.Fatalf("extract(dispatcher %#x) error = %v, want nil", fixtureDispatcher, err)
	}
	for _, protocol := range protocols {
		want := protocol + fixtureAddend
		row := result.rows[protocol]
		if row == nil {
			t.Errorf("extract() protocol %d row = nil, want every route %#08x", int32(protocol), want)
			continue
		}
		for crc, got := range row {
			if got != want {
				t.Errorf("extract() protocol %d route %d = %#08x, want %#08x", int32(protocol), crc, got, want)
				break
			}
		}
	}
}

func TestExtractRejectsDispatcherOutsideExecutableSegment(t *testing.T) {
	image := buildShiftedELF(t)
	tests := []struct {
		name   string
		offset uint64
	}{
		{name: "read-only segment", offset: 0x40},
		{name: "unmapped gap between segments", offset: 0x1800},
		{name: "past executable segment", offset: fixtureDispatcher + uint64(len(image)-fixtureCodeOffset)},
		{name: "unaligned", offset: fixtureDispatcher + 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := extract(image, tt.offset, []uint32{1}); err == nil {
				t.Errorf("extract(dispatcher %#x) error = nil, want rejection", tt.offset)
			}
		})
	}
}

func TestExtractRejectsNonAArch64Library(t *testing.T) {
	image := buildShiftedELF(t)
	binary.LittleEndian.PutUint16(image[18:], uint16(elf.EM_X86_64))

	if _, err := extract(image, fixtureDispatcher, []uint32{1}); err == nil {
		t.Errorf("extract(x86-64 library) error = nil, want rejection")
	}
}
