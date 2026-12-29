package plana

import (
	"testing"

	"github.com/arisu-archive/plana-protos/protos"
)

func TestEncodeUsesProtocolTable(t *testing.T) {
	t.Parallel()

	for protocol, row := range protocolTable {
		if row == nil {
			t.Fatalf("protocolTable[%d] = nil, want override row", protocol)
		}
		for crc := range uint32(routeCount) {
			want := row[crc]
			if got := Encode(protocol, crc); got != want {
				t.Fatalf("Encode(%d, %d) = %d, want %d", protocol, crc, got, want)
			}
		}
	}
}

func TestEncodeReturnsIdentityProtocols(t *testing.T) {
	t.Parallel()

	for _, protocol := range protos.ProtocolValues() {
		if _, ok := protocolTable[protocol]; ok {
			continue
		}
		want := uint32(protocol)
		for crc := range uint32(routeCount) {
			if got := Encode(protocol, crc); got != want {
				t.Fatalf("Encode(%d, %d) = %d, want %d", protocol, crc, got, want)
			}
		}
	}
}

func TestEncodeEquivalentCRCs(t *testing.T) {
	t.Parallel()

	for protocol := range protocolTable {
		for crc := range uint32(routeCount) {
			if got, want := Encode(protocol, crc+routeCount), Encode(protocol, crc); got != want {
				t.Fatalf("Encode(%d, %d) = %d, want %d", protocol, crc+routeCount, got, want)
			}
		}
	}
}
