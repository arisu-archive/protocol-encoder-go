package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const protocolDigestPrefix = "// tablegen-protocol-sha256: "

func tamperCellAndRecomputeBodyDigest(t *testing.T, source []byte) []byte {
	t.Helper()
	separator := []byte("\n\n")
	splitIdx := bytes.Index(source, separator)
	if splitIdx < 0 {
		t.Fatalf("generated source missing header/body separator")
	}
	header := source[:splitIdx]
	body := slices.Clone(source[splitIdx+len(separator):])

	marker := []byte("0x")
	cellIdx := bytes.Index(body, marker)
	if cellIdx < 0 || cellIdx+10 > len(body) {
		t.Fatalf("generated body missing hex table cell")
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
		t.Fatalf("generated header truncated body digest")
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
	libraryPath, offsetPath := writeFixtureInputs(t, workDir)
	outputDir := filepath.Join(workDir, "arona")
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		t.Fatalf("mkdir output dir: %v", err)
	}
	outputPath := filepath.Join(outputDir, "table_gen.go")

	baseArgs := []string{
		"--package", "arona",
		"--library", libraryPath,
		"--offset", offsetPath,
		"--version", "1.0.0",
		"--output", outputPath,
	}

	if err := executeFixtureGeneratorCommand(baseArgs...); err != nil {
		t.Fatalf("initial generate error = %v, want nil", err)
	}
	validInfo, err := os.Stat(outputPath)
	if err != nil {
		t.Fatalf("stat generated output: %v", err)
	}
	validBytes, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read generated output: %v", err)
	}

	// Control: --check succeeds on the valid generated output without rewriting or modifying it.
	if err := executeFixtureGeneratorCommand(append(slices.Clone(baseArgs), "--check")...); err != nil {
		t.Fatalf("--check on valid output error = %v, want nil", err)
	}
	afterValidInfo, err := os.Stat(outputPath)
	if err != nil {
		t.Fatalf("stat output after valid --check: %v", err)
	}
	if !os.SameFile(validInfo, afterValidInfo) {
		t.Fatalf("--check replaced valid output file")
	}
	afterValidCheck, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read output after valid --check: %v", err)
	}
	if !bytes.Equal(afterValidCheck, validBytes) {
		t.Fatalf("--check modified valid output")
	}

	// Tamper one table cell and update tablegen-body-sha256 so cache validation still passes.
	tamperedBytes := tamperCellAndRecomputeBodyDigest(t, validBytes)
	if bytes.Equal(tamperedBytes, validBytes) {
		t.Fatalf("tampered copy unexpectedly identical to valid output")
	}
	if err := os.WriteFile(outputPath, tamperedBytes, generatedFileMode); err != nil {
		t.Fatalf("write tampered output: %v", err)
	}
	tamperedInfo, err := os.Stat(outputPath)
	if err != nil {
		t.Fatalf("stat tampered output: %v", err)
	}

	// Normal generation must still take the cache hit and leave the tampered copy untouched.
	if err := executeFixtureGeneratorCommand(baseArgs...); err != nil {
		t.Fatalf("normal generate on cache-valid tampered copy error = %v, want nil", err)
	}
	afterCacheHitInfo, err := os.Stat(outputPath)
	if err != nil {
		t.Fatalf("stat output after normal generate cache hit: %v", err)
	}
	if !os.SameFile(tamperedInfo, afterCacheHitInfo) {
		t.Fatalf("normal generate replaced cache-valid output file")
	}
	afterCacheHit, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read output after normal generate cache hit: %v", err)
	}
	if !bytes.Equal(afterCacheHit, tamperedBytes) {
		t.Fatalf("normal generate overwrote cache-valid file instead of hitting cache")
	}

	// --check must recompute from the library, reject the stale tampered copy, and leave it untouched.
	err = executeFixtureGeneratorCommand(append(slices.Clone(baseArgs), "--check")...)
	if !errors.Is(err, errOutputStale) {
		t.Fatalf("--check on tampered copy with updated body digest error = %v, want %v", err, errOutputStale)
	}
	afterRejectedInfo, err := os.Stat(outputPath)
	if err != nil {
		t.Fatalf("stat output after rejected --check: %v", err)
	}
	if !os.SameFile(tamperedInfo, afterRejectedInfo) {
		t.Fatalf("--check replaced tampered output file on rejection")
	}
	afterRejectedCheck, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read output after rejected --check: %v", err)
	}
	if !bytes.Equal(afterRejectedCheck, tamperedBytes) {
		t.Fatalf("--check modified tampered output on rejection")
	}
}

func TestCheckFailureCasesAndNonWriting(t *testing.T) {
	workDir := t.TempDir()
	validLib, validOffset := writeFixtureInputs(t, workDir)

	emptyOffset := filepath.Join(workDir, "empty-offset.txt")
	if err := os.WriteFile(emptyOffset, []byte("  \n\t "), 0o600); err != nil {
		t.Fatalf("write empty offset: %v", err)
	}
	invalidOffset := filepath.Join(workDir, "invalid-offset.txt")
	if err := os.WriteFile(invalidOffset, []byte("not-a-hex-number\n"), 0o600); err != nil {
		t.Fatalf("write invalid offset: %v", err)
	}
	outOfRangeOffset := filepath.Join(workDir, "ro-offset.txt")
	if err := os.WriteFile(outOfRangeOffset, []byte("0x40\n"), 0o600); err != nil {
		t.Fatalf("write out-of-range offset: %v", err)
	}
	invalidLib := filepath.Join(workDir, "corrupt.so")
	if err := os.WriteFile(invalidLib, []byte("not an elf binary"), 0o600); err != nil {
		t.Fatalf("write corrupt library: %v", err)
	}

	t.Run("missing output file", func(t *testing.T) {
		outputDir := filepath.Join(t.TempDir(), "arona")
		if err := os.MkdirAll(outputDir, 0o755); err != nil {
			t.Fatalf("mkdir output dir: %v", err)
		}
		outputPath := filepath.Join(outputDir, "table_gen.go")
		err := executeGeneratorCommand(
			"--package", "arona",
			"--library", validLib,
			"--offset", validOffset,
			"--version", "1.0.0",
			"--output", outputPath,
			"--check",
		)
		if err == nil {
			t.Fatalf("--check with missing output file error = nil, want error")
		}
		if _, statErr := os.Stat(outputPath); !os.IsNotExist(statErr) {
			t.Fatalf("--check created missing output file (stat err = %v)", statErr)
		}
	})

	existingDir := filepath.Join(t.TempDir(), "arona")
	if err := os.MkdirAll(existingDir, 0o755); err != nil {
		t.Fatalf("mkdir existing dir: %v", err)
	}
	existingOutput := filepath.Join(existingDir, "table_gen.go")
	sentinel := []byte("// existing table sentinel\n")
	if err := os.WriteFile(existingOutput, sentinel, generatedFileMode); err != nil {
		t.Fatalf("write sentinel output: %v", err)
	}

	tests := []struct {
		name        string
		libraryPath string
		offsetPath  string
	}{
		{name: "empty offset file", libraryPath: validLib, offsetPath: emptyOffset},
		{name: "missing offset file", libraryPath: validLib, offsetPath: filepath.Join(workDir, "missing-offset.txt")},
		{name: "invalid offset value", libraryPath: validLib, offsetPath: invalidOffset},
		{name: "missing library file", libraryPath: filepath.Join(workDir, "missing.so"), offsetPath: validOffset},
		{name: "invalid library file", libraryPath: invalidLib, offsetPath: validOffset},
		{name: "dispatcher outside executable segment", libraryPath: validLib, offsetPath: outOfRangeOffset},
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
			got, readErr := os.ReadFile(existingOutput)
			if readErr != nil {
				t.Fatalf("read existing output: %v", readErr)
			}
			if !bytes.Equal(got, sentinel) {
				t.Errorf("--check (%s) altered existing output", tt.name)
			}
		})
	}
}

func TestGenerateEmptyOffsetSkipsAndErrorsPreserveExistingOutput(t *testing.T) {
	workDir := t.TempDir()
	validLib, validOffset := writeFixtureInputs(t, workDir)

	emptyOffset := filepath.Join(workDir, "empty-offset.txt")
	if err := os.WriteFile(emptyOffset, []byte(" \t\r\n "), 0o600); err != nil {
		t.Fatalf("write empty offset: %v", err)
	}
	invalidLib := filepath.Join(workDir, "corrupt.so")
	if err := os.WriteFile(invalidLib, []byte("not an elf binary"), 0o600); err != nil {
		t.Fatalf("write corrupt library: %v", err)
	}

	t.Run("empty offset skips and preserves existing output", func(t *testing.T) {
		outputDir := filepath.Join(t.TempDir(), "arona")
		if err := os.MkdirAll(outputDir, 0o755); err != nil {
			t.Fatalf("mkdir output dir: %v", err)
		}
		outputPath := filepath.Join(outputDir, "table_gen.go")
		sentinel := []byte("// keep existing table\n")
		if err := os.WriteFile(outputPath, sentinel, generatedFileMode); err != nil {
			t.Fatalf("write sentinel: %v", err)
		}

		err := executeGeneratorCommand(
			"--package", "arona",
			"--library", validLib,
			"--offset", emptyOffset,
			"--version", "1.0.0",
			"--output", outputPath,
		)
		if err != nil {
			t.Fatalf("generate with empty offset error = %v, want nil", err)
		}
		got, readErr := os.ReadFile(outputPath)
		if readErr != nil {
			t.Fatalf("read output: %v", readErr)
		}
		if !bytes.Equal(got, sentinel) {
			t.Errorf("generate with empty offset altered existing output")
		}
	})

	t.Run("empty offset skips without creating missing output", func(t *testing.T) {
		outputDir := filepath.Join(t.TempDir(), "arona")
		if err := os.MkdirAll(outputDir, 0o755); err != nil {
			t.Fatalf("mkdir output dir: %v", err)
		}
		outputPath := filepath.Join(outputDir, "table_gen.go")

		err := executeGeneratorCommand(
			"--package", "arona",
			"--library", validLib,
			"--offset", emptyOffset,
			"--version", "1.0.0",
			"--output", outputPath,
		)
		if err != nil {
			t.Fatalf("generate with empty offset error = %v, want nil", err)
		}
		if _, statErr := os.Stat(outputPath); !os.IsNotExist(statErr) {
			t.Errorf("generate with empty offset created file (stat err = %v)", statErr)
		}
	})

	t.Run("failed generation preserves existing output", func(t *testing.T) {
		outputDir := filepath.Join(t.TempDir(), "arona")
		if err := os.MkdirAll(outputDir, 0o755); err != nil {
			t.Fatalf("mkdir output dir: %v", err)
		}
		outputPath := filepath.Join(outputDir, "table_gen.go")
		sentinel := []byte("// previous valid table\n")
		if err := os.WriteFile(outputPath, sentinel, generatedFileMode); err != nil {
			t.Fatalf("write sentinel: %v", err)
		}

		err := executeGeneratorCommand(
			"--package", "arona",
			"--library", invalidLib,
			"--offset", validOffset,
			"--version", "1.0.0",
			"--output", outputPath,
		)
		if err == nil {
			t.Fatalf("generate with invalid library error = nil, want error")
		}
		got, readErr := os.ReadFile(outputPath)
		if readErr != nil {
			t.Fatalf("read output: %v", readErr)
		}
		if !bytes.Equal(got, sentinel) {
			t.Errorf("failed generate altered existing output")
		}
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
			source, err := os.ReadFile(tablePath)
			if err != nil {
				t.Fatalf("read committed table %q: %v", tablePath, err)
			}
			protocols := protocolIDs(pkg)
			if len(protocols) == 0 {
				t.Fatalf("protocolIDs(%q) returned empty set", pkg)
			}
			if err := verifyTableProtocolDigest(source, protocols); err != nil {
				t.Fatalf("committed %s table failed protocol digest check: %v", pkg, err)
			}
		})
	}

	aronaTablePath := filepath.Join(root, "pkg", "encoder", "arona", "table_gen.go")
	aronaSource, err := os.ReadFile(aronaTablePath)
	if err != nil {
		t.Fatalf("read committed table %q: %v", aronaTablePath, err)
	}
	aronaHeader := aronaSource[:min(len(aronaSource), 1024)]
	aronaProtocols := protocolIDs("arona")

	t.Run("rejects stale protocol digest header", func(t *testing.T) {
		staleDigest := fmt.Sprintf("%x", hashProtocols(aronaProtocols[:len(aronaProtocols)-1]))
		staleHeader := replaceProtocolDigestHeader(t, aronaHeader, staleDigest)
		if err := verifyTableProtocolDigest(staleHeader, aronaProtocols); err == nil {
			t.Errorf("verifyTableProtocolDigest(stale header) = nil, want mismatch error")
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
		if err := verifyTableProtocolDigest(aronaHeader, extended); err == nil {
			t.Errorf("verifyTableProtocolDigest(extra protocol ID %d) = nil, want mismatch error", extraID)
		}
	})

	t.Run("rejects missing protocol ID", func(t *testing.T) {
		shortened := slices.Clone(aronaProtocols[:len(aronaProtocols)-1])
		if err := verifyTableProtocolDigest(aronaHeader, shortened); err == nil {
			t.Errorf("verifyTableProtocolDigest(missing protocol ID) = nil, want mismatch error")
		}
	})

	t.Run("rejects missing digest header", func(t *testing.T) {
		var stripped bytes.Buffer
		for line := range bytes.SplitSeq(aronaHeader, []byte{'\n'}) {
			if bytes.HasPrefix(line, []byte(protocolDigestPrefix)) {
				continue
			}
			stripped.Write(line)
			stripped.WriteByte('\n')
		}
		if err := verifyTableProtocolDigest(stripped.Bytes(), aronaProtocols); err == nil {
			t.Errorf("verifyTableProtocolDigest(missing header) = nil, want error")
		}
	})

	t.Run("rejects duplicate digest header", func(t *testing.T) {
		idx := bytes.Index(aronaHeader, []byte(protocolDigestPrefix))
		if idx < 0 {
			t.Fatalf("source missing %q", protocolDigestPrefix)
		}
		lineEnd := bytes.IndexByte(aronaHeader[idx:], '\n')
		digestLine := aronaHeader[idx : idx+lineEnd+1]
		duplicated := make([]byte, 0, len(aronaHeader)+len(digestLine))
		duplicated = append(duplicated, aronaHeader[:idx]...)
		duplicated = append(duplicated, digestLine...)
		duplicated = append(duplicated, aronaHeader[idx:]...)
		if err := verifyTableProtocolDigest(duplicated, aronaProtocols); err == nil {
			t.Errorf("verifyTableProtocolDigest(duplicate header) = nil, want error")
		}
	})
}
