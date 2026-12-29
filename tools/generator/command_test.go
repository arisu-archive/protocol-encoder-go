package main

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func fixtureProtocols(string) []uint32 {
	return []uint32{1, 7, math.MaxUint32}
}

func executeGeneratorCommand(args ...string) error {
	cmd := newCommand()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	return cmd.Execute()
}

func executeFixtureGeneratorCommand(args ...string) error {
	cmd := newCommandWithProtocols(fixtureProtocols)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	return cmd.Execute()
}

func mustMkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %q: %v", path, err)
	}
}

func mustWriteFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %q: %v", path, err)
	}
	return data
}

func mustStat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %q: %v", path, err)
	}
	return info
}

func assertFileUnchanged(t *testing.T, path string, wantInfo os.FileInfo, wantBytes []byte) {
	t.Helper()
	gotInfo := mustStat(t, path)
	if !os.SameFile(wantInfo, gotInfo) {
		t.Fatalf("file %q was replaced", path)
	}
	if !bytes.Equal(mustReadFile(t, path), wantBytes) {
		t.Fatalf("file %q was modified", path)
	}
}

func assertFileNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("unexpected file %q (stat err = %v)", path, err)
	}
}

type fixtureInputs struct {
	libraryPath string
	offsetPath  string
}

func writeFixtureInputs(t *testing.T, dir string) fixtureInputs {
	t.Helper()
	libraryPath := filepath.Join(dir, "libil2cpp.so")
	mustWriteFile(t, libraryPath, buildShiftedELF(t), 0o600)
	offsetPath := filepath.Join(dir, "offset.txt")
	mustWriteFile(t, offsetPath, []byte(fmt.Sprintf("%#x\n", fixtureDispatcher)), 0o600)
	return fixtureInputs{libraryPath: libraryPath, offsetPath: offsetPath}
}

func TestCommandDefaultOutputUsesPkgEncoderDirectory(t *testing.T) {
	repoRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(repoRoot, "go.mod"), []byte("module example.com/test\n"), 0o600)
	toolsDir := filepath.Join(repoRoot, "tools")
	mustMkdirAll(t, toolsDir)
	mustWriteFile(t, filepath.Join(toolsDir, "go.mod"), []byte("module example.com/test/tools\n"), 0o600)
	for _, pkg := range []string{"arona", "plana"} {
		mustMkdirAll(t, filepath.Join(repoRoot, "pkg", "encoder", pkg))
	}

	inputs := writeFixtureInputs(t, t.TempDir())
	t.Chdir(toolsDir)

	for _, pkg := range []string{"arona", "plana"} {
		t.Run(pkg, func(t *testing.T) {
			args := []string{
				"--package", pkg,
				"--library", inputs.libraryPath,
				"--offset", inputs.offsetPath,
				"--version", "1.0.0",
			}
			if err := executeFixtureGeneratorCommand(args...); err != nil {
				t.Fatalf("generate without --output error = %v, want nil", err)
			}

			wantOutput := filepath.Join(repoRoot, "pkg", "encoder", pkg, "table_gen.go")
			data := mustReadFile(t, wantOutput)
			if !bytes.Contains(data, []byte("// tablegen-package: "+pkg+"\n")) {
				t.Errorf("default output missing package header for %s", pkg)
			}

			assertFileNotExist(t, filepath.Join(repoRoot, pkg, "table_gen.go"))

			if err := executeFixtureGeneratorCommand(slices.Concat(args, []string{"--check"})...); err != nil {
				t.Fatalf("check without --output error = %v, want nil", err)
			}
		})
	}
}

func TestCommandInfersPackageFromOutputPath(t *testing.T) {
	workDir := t.TempDir()
	inputs := writeFixtureInputs(t, workDir)
	outputDir := filepath.Join(workDir, "custom", "plana")
	mustMkdirAll(t, outputDir)
	outputPath := filepath.Join(outputDir, "table_gen.go")

	args := []string{
		"--library", inputs.libraryPath,
		"--offset", inputs.offsetPath,
		"--version", "1.0.0",
		"--output", outputPath,
	}
	if err := executeFixtureGeneratorCommand(args...); err != nil {
		t.Fatalf("generate with inferred package error = %v, want nil", err)
	}
	data := mustReadFile(t, outputPath)
	if !bytes.Contains(data, []byte("// tablegen-package: plana\n")) || !bytes.Contains(data, []byte("\npackage plana\n")) {
		t.Error("generated output did not target inferred package plana")
	}
	if err := executeFixtureGeneratorCommand(slices.Concat(args, []string{"--check"})...); err != nil {
		t.Fatalf("check with inferred package error = %v, want nil", err)
	}
}

func TestCommandRejectsInvalidFlags(t *testing.T) {
	workDir := t.TempDir()
	inputs := writeFixtureInputs(t, workDir)
	for _, dir := range []string{"arona", filepath.Join("custom", "plana"), "other"} {
		mustMkdirAll(t, filepath.Join(workDir, dir))
	}
	aronaOut := filepath.Join(workDir, "arona", "table_gen.go")
	planaOut := filepath.Join(workDir, "custom", "plana", "table_gen.go")
	otherOut := filepath.Join(workDir, "other", "table_gen.go")

	// Control: writing to the same custom/plana/table_gen.go succeeds with explicit --package plana or directory inference.
	err := executeFixtureGeneratorCommand("--package", "plana", "--library", inputs.libraryPath, "--offset", inputs.offsetPath, "--version", "1.0.0", "--output", planaOut)
	if err != nil {
		t.Fatalf("control generate with matching --package plana error = %v, want nil", err)
	}
	err = executeFixtureGeneratorCommand("--library", inputs.libraryPath, "--offset", inputs.offsetPath, "--version", "1.0.0", "--output", planaOut, "--check")
	if err != nil {
		t.Fatalf("control check with inferred plana package error = %v, want nil", err)
	}
	planaInfo := mustStat(t, planaOut)
	planaBytes := mustReadFile(t, planaOut)

	tests := []struct {
		name string
		args []string
	}{
		{name: "missing package and output", args: []string{"--library", inputs.libraryPath, "--offset", inputs.offsetPath, "--version", "1.0.0"}},
		{name: "conflicting package and output directory", args: []string{"--package", "arona", "--library", inputs.libraryPath, "--offset", inputs.offsetPath, "--version", "1.0.0", "--output", planaOut}},
		{name: "unsupported package flag", args: []string{"--package", "unknown", "--library", inputs.libraryPath, "--offset", inputs.offsetPath, "--version", "1.0.0"}},
		{name: "unsupported package inferred from output", args: []string{"--library", inputs.libraryPath, "--offset", inputs.offsetPath, "--version", "1.0.0", "--output", otherOut}},
		{name: "missing library", args: []string{"--package", "arona", "--offset", inputs.offsetPath, "--version", "1.0.0", "--output", aronaOut}},
		{name: "missing offset", args: []string{"--package", "arona", "--library", inputs.libraryPath, "--version", "1.0.0", "--output", aronaOut}},
		{name: "blank version", args: []string{"--package", "arona", "--library", inputs.libraryPath, "--offset", inputs.offsetPath, "--version", "   ", "--output", aronaOut}},
		{name: "newline in version", args: []string{"--package", "arona", "--library", inputs.libraryPath, "--offset", inputs.offsetPath, "--version", "1.0.0\n2.0.0", "--output", aronaOut}},
		{name: "unexpected positional argument", args: []string{"--package", "arona", "--library", inputs.libraryPath, "--offset", inputs.offsetPath, "--version", "1.0.0", "--output", aronaOut, "extra"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if cmdErr := executeFixtureGeneratorCommand(tt.args...); cmdErr == nil {
				t.Errorf("command(%v) error = nil, want error", tt.args)
			}
			assertFileUnchanged(t, planaOut, planaInfo, planaBytes)
			for _, unused := range []string{aronaOut, otherOut} {
				assertFileNotExist(t, unused)
			}
		})
	}
}
