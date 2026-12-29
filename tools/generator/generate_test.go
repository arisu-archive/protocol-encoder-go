package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

const protocolDigestPrefix = "// tablegen-protocol-sha256: "

func newAronaOutputPath(t *testing.T) string {
	t.Helper()
	outputDir := filepath.Join(t.TempDir(), "arona")
	mustMkdirAll(t, outputDir)
	return filepath.Join(outputDir, "table_gen.go")
}

func assertFileContent(t *testing.T, path string, want []byte) {
	t.Helper()
	if !bytes.Equal(mustReadFile(t, path), want) {
		t.Errorf("file %q content changed", path)
	}
}

func tamperCellAndRecomputeBodyDigest(t *testing.T, source []byte) []byte {
	t.Helper()
	separator := []byte("\n\n")
	splitIdx := bytes.Index(source, separator)
	if splitIdx < 0 {
		t.Fatal("generated source missing header/body separator")
	}
	header := source[:splitIdx]
	body := slices.Clone(source[splitIdx+len(separator):])

	marker := []byte("0x")
	cellIdx := bytes.Index(body, marker)
	if cellIdx < 0 || cellIdx+10 > len(body) {
		t.Fatal("generated body missing hex table cell")
	}
	digitIdx := cellIdx + 9
	if body[digitIdx] == '0' {
		body[digitIdx] = '1'
	} else {
		body[digitIdx] = '0'
	}

	bodyLineIdx := bytes.Index(header, []byte(bodyDigestPrefix))
	if bodyLineIdx < 0 {
		t.Fatalf("generated header missing %q", bodyDigestPrefix)
	}
	digestStart := bodyLineIdx + len(bodyDigestPrefix)
	digestEnd := digestStart + sha256.Size*2
	if digestEnd > len(header) {
		t.Fatal("generated header truncated body digest")
	}

	newDigest := fmt.Appendf(nil, "%x", sha256.Sum256(body))
	tampered := make([]byte, 0, len(source))
	tampered = append(tampered, header[:digestStart]...)
	tampered = append(tampered, newDigest...)
	tampered = append(tampered, header[digestEnd:]...)
	tampered = append(tampered, separator...)
	tampered = append(tampered, body...)
	return tampered
}

func TestCheckRecomputesAndRejectsTamperedCacheHit(t *testing.T) {
	workDir := t.TempDir()
	inputs := writeFixtureInputs(t, workDir)
	outputDir := filepath.Join(workDir, "arona")
	mustMkdirAll(t, outputDir)
	outputPath := filepath.Join(outputDir, "table_gen.go")

	baseArgs := []string{
		"--package", "arona",
		"--library", inputs.libraryPath,
		"--offset", inputs.offsetPath,
		"--version", "1.0.0",
		"--output", outputPath,
	}
	checkArgs := slices.Concat(baseArgs, []string{"--check"})

	if err := executeFixtureGeneratorCommand(baseArgs...); err != nil {
		t.Fatalf("initial generate error = %v, want nil", err)
	}
	validInfo := mustStat(t, outputPath)
	validBytes := mustReadFile(t, outputPath)

	// Control: --check succeeds on the valid generated output without rewriting or modifying it.
	if err := executeFixtureGeneratorCommand(checkArgs...); err != nil {
		t.Fatalf("--check on valid output error = %v, want nil", err)
	}
	assertFileUnchanged(t, outputPath, validInfo, validBytes)

	// Tamper one table cell and update tablegen-body-sha256 so cache validation still passes.
	tamperedBytes := tamperCellAndRecomputeBodyDigest(t, validBytes)
	if bytes.Equal(tamperedBytes, validBytes) {
		t.Fatal("tampered copy unexpectedly identical to valid output")
	}
	mustWriteFile(t, outputPath, tamperedBytes, generatedFileMode)
	tamperedInfo := mustStat(t, outputPath)

	// Normal generation must still take the cache hit and leave the tampered copy untouched.
	if err := executeFixtureGeneratorCommand(baseArgs...); err != nil {
		t.Fatalf("normal generate on cache-valid tampered copy error = %v, want nil", err)
	}
	assertFileUnchanged(t, outputPath, tamperedInfo, tamperedBytes)

	// --check must recompute from the library, reject the stale tampered copy, and leave it untouched.
	err := executeFixtureGeneratorCommand(checkArgs...)
	if !errors.Is(err, errOutputStale) {
		t.Fatalf("--check on tampered copy with updated body digest error = %v, want %v", err, errOutputStale)
	}
	assertFileUnchanged(t, outputPath, tamperedInfo, tamperedBytes)
}

func TestCheckFailureCasesAndNonWriting(t *testing.T) {
	workDir := t.TempDir()
	inputs := writeFixtureInputs(t, workDir)

	emptyOffset := filepath.Join(workDir, "empty-offset.txt")
	mustWriteFile(t, emptyOffset, []byte("  \n\t "), 0o600)
	invalidOffset := filepath.Join(workDir, "invalid-offset.txt")
	mustWriteFile(t, invalidOffset, []byte("not-a-hex-number\n"), 0o600)
	outOfRangeOffset := filepath.Join(workDir, "ro-offset.txt")
	mustWriteFile(t, outOfRangeOffset, []byte("0x40\n"), 0o600)
	invalidLib := filepath.Join(workDir, "corrupt.so")
	mustWriteFile(t, invalidLib, []byte("not an elf binary"), 0o600)

	t.Run("missing output file", func(t *testing.T) {
		outputPath := newAronaOutputPath(t)
		err := executeGeneratorCommand(
			"--package", "arona",
			"--library", inputs.libraryPath,
			"--offset", inputs.offsetPath,
			"--version", "1.0.0",
			"--output", outputPath,
			"--check",
		)
		if err == nil {
			t.Fatal("--check with missing output file error = nil, want error")
		}
		assertFileNotExist(t, outputPath)
	})

	existingOutput := newAronaOutputPath(t)
	sentinel := []byte("// existing table sentinel\n")
	mustWriteFile(t, existingOutput, sentinel, generatedFileMode)

	tests := []struct {
		name        string
		libraryPath string
		offsetPath  string
	}{
		{name: "empty offset file", libraryPath: inputs.libraryPath, offsetPath: emptyOffset},
		{name: "missing offset file", libraryPath: inputs.libraryPath, offsetPath: filepath.Join(workDir, "missing-offset.txt")},
		{name: "invalid offset value", libraryPath: inputs.libraryPath, offsetPath: invalidOffset},
		{name: "missing library file", libraryPath: filepath.Join(workDir, "missing.so"), offsetPath: inputs.offsetPath},
		{name: "invalid library file", libraryPath: invalidLib, offsetPath: inputs.offsetPath},
		{name: "dispatcher outside executable segment", libraryPath: inputs.libraryPath, offsetPath: outOfRangeOffset},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := executeGeneratorCommand(
				"--package", "arona",
				"--library", tt.libraryPath,
				"--offset", tt.offsetPath,
				"--version", "1.0.0",
				"--output", existingOutput,
				"--check",
			)
			if err == nil {
				t.Errorf("--check (%s) error = nil, want error", tt.name)
			}
			assertFileContent(t, existingOutput, sentinel)
		})
	}
}

func TestGenerateEmptyOffsetSkipsAndErrorsPreserveExistingOutput(t *testing.T) {
	workDir := t.TempDir()
	inputs := writeFixtureInputs(t, workDir)

	emptyOffset := filepath.Join(workDir, "empty-offset.txt")
	mustWriteFile(t, emptyOffset, []byte(" \t\r\n "), 0o600)
	invalidLib := filepath.Join(workDir, "corrupt.so")
	mustWriteFile(t, invalidLib, []byte("not an elf binary"), 0o600)

	t.Run("empty offset skips and preserves existing output", func(t *testing.T) {
		outputPath := newAronaOutputPath(t)
		sentinel := []byte("// keep existing table\n")
		mustWriteFile(t, outputPath, sentinel, generatedFileMode)

		err := executeGeneratorCommand(
			"--package", "arona",
			"--library", inputs.libraryPath,
			"--offset", emptyOffset,
			"--version", "1.0.0",
			"--output", outputPath,
		)
		if err != nil {
			t.Fatalf("generate with empty offset error = %v, want nil", err)
		}
		assertFileContent(t, outputPath, sentinel)
	})

	t.Run("empty offset skips without creating missing output", func(t *testing.T) {
		outputPath := newAronaOutputPath(t)

		err := executeGeneratorCommand(
			"--package", "arona",
			"--library", inputs.libraryPath,
			"--offset", emptyOffset,
			"--version", "1.0.0",
			"--output", outputPath,
		)
		if err != nil {
			t.Fatalf("generate with empty offset error = %v, want nil", err)
		}
		assertFileNotExist(t, outputPath)
	})

	t.Run("failed generation preserves existing output", func(t *testing.T) {
		outputPath := newAronaOutputPath(t)
		sentinel := []byte("// previous valid table\n")
		mustWriteFile(t, outputPath, sentinel, generatedFileMode)

		err := executeGeneratorCommand(
			"--package", "arona",
			"--library", invalidLib,
			"--offset", inputs.offsetPath,
			"--version", "1.0.0",
			"--output", outputPath,
		)
		if err == nil {
			t.Fatal("generate with invalid library error = nil, want error")
		}
		assertFileContent(t, outputPath, sentinel)
	})
}

func verifyTableProtocolDigest(source []byte, protocols []uint32) error {
	var (
		found string
		seen  bool
	)
	for line := range bytes.SplitSeq(source, []byte{'\n'}) {
		line = bytes.TrimSuffix(line, []byte{'\r'})
		if !bytes.HasPrefix(line, []byte("//")) {
			break
		}
		if digest, ok := bytes.CutPrefix(line, []byte(protocolDigestPrefix)); ok {
			if seen {
				return errors.New("duplicate tablegen-protocol-sha256 header")
			}
			seen = true
			found = string(digest)
		}
	}
	if !seen {
		return errors.New("missing tablegen-protocol-sha256 header")
	}
	want := fmt.Sprintf("%x", hashProtocols(protocols))
	if found != want {
		return fmt.Errorf("tablegen-protocol-sha256 = %q, want %q (%d protocols)", found, want, len(protocols))
	}
	return nil
}

func replaceProtocolDigestHeader(t *testing.T, source []byte, digest string) []byte {
	t.Helper()
	idx := bytes.Index(source, []byte(protocolDigestPrefix))
	if idx < 0 {
		t.Fatalf("source missing %q", protocolDigestPrefix)
	}
	lineEnd := bytes.IndexByte(source[idx:], '\n')
	if lineEnd < 0 {
		t.Fatalf("source missing newline after %q", protocolDigestPrefix)
	}
	replaced := make([]byte, 0, len(source))
	replaced = append(replaced, source[:idx+len(protocolDigestPrefix)]...)
	replaced = append(replaced, digest...)
	replaced = append(replaced, source[idx+lineEnd:]...)
	return replaced
}

func stripProtocolDigestHeader(source []byte) []byte {
	var stripped bytes.Buffer
	for line := range bytes.SplitSeq(source, []byte{'\n'}) {
		if bytes.HasPrefix(line, []byte(protocolDigestPrefix)) {
			continue
		}
		stripped.Write(line)
		stripped.WriteByte('\n')
	}
	return stripped.Bytes()
}

func duplicateProtocolDigestHeader(t *testing.T, source []byte) []byte {
	t.Helper()
	idx := bytes.Index(source, []byte(protocolDigestPrefix))
	if idx < 0 {
		t.Fatalf("source missing %q", protocolDigestPrefix)
	}
	lineEnd := bytes.IndexByte(source[idx:], '\n')
	digestLine := source[idx : idx+lineEnd+1]
	duplicated := make([]byte, 0, len(source)+len(digestLine))
	duplicated = append(duplicated, source[:idx]...)
	duplicated = append(duplicated, digestLine...)
	duplicated = append(duplicated, source[idx:]...)
	return duplicated
}

func firstUnusedProtocolID(protocols []uint32) uint32 {
	var candidate uint32
	for _, id := range protocols {
		if id > candidate {
			return candidate
		}
		if id == candidate {
			candidate++
		}
	}
	return candidate
}

func TestCommittedTablesMatchProtocolDigest(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatalf("repositoryRoot(): %v", err)
	}

	for _, pkg := range []string{"arona", "plana"} {
		t.Run(pkg, func(t *testing.T) {
			tablePath := filepath.Join(root, "pkg", "encoder", pkg, "table_gen.go")
			source := mustReadFile(t, tablePath)
			protocols := protocolIDs(pkg)
			if len(protocols) == 0 {
				t.Fatalf("protocolIDs(%q) returned empty set", pkg)
			}
			if checkErr := verifyTableProtocolDigest(source, protocols); checkErr != nil {
				t.Fatalf("committed %s table failed protocol digest check: %v", pkg, checkErr)
			}
		})
	}

	aronaTablePath := filepath.Join(root, "pkg", "encoder", "arona", "table_gen.go")
	aronaSource := mustReadFile(t, aronaTablePath)
	aronaHeader := aronaSource[:min(len(aronaSource), 1024)]
	aronaProtocols := protocolIDs("arona")

	t.Run("rejects stale protocol digest header", func(t *testing.T) {
		staleDigest := fmt.Sprintf("%x", hashProtocols(aronaProtocols[:len(aronaProtocols)-1]))
		staleHeader := replaceProtocolDigestHeader(t, aronaHeader, staleDigest)
		if checkErr := verifyTableProtocolDigest(staleHeader, aronaProtocols); checkErr == nil {
			t.Error("verifyTableProtocolDigest(stale header) = nil, want mismatch error")
		}
	})

	t.Run("rejects extra distinct protocol ID", func(t *testing.T) {
		extraID := firstUnusedProtocolID(aronaProtocols)
		extended := append(slices.Clone(aronaProtocols), extraID)
		slices.Sort(extended)
		extended = slices.Compact(extended)
		if len(extended) != len(aronaProtocols)+1 {
			t.Fatalf("extended protocol set len = %d, want %d", len(extended), len(aronaProtocols)+1)
		}
		if checkErr := verifyTableProtocolDigest(aronaHeader, extended); checkErr == nil {
			t.Errorf("verifyTableProtocolDigest(extra protocol ID %d) = nil, want mismatch error", extraID)
		}
	})

	t.Run("rejects missing protocol ID", func(t *testing.T) {
		shortened := slices.Clone(aronaProtocols[:len(aronaProtocols)-1])
		if checkErr := verifyTableProtocolDigest(aronaHeader, shortened); checkErr == nil {
			t.Error("verifyTableProtocolDigest(missing protocol ID) = nil, want mismatch error")
		}
	})

	t.Run("rejects missing digest header", func(t *testing.T) {
		if checkErr := verifyTableProtocolDigest(stripProtocolDigestHeader(aronaHeader), aronaProtocols); checkErr == nil {
			t.Error("verifyTableProtocolDigest(missing header) = nil, want error")
		}
	})

	t.Run("rejects duplicate digest header", func(t *testing.T) {
		if checkErr := verifyTableProtocolDigest(duplicateProtocolDigestHeader(t, aronaHeader), aronaProtocols); checkErr == nil {
			t.Error("verifyTableProtocolDigest(duplicate header) = nil, want error")
		}
	})
}
