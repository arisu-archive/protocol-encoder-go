module github.com/arisu-archive/protocol-encoder-go/v2

go 1.25.0

toolchain go1.26.2

retract v2.0.0 // Published without the required /v2 module path.

require (
	github.com/arisu-archive/arona-protos v1.11.0
	github.com/arisu-archive/plana-protos v1.11.0
)

require (
	github.com/arisu-archive/arona-flatbuffers v0.14.0 // indirect
	github.com/arisu-archive/bluearchive-fbs-utils v0.0.0-20260824210021-d8b78076e87f // indirect
	github.com/arisu-archive/mapx v1.1.0 // indirect
	github.com/arisu-archive/plana-flatbuffers v0.21.0 // indirect
	github.com/google/flatbuffers v25.12.19+incompatible // indirect
)
