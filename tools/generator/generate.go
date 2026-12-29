package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	aronaprotos "github.com/arisu-archive/arona-protos/protos"
	planaprotos "github.com/arisu-archive/plana-protos/protos"
)

const routeCount = 99

var errOutputStale = errors.New("generated output is stale")

func run(cfg config, out io.Writer, loadProtocols func(string) []uint32) error {
	offset, empty, err := readOffset(cfg.offsetPath)
	if err != nil {
		return err
	}
	if empty {
		if cfg.check {
			return fmt.Errorf("empty offset file %q", cfg.offsetPath)
		}
		return reportf(out, "skipped: empty offset file %s\n", cfg.offsetPath)
	}

	protocols := loadProtocols(cfg.packageName)
	protocolHash := hashProtocols(protocols)
	image, err := os.ReadFile(cfg.libraryPath)
	if err != nil {
		return fmt.Errorf("read library %q: %w", cfg.libraryPath, err)
	}
	meta := metadata{
		packageName:  cfg.packageName,
		version:      cfg.version,
		libraryHash:  sha256.Sum256(image),
		offset:       offset,
		protocolHash: protocolHash,
	}
	prefix := meta.headerPrefix()
	current, err := readOutput(cfg.outputPath, cfg.check)
	if err != nil {
		return err
	}
	if !cfg.check && validCache(current, prefix) {
		return reportf(out, "cache hit: %s\n", cfg.outputPath)
	}

	result, err := extract(image, offset, protocols)
	if err != nil {
		return fmt.Errorf("extract %s table: %w", cfg.packageName, err)
	}
	source, err := render(cfg, meta, protocols, result)
	if err != nil {
		return err
	}
	if cfg.check {
		if !bytes.Equal(current, source) {
			return fmt.Errorf("%w: %s", errOutputStale, cfg.outputPath)
		}
		return reportf(out, "verified %s\n", cfg.outputPath)
	}
	if err := writeAtomic(cfg.outputPath, source); err != nil {
		return err
	}
	return reportf(out, "wrote %s\n", cfg.outputPath)
}

func readOffset(path string) (uint64, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false, fmt.Errorf("read dispatcher offset %q: %w", path, err)
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return 0, true, nil
	}
	offset, err := strconv.ParseUint(text, 0, 64)
	if err != nil {
		return 0, false, fmt.Errorf("parse dispatcher offset %q: %w", text, err)
	}
	return offset, false, nil
}

func protocolSigned(protocol uint32) int32 {
	return int32(protocol) //nolint:gosec // G115: Protocol IDs are signed 32-bit values carried as raw 32-bit register words.
}

func collectProtocolIDs[T ~int32](values []T) []uint32 {
	protocols := make([]uint32, len(values))
	for i, protocol := range values {
		protocols[i] = uint32(protocol)
	}
	return protocols
}

func protocolIDs(packageName string) []uint32 {
	var protocols []uint32
	if packageName == "arona" {
		protocols = collectProtocolIDs(aronaprotos.ProtocolValues())
	} else {
		protocols = collectProtocolIDs(planaprotos.ProtocolValues())
	}
	slices.Sort(protocols)
	return slices.Compact(protocols)
}

func hashProtocols(protocols []uint32) [sha256.Size]byte {
	count := uint64(len(protocols))
	if count > math.MaxUint32 {
		panic(fmt.Sprintf("protocol count %d exceeds uint32", count))
	}
	data := make([]byte, 4+len(protocols)*4)
	binary.LittleEndian.PutUint32(data, uint32(count))
	for i, protocol := range protocols {
		binary.LittleEndian.PutUint32(data[4+i*4:], protocol)
	}
	return sha256.Sum256(data)
}

func reportf(out io.Writer, formatText string, args ...any) error {
	if _, err := fmt.Fprintf(out, formatText, args...); err != nil {
		return fmt.Errorf("write status: %w", err)
	}
	return nil
}
