package main

import (
	"bytes"
	"debug/elf"
	"errors"
	"fmt"
	"math"
	"slices"

	uc "github.com/unicorn-engine/unicorn/bindings/go/unicorn"
)

const (
	imageBase        = uint64(0x10000000)
	pageSize         = uint64(0x1000)
	maxSegmentEnd    = uint64(1) << 40
	invocationCount  = routeCount * 2
	stackStride      = uint64(0x10000)
	executionTimeout = uint64(100000)
	instructionLimit = uint64(4096)
)

type extraction struct {
	rows map[uint32]*[routeCount]uint32
}

type emulator struct {
	machine      uc.Unicorn
	context      uc.Context
	entry        uint64
	returnTarget uint64
	stackBase    uint64
	stackSize    uint64
	zeroStack    []byte
}

func extract(image []byte, offset uint64, protocols []uint32) (_ extraction, err error) {
	emu, err := newEmulator(image, offset)
	if err != nil {
		return extraction{}, err
	}
	defer func() {
		err = errors.Join(err, emu.close())
	}()

	rows := make(map[uint32]*[routeCount]uint32, len(protocols))
	for _, protocol := range protocols {
		if err = emu.resetStack(); err != nil {
			return extraction{}, fmt.Errorf("protocol %d: clear stack: %w", protocolSigned(protocol), err)
		}
		var values [routeCount]uint32
		for crc := range uint32(routeCount) {
			var first, second uint32
			first, err = emu.invoke(crc, protocol)
			if err != nil {
				return extraction{}, fmt.Errorf("protocol %d crc %d: %w", protocolSigned(protocol), crc, err)
			}
			second, err = emu.invoke(crc+routeCount, protocol)
			if err != nil {
				return extraction{}, fmt.Errorf("protocol %d crc %d: %w", protocolSigned(protocol), crc+routeCount, err)
			}
			if first != second {
				return extraction{}, fmt.Errorf("protocol %d is not periodic at crc %d: got %d and %d", protocolSigned(protocol), crc, first, second)
			}
			values[crc] = first
		}
		if slices.ContainsFunc(values[:], func(value uint32) bool { return value != protocol }) {
			rows[protocol] = &values
		}
	}
	return extraction{rows: rows}, nil
}

// segment is a PT_LOAD segment: data is its file-backed part, and the rest
// of memsz is zero-filled.
type segment struct {
	vaddr      uint64
	memsz      uint64
	data       []byte
	executable bool
}

// loadSegments returns the PT_LOAD segments of an AArch64 ELF64 library.
func loadSegments(image []byte) ([]segment, error) {
	if len(image) == 0 {
		return nil, errors.New("library is empty")
	}
	file, err := elf.NewFile(bytes.NewReader(image))
	if err != nil {
		return nil, fmt.Errorf("parse ELF library: %w", err)
	}
	if file.Class != elf.ELFCLASS64 || file.Data != elf.ELFDATA2LSB || file.Machine != elf.EM_AARCH64 {
		return nil, fmt.Errorf("library is %v %v %v, want ELFCLASS64 ELFDATA2LSB EM_AARCH64", file.Class, file.Data, file.Machine)
	}
	var segments []segment
	for _, prog := range file.Progs {
		if prog.Type != elf.PT_LOAD || prog.Memsz == 0 {
			continue
		}
		if prog.Filesz > prog.Memsz || prog.Off > uint64(len(image)) || prog.Filesz > uint64(len(image))-prog.Off {
			return nil, fmt.Errorf("PT_LOAD segment at file offset %#x with file size %#x exceeds the library or its memory size %#x", prog.Off, prog.Filesz, prog.Memsz)
		}
		if prog.Vaddr > maxSegmentEnd || prog.Memsz > maxSegmentEnd-prog.Vaddr {
			return nil, fmt.Errorf("PT_LOAD segment at virtual address %#x with memory size %#x is too large to map", prog.Vaddr, prog.Memsz)
		}
		segments = append(segments, segment{
			vaddr:      prog.Vaddr,
			memsz:      prog.Memsz,
			data:       image[prog.Off : prog.Off+prog.Filesz],
			executable: prog.Flags&elf.PF_X != 0,
		})
	}
	if len(segments) == 0 {
		return nil, errors.New("library has no PT_LOAD segments")
	}
	return segments, nil
}

// checkDispatcher reports an error unless offset, a virtual address relative
// to the library's load base, is an aligned instruction inside the
// file-backed part of an executable segment.
func checkDispatcher(segments []segment, offset uint64) error {
	if offset%4 != 0 {
		return fmt.Errorf("dispatcher offset %#x is not 4-byte aligned", offset)
	}
	for _, seg := range segments {
		if seg.executable && offset >= seg.vaddr && offset-seg.vaddr < uint64(len(seg.data)) {
			return nil
		}
	}
	return fmt.Errorf("dispatcher offset %#x is not inside an executable PT_LOAD segment", offset)
}

func newEmulator(image []byte, offset uint64) (_ *emulator, err error) {
	segments, err := loadSegments(image)
	if err != nil {
		return nil, err
	}
	if err = checkDispatcher(segments, offset); err != nil {
		return nil, err
	}
	// Segments are mapped at their virtual addresses, which differ from their
	// file offsets in libraries linked without page-padded segments.
	spanStart, spanEnd := uint64(math.MaxUint64), uint64(0)
	for _, seg := range segments {
		spanStart = min(spanStart, seg.vaddr&^(pageSize-1))
		spanEnd = max(spanEnd, (seg.vaddr+seg.memsz+pageSize-1)&^(pageSize-1))
	}
	imageSize := spanEnd - spanStart
	stackSize := uint64(invocationCount) * stackStride
	stackBase := imageBase + spanEnd + pageSize
	returnTarget := stackBase + stackSize + pageSize

	machine, err := uc.NewUnicorn(uc.ARCH_ARM64, uc.MODE_ARM)
	if err != nil {
		return nil, fmt.Errorf("create arm64 emulator: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, machine.Close())
		}
	}()
	if err = machine.MemMapProt(imageBase+spanStart, imageSize, uc.PROT_READ|uc.PROT_WRITE); err != nil {
		return nil, fmt.Errorf("map library: %w", err)
	}
	for _, seg := range segments {
		if err = machine.MemWrite(imageBase+seg.vaddr, seg.data); err != nil {
			return nil, fmt.Errorf("load segment at %#x: %w", seg.vaddr, err)
		}
	}
	if err = machine.MemProtect(imageBase+spanStart, imageSize, uc.PROT_READ|uc.PROT_EXEC); err != nil {
		return nil, fmt.Errorf("protect library: %w", err)
	}
	if err = machine.MemMapProt(stackBase, stackSize, uc.PROT_READ|uc.PROT_WRITE); err != nil {
		return nil, fmt.Errorf("map stack arena: %w", err)
	}
	registers := []int{uc.ARM64_REG_X0, uc.ARM64_REG_SP, uc.ARM64_REG_LR}
	values := []uint64{0, stackBase + stackStride, returnTarget}
	if err = machine.RegWriteBatch(registers, values); err != nil {
		return nil, fmt.Errorf("initialize registers: %w", err)
	}
	context, err := machine.ContextSave(nil)
	if err != nil {
		return nil, fmt.Errorf("save clean context: %w", err)
	}
	return &emulator{
		machine:      machine,
		context:      context,
		entry:        imageBase + offset,
		returnTarget: returnTarget,
		stackBase:    stackBase,
		stackSize:    stackSize,
		zeroStack:    make([]byte, stackSize),
	}, nil
}

func (e *emulator) resetStack() error {
	if err := e.machine.MemWrite(e.stackBase, e.zeroStack); err != nil {
		return fmt.Errorf("write zero stack: %w", err)
	}
	return nil
}

func (e *emulator) invoke(crc, protocol uint32) (uint32, error) {
	if err := e.machine.ContextRestore(e.context); err != nil {
		return 0, fmt.Errorf("restore context: %w", err)
	}
	stackPointer := e.stackBase + (uint64(crc)+1)*stackStride
	registers := []int{uc.ARM64_REG_X1, uc.ARM64_REG_X2, uc.ARM64_REG_SP}
	values := []uint64{uint64(crc), uint64(protocol), stackPointer}
	if err := e.machine.RegWriteBatch(registers, values); err != nil {
		return 0, fmt.Errorf("write input registers: %w", err)
	}
	options := uc.UcOptions{Timeout: executionTimeout, Count: instructionLimit}
	if err := e.machine.StartWithOptions(e.entry, e.returnTarget, &options); err != nil {
		return 0, fmt.Errorf("execute dispatcher: %w", err)
	}
	values, err := e.machine.RegReadBatch([]int{uc.ARM64_REG_PC, uc.ARM64_REG_X0})
	if err != nil {
		return 0, fmt.Errorf("read result registers: %w", err)
	}
	if values[0] != e.returnTarget {
		return 0, fmt.Errorf("dispatcher stopped at %#x instead of return target %#x", values[0], e.returnTarget)
	}
	result := values[1]
	if result > math.MaxUint32 {
		return 0, fmt.Errorf("dispatcher returned non-uint32 value %#x", result)
	}
	return uint32(result), nil
}

func (e *emulator) close() error {
	if err := e.machine.Close(); err != nil {
		return fmt.Errorf("close emulator: %w", err)
	}
	return nil
}
