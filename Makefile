# Builds Hearth with nothing but Go. The result is one program, build/hearth, with the web app inside.
# brotli and zstd, where they are installed, make the download of the web app smaller.

app := internal/server/app

.PHONY: all web server test clean
all: server

web:
	mkdir -p build
	GOOS=js GOARCH=wasm go build -trimpath -tags mygo_noinspector -ldflags '-s -w' -o build/hearth.wasm ./cmd/hearth-web
	scripts/pack.sh build/hearth.wasm $(app)
	install -m 644 "$$(go env GOROOT)/lib/wasm/wasm_exec.js" $(app)/wasm_exec.js

server: web
	CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o build/hearth ./cmd/hearth

test:
	go vet ./...
	go test ./...

clean:
	rm -rf build $(app)/hearth.wasm.* $(app)/wasm_exec.js
