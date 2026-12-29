package plana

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

	protos "github.com/arisu-archive/plana-protos/protos"
)

const protocolDigestHeaderPrefix = "// tablegen-protocol-sha256:"

var (
	errMissingProtocolDigest   = errors.New("missing tablegen-protocol-sha256 header")
	errDuplicateProtocolDigest = errors.New("duplicate tablegen-protocol-sha256 header")
	errProtocolDigestMismatch  = errors.New("tablegen-protocol-sha256 mismatch")
)

func TestEncodeUsesProtocolTable(t *testing.T) {
	for protocol, row := range protocolTable {
		if row == nil {
			t.Fatalf("protocolTable[%d] = nil, want override row", protocol)
		}
		for crc := uint32(0); crc < routeCount; crc++ {
			want := row[crc]
			if got := Encode(protocol, crc); got != want {
				t.Fatalf("Encode(%d, %d) = %d, want %d", protocol, crc, got, want)
			}
		}
	}
}

func TestEncodeReturnsUnknownProtocol(t *testing.T) {
	for _, protocol := range []protos.Protocol{-1, math.MaxInt32} {
		if got, want := Encode(protocol, math.MaxUint32), uint32(protocol); got != want {
			t.Errorf("Encode(%d, %d) = %d, want %d", protocol, uint32(math.MaxUint32), got, want)
		}
	}
}

func TestEncodeReturnsIdentityProtocols(t *testing.T) {
	for _, protocol := range protos.ProtocolValues() {
		if _, ok := protocolTable[protocol]; ok {
			continue
		}
		want := uint32(protocol)
		for crc := uint32(0); crc < routeCount; crc++ {
			if got := Encode(protocol, crc); got != want {
				t.Fatalf("Encode(%d, %d) = %d, want %d", protocol, crc, got, want)
			}
		}
	}
}

func TestEncodeEquivalentCRCs(t *testing.T) {
	for protocol := range protocolTable {
		for crc := uint32(0); crc < routeCount; crc++ {
			if got, want := Encode(protocol, crc+routeCount), Encode(protocol, crc); got != want {
				t.Fatalf("Encode(%d, %d) = %d, want %d", protocol, crc+routeCount, got, want)
			}
		}
	}
}

func TestGeneratedTableMatchesProtocolDigest(t *testing.T) {
	source, err := os.ReadFile("table_gen.go")
	if err != nil {
		t.Fatalf("read table_gen.go: %v", err)
	}
	if err := verifyTableProtocolDigest(source, protos.ProtocolValues()); err != nil {
		t.Fatalf("verifyTableProtocolDigest(table_gen.go) = %v, want nil", err)
	}
}

func TestVerifyTableProtocolDigest(t *testing.T) {
	source, err := os.ReadFile("table_gen.go")
	if err != nil {
		t.Fatalf("read table_gen.go: %v", err)
	}
	values := protos.ProtocolValues()
	if len(values) == 0 {
		t.Fatal("protos.ProtocolValues() returned empty slice")
	}

	headerEnd := bytes.Index(source, []byte("\n\n"))
	if headerEnd < 0 {
		t.Fatal("table_gen.go lacks header separator")
	}
	header := append(slices.Clone(source[:headerEnd]), "\n\npackage plana\n"...)
	currentDigest, err := parseProtocolDigest(header)
	if err != nil {
		t.Fatalf("parseProtocolDigest(table_gen.go) = %v", err)
	}
	digestLine := protocolDigestHeaderPrefix + " " + currentDigest
	if !bytes.Contains(header, []byte(digestLine+"\n")) {
		t.Fatalf("table_gen.go header missing %q", digestLine)
	}

	t.Run("same protocol set reordered with duplicates", func(t *testing.T) {
		reordered := slices.Clone(values)
		slices.Reverse(reordered)
		reordered = append(reordered, values[0])
		snapshot := slices.Clone(reordered)

		if err := verifyTableProtocolDigest(source, reordered); err != nil {
			t.Fatalf("verifyTableProtocolDigest() = %v, want nil", err)
		}
		if !slices.Equal(reordered, snapshot) {
			t.Fatal("verifyTableProtocolDigest() mutated input protocol slice")
		}
	})

	t.Run("negative values sort as uint32 and deduplicate", func(t *testing.T) {
		wantHash := sha256.Sum256([]byte{
			3, 0, 0, 0,
			1, 0, 0, 0,
			2, 0, 0, 0,
			0xff, 0xff, 0xff, 0xff,
		})
		synthetic := fmt.Appendf(nil, "%s %x\n\npackage plana\n", protocolDigestHeaderPrefix, wantHash)
		if err := verifyTableProtocolDigest(synthetic, []protos.Protocol{-1, 2, -1, 1}); err != nil {
			t.Fatalf("verifyTableProtocolDigest(negative/unsorted/dup) = %v, want nil", err)
		}
		if err := verifyTableProtocolDigest(synthetic, []protos.Protocol{1, 2}); !errors.Is(err, errProtocolDigestMismatch) {
			t.Fatalf("verifyTableProtocolDigest(subset) = %v, want %v", err, errProtocolDigestMismatch)
		}
	})

	t.Run("changed protocol set", func(t *testing.T) {
		var extra protos.Protocol
		for slices.Contains(values, extra) {
			extra++
		}
		extended := append(slices.Clone(values), extra)
		if err := verifyTableProtocolDigest(source, extended); !errors.Is(err, errProtocolDigestMismatch) {
			t.Fatalf("verifyTableProtocolDigest(added %d) = %v, want %v", extra, err, errProtocolDigestMismatch)
		}

		dropped := values[0]
		reduced := slices.DeleteFunc(slices.Clone(values), func(p protos.Protocol) bool {
			return p == dropped
		})
		if err := verifyTableProtocolDigest(source, reduced); !errors.Is(err, errProtocolDigestMismatch) {
			t.Fatalf("verifyTableProtocolDigest(removed %d) = %v, want %v", dropped, err, errProtocolDigestMismatch)
		}
	})

	t.Run("missing or mismatched header digest", func(t *testing.T) {
		wantDigest := fmt.Sprintf("%x", hashProtocols(values))
		wrongDigest := "0" + wantDigest[1:]
		if wantDigest[0] == '0' {
			wrongDigest = "1" + wantDigest[1:]
		}
		mismatched := bytes.Replace(header, []byte(digestLine+"\n"), []byte(protocolDigestHeaderPrefix+" "+wrongDigest+"\n"), 1)
		if err := verifyTableProtocolDigest(mismatched, values); !errors.Is(err, errProtocolDigestMismatch) {
			t.Fatalf("verifyTableProtocolDigest(mismatched) = %v, want %v", err, errProtocolDigestMismatch)
		}

		missing := bytes.Replace(header, []byte(digestLine+"\n"), nil, 1)
		if err := verifyTableProtocolDigest(missing, values); !errors.Is(err, errMissingProtocolDigest) {
			t.Fatalf("verifyTableProtocolDigest(missing) = %v, want %v", err, errMissingProtocolDigest)
		}

		empty := bytes.Replace(header, []byte(digestLine+"\n"), []byte(protocolDigestHeaderPrefix+"   \n"), 1)
		if err := verifyTableProtocolDigest(empty, values); !errors.Is(err, errMissingProtocolDigest) {
			t.Fatalf("verifyTableProtocolDigest(empty) = %v, want %v", err, errMissingProtocolDigest)
		}
	})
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
