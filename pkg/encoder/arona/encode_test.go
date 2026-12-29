package arona_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/arisu-archive/arona-protos/protos"

	"github.com/arisu-archive/protocol-encoder-go/v2/pkg/encoder/arona"
)

type tableDigestFixture struct {
	source     []byte
	header     []byte
	digestLine string
	values     []protos.Protocol
}

const protocolDigestHeaderPrefix = "// tablegen-protocol-sha256:"

var (
	errMissingProtocolDigest   = errors.New("missing tablegen-protocol-sha256 header")
	errDuplicateProtocolDigest = errors.New("duplicate tablegen-protocol-sha256 header")
	errProtocolDigestMismatch  = errors.New("tablegen-protocol-sha256 mismatch")
)

func TestEncodeReturnsUnknownProtocol(t *testing.T) {
	t.Parallel()

	for _, protocol := range []protos.Protocol{-1, math.MaxInt32} {
		if got, want := arona.Encode(protocol, math.MaxUint32), uint32(protocol); got != want {
			t.Errorf("Encode(%d, %d) = %d, want %d", protocol, uint32(math.MaxUint32), got, want)
		}
	}
}

func TestGeneratedTableMatchesProtocolDigest(t *testing.T) {
	t.Parallel()

	source, err := os.ReadFile("table_gen.go")
	if err != nil {
		t.Fatalf("read table_gen.go: %v", err)
	}
	if err := verifyTableProtocolDigest(source, protos.ProtocolValues()); err != nil {
		t.Fatalf("verifyTableProtocolDigest(table_gen.go) = %v, want nil", err)
	}
}

func TestVerifyTableProtocolDigest(t *testing.T) {
	t.Parallel()

	fixture := loadTableDigestFixture(t)

	t.Run("same protocol set reordered with duplicates", func(t *testing.T) {
		t.Parallel()
		assertReorderedProtocolDigest(t, fixture)
	})

	t.Run("negative values sort as uint32 and deduplicate", func(t *testing.T) {
		t.Parallel()
		assertNegativeProtocolDigest(t)
	})

	t.Run("changed protocol set", func(t *testing.T) {
		t.Parallel()
		assertChangedProtocolDigest(t, fixture)
	})

	t.Run("missing or mismatched header digest", func(t *testing.T) {
		t.Parallel()
		assertInvalidHeaderProtocolDigest(t, fixture)
	})
}

func loadTableDigestFixture(t *testing.T) tableDigestFixture {
	t.Helper()

	source, err := os.ReadFile("table_gen.go")
	if err != nil {
		t.Fatalf("read table_gen.go: %v", err)
	}
	values := protos.ProtocolValues()
	if len(values) == 0 {
		t.Fatal("protos.ProtocolValues() returned empty slice")
	}

	rawHeader, _, found := bytes.Cut(source, []byte("\n\n"))
	if !found {
		t.Fatal("table_gen.go lacks header separator")
	}
	header := append(slices.Clone(rawHeader), "\n\npackage arona\n"...)
	currentDigest, err := parseProtocolDigest(header)
	if err != nil {
		t.Fatalf("parseProtocolDigest(table_gen.go) = %v", err)
	}
	digestLine := protocolDigestHeaderPrefix + " " + currentDigest
	if !bytes.Contains(header, []byte(digestLine+"\n")) {
		t.Fatalf("table_gen.go header missing %q", digestLine)
	}

	return tableDigestFixture{
		source:     source,
		header:     header,
		digestLine: digestLine,
		values:     values,
	}
}

func assertReorderedProtocolDigest(t *testing.T, fixture tableDigestFixture) {
	t.Helper()

	reordered := slices.Clone(fixture.values)
	slices.Reverse(reordered)
	reordered = append(reordered, fixture.values[0])
	snapshot := slices.Clone(reordered)

	if err := verifyTableProtocolDigest(fixture.source, reordered); err != nil {
		t.Fatalf("verifyTableProtocolDigest() = %v, want nil", err)
	}
	if !slices.Equal(reordered, snapshot) {
		t.Fatal("verifyTableProtocolDigest() mutated input protocol slice")
	}
}

func assertNegativeProtocolDigest(t *testing.T) {
	t.Helper()

	wantHash := sha256.Sum256([]byte{
		3, 0, 0, 0,
		1, 0, 0, 0,
		2, 0, 0, 0,
		0xff, 0xff, 0xff, 0xff,
	})
	synthetic := fmt.Appendf(nil, "%s %x\n\npackage arona\n", protocolDigestHeaderPrefix, wantHash)
	if err := verifyTableProtocolDigest(synthetic, []protos.Protocol{-1, 2, -1, 1}); err != nil {
		t.Fatalf("verifyTableProtocolDigest(negative/unsorted/dup) = %v, want nil", err)
	}
	if err := verifyTableProtocolDigest(synthetic, []protos.Protocol{1, 2}); !errors.Is(err, errProtocolDigestMismatch) {
		t.Fatalf("verifyTableProtocolDigest(subset) = %v, want %v", err, errProtocolDigestMismatch)
	}
}

func assertChangedProtocolDigest(t *testing.T, fixture tableDigestFixture) {
	t.Helper()

	var extra protos.Protocol
	for slices.Contains(fixture.values, extra) {
		extra++
	}
	extended := append(slices.Clone(fixture.values), extra)
	if err := verifyTableProtocolDigest(fixture.source, extended); !errors.Is(err, errProtocolDigestMismatch) {
		t.Fatalf("verifyTableProtocolDigest(added %d) = %v, want %v", extra, err, errProtocolDigestMismatch)
	}

	dropped := fixture.values[0]
	reduced := slices.DeleteFunc(slices.Clone(fixture.values), func(p protos.Protocol) bool {
		return p == dropped
	})
	if err := verifyTableProtocolDigest(fixture.source, reduced); !errors.Is(err, errProtocolDigestMismatch) {
		t.Fatalf("verifyTableProtocolDigest(removed %d) = %v, want %v", dropped, err, errProtocolDigestMismatch)
	}
}

func assertInvalidHeaderProtocolDigest(t *testing.T, fixture tableDigestFixture) {
	t.Helper()

	wantDigest := fmt.Sprintf("%x", hashProtocols(fixture.values))
	wrongDigest := "0" + wantDigest[1:]
	if wantDigest[0] == '0' {
		wrongDigest = "1" + wantDigest[1:]
	}
	mismatched := bytes.Replace(fixture.header, []byte(fixture.digestLine+"\n"), []byte(protocolDigestHeaderPrefix+" "+wrongDigest+"\n"), 1)
	if err := verifyTableProtocolDigest(mismatched, fixture.values); !errors.Is(err, errProtocolDigestMismatch) {
		t.Fatalf("verifyTableProtocolDigest(mismatched) = %v, want %v", err, errProtocolDigestMismatch)
	}

	missing := bytes.Replace(fixture.header, []byte(fixture.digestLine+"\n"), nil, 1)
	if err := verifyTableProtocolDigest(missing, fixture.values); !errors.Is(err, errMissingProtocolDigest) {
		t.Fatalf("verifyTableProtocolDigest(missing) = %v, want %v", err, errMissingProtocolDigest)
	}

	empty := bytes.Replace(fixture.header, []byte(fixture.digestLine+"\n"), []byte(protocolDigestHeaderPrefix+"   \n"), 1)
	if err := verifyTableProtocolDigest(empty, fixture.values); !errors.Is(err, errMissingProtocolDigest) {
		t.Fatalf("verifyTableProtocolDigest(empty) = %v, want %v", err, errMissingProtocolDigest)
	}
}

func verifyTableProtocolDigest(source []byte, values []protos.Protocol) error {
	got, err := parseProtocolDigest(source)
	if err != nil {
		return err
	}
	want := fmt.Sprintf("%x", hashProtocols(values))
	if got != want {
		return fmt.Errorf("%w: table=%s runtime=%s", errProtocolDigestMismatch, got, want)
	}
	return nil
}

func parseProtocolDigest(source []byte) (string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(source))
	var digest string
	found := false
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "//") {
			break
		}
		value, ok := strings.CutPrefix(line, protocolDigestHeaderPrefix)
		if !ok {
			continue
		}
		if found {
			return "", errDuplicateProtocolDigest
		}
		digest = strings.TrimSpace(value)
		if digest == "" {
			return "", errMissingProtocolDigest
		}
		found = true
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("scan generated table header: %w", err)
	}
	if !found {
		return "", errMissingProtocolDigest
	}
	return digest, nil
}

func hashProtocols(values []protos.Protocol) [sha256.Size]byte {
	protocols := make([]uint32, len(values))
	for i, protocol := range values {
		protocols[i] = uint32(protocol)
	}
	slices.Sort(protocols)
	protocols = slices.Compact(protocols)

	data := make([]byte, 4+len(protocols)*4)
	binary.LittleEndian.PutUint32(data, uint32(len(protocols)))
	for i, protocol := range protocols {
		binary.LittleEndian.PutUint32(data[4+i*4:], protocol)
	}
	return sha256.Sum256(data)
}
