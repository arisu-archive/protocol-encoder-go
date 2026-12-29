package main

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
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

func writeFixtureInputs(t *testing.T, dir string) (libraryPath, offsetPath string) {
	t.Helper()
	libraryPath = filepath.Join(dir, "libil2cpp.so")
	if err := os.WriteFile(libraryPath, buildShiftedELF(t), 0o600); err != nil {
		t.Fatalf("write fixture library: %v", err)
	}
	offsetPath = filepath.Join(dir, "offset.txt")
	if err := os.WriteFile(offsetPath, []byte(fmt.Sprintf("%#x\n", fixtureDispatcher)), 0o600); err != nil {
		t.Fatalf("write fixture offset: %v", err)
	}
	return libraryPath, offsetPath
}

func TestCommandDefaultOutputUsesPkgEncoderDirectory(t *testing.T) {
	repoRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(repoRoot, "go.mod"), []byte("module example.com/test\n"), 0o600); err != nil {
		t.Fatalf("write root go.mod: %v", err)
	}
	toolsDir := filepath.Join(repoRoot, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatalf("mkdir tools: %v", err)
	}
	if err := os.WriteFile(filepath.Join(toolsDir, "go.mod"), []byte("module example.com/test/tools\n"), 0o600); err != nil {
		t.Fatalf("write tools/go.mod: %v", err)
	}
	for _, pkg := range []string{"arona", "plana"} {
		if err := os.MkdirAll(filepath.Join(repoRoot, "pkg", "encoder", pkg), 0o755); err != nil {
			t.Fatalf("mkdir pkg/encoder/%s: %v", pkg, err)
		}
	}

	libraryPath, offsetPath := writeFixtureInputs(t, t.TempDir())
	t.Chdir(toolsDir)

	for _, pkg := range []string{"arona", "plana"} {
		t.Run(pkg, func(t *testing.T) {
			args := []string{
				"--package", pkg,
				"--library", libraryPath,
				"--offset", offsetPath,
				"--version", "1.0.0",
			}
			if err := executeFixtureGeneratorCommand(args...); err != nil {
				t.Fatalf("generate without --output error = %v, want nil", err)
			}

			wantOutput := filepath.Join(repoRoot, "pkg", "encoder", pkg, "table_gen.go")
			data, err := os.ReadFile(wantOutput)
			if err != nil {
				t.Fatalf("read default output %q: %v", wantOutput, err)
			}
			if !bytes.Contains(data, []byte("// tablegen-package: "+pkg+"\n")) {
				t.Errorf("default output missing package header for %s", pkg)
			}

			wrongOutput := filepath.Join(repoRoot, pkg, "table_gen.go")
			if _, err := os.Stat(wrongOutput); !os.IsNotExist(err) {
				t.Errorf("unexpected output at legacy path %q (stat err = %v)", wrongOutput, err)
			}

			if err := executeFixtureGeneratorCommand(append(args, "--check")...); err != nil {
				t.Fatalf("check without --output error = %v, want nil", err)
			}
		})
	}
}

func TestCommandInfersPackageFromOutputPath(t *testing.T) {
	workDir := t.TempDir()
	libraryPath, offsetPath := writeFixtureInputs(t, workDir)
	outputDir := filepath.Join(workDir, "custom", "plana")
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		t.Fatalf("mkdir output dir: %v", err)
	}
	outputPath := filepath.Join(outputDir, "table_gen.go")

	args := []string{
		"--library", libraryPath,
		"--offset", offsetPath,
		"--version", "1.0.0",
		"--output", outputPath,
	}
	if err := executeFixtureGeneratorCommand(args...); err != nil {
		t.Fatalf("generate with inferred package error = %v, want nil", err)
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read generated output: %v", err)
	}
	if !bytes.Contains(data, []byte("// tablegen-package: plana\n")) || !bytes.Contains(data, []byte("\npackage plana\n")) {
		t.Errorf("generated output did not target inferred package plana")
	}
	if err := executeFixtureGeneratorCommand(append(args, "--check")...); err != nil {
		t.Fatalf("check with inferred package error = %v, want nil", err)
	}
}

func TestCommandRejectsInvalidFlags(t *testing.T) {
	workDir := t.TempDir()
	libraryPath, offsetPath := writeFixtureInputs(t, workDir)
	for _, dir := range []string{"arona", filepath.Join("custom", "plana"), "other"} {
		if err := os.MkdirAll(filepath.Join(workDir, dir), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	aronaOut := filepath.Join(workDir, "arona", "table_gen.go")
	planaOut := filepath.Join(workDir, "custom", "plana", "table_gen.go")
	otherOut := filepath.Join(workDir, "other", "table_gen.go")

	// Control: writing to the same custom/plana/table_gen.go succeeds with explicit --package plana or directory inference.
	if err := executeFixtureGeneratorCommand(
		"--package", "plana",
		"--library", libraryPath,
		"--offset", offsetPath,
		"--version", "1.0.0",
		"--output", planaOut,
	); err != nil {
		t.Fatalf("control generate with matching --package plana error = %v, want nil", err)
	}
	if err := executeFixtureGeneratorCommand(
		"--library", libraryPath,
		"--offset", offsetPath,
		"--version", "1.0.0",
		"--output", planaOut,
		"--check",
	); err != nil {
		t.Fatalf("control check with inferred plana package error = %v, want nil", err)
	}
	planaInfo, err := os.Stat(planaOut)
	if err != nil {
		t.Fatalf("stat control plana output: %v", err)
	}
	planaBytes, err := os.ReadFile(planaOut)
	if err != nil {
		t.Fatalf("read control plana output: %v", err)
	}

	tests := []struct {
		name string
		args []string
	}{
		{
			name: "missing package and output",
			args: []string{"--library", libraryPath, "--offset", offsetPath, "--version", "1.0.0"},
		},
		{
			name: "conflicting package and output directory",
			args: []string{"--package", "arona", "--library", libraryPath, "--offset", offsetPath, "--version", "1.0.0", "--output", planaOut},
		},
		{
			name: "unsupported package flag",
			args: []string{"--package", "unknown", "--library", libraryPath, "--offset", offsetPath, "--version", "1.0.0"},
		},
		{
			name: "unsupported package inferred from output",
			args: []string{"--library", libraryPath, "--offset", offsetPath, "--version", "1.0.0", "--output", otherOut},
		},
		{
			name: "missing library",
			args: []string{"--package", "arona", "--offset", offsetPath, "--version", "1.0.0", "--output", aronaOut},
		},
		{
			name: "missing offset",
			args: []string{"--package", "arona", "--library", libraryPath, "--version", "1.0.0", "--output", aronaOut},
		},
		{
			name: "blank version",
			args: []string{"--package", "arona", "--library", libraryPath, "--offset", offsetPath, "--version", "   ", "--output", aronaOut},
		},
		{
			name: "newline in version",
			args: []string{"--package", "arona", "--library", libraryPath, "--offset", offsetPath, "--version", "1.0.0\n2.0.0", "--output", aronaOut},
		},
		{
			name: "unexpected positional argument",
			args: []string{"--package", "arona", "--library", libraryPath, "--offset", offsetPath, "--version", "1.0.0", "--output", aronaOut, "extra"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := executeFixtureGeneratorCommand(tt.args...); err == nil {
				t.Errorf("command(%v) error = nil, want error", tt.args)
			}
			afterPlanaInfo, statErr := os.Stat(planaOut)
			if statErr != nil {
				t.Fatalf("stat plana output: %v", statErr)
			}
			if !os.SameFile(planaInfo, afterPlanaInfo) {
				t.Errorf("invalid command %q replaced existing plana output", tt.name)
			}
			afterPlanaBytes, readErr := os.ReadFile(planaOut)
			if readErr != nil {
				t.Fatalf("read plana output: %v", readErr)
			}
			if !bytes.Equal(afterPlanaBytes, planaBytes) {
				t.Errorf("invalid command %q modified existing plana output", tt.name)
			}
			for _, unused := range []string{aronaOut, otherOut} {
				if _, err := os.Stat(unused); !os.IsNotExist(err) {
					t.Errorf("invalid command %q created %q (stat err = %v)", tt.name, unused, err)
				}
			}
		})
	}
}
