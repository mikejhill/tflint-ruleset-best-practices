# Local entry points. CI runs the same commands (see .github/workflows/ci.yml).
BINARY := tflint-ruleset-best-practices
VERSION ?= 0.0.0
EXE := $(shell go env GOEXE)
PLATFORMS := darwin/amd64 darwin/arm64 linux/386 linux/amd64 linux/arm linux/arm64 windows/386 windows/amd64 windows/arm64

.PHONY: check fmt lint test e2e build install dist clean

check: fmt lint test

fmt:
	@out=$$(gofmt -l . 2>&1) || { echo "$$out"; exit 1; }; \
	  test -z "$$out" || { echo "$$out"; echo "run: gofmt -w ."; exit 1; }

lint:
	go vet ./...
	golangci-lint run

test:
	go test -race -coverprofile=coverage.out ./...

e2e:
	./scripts/e2e.sh

build:
	go build -ldflags "-s -w -X main.version=$(VERSION)" -o $(BINARY)$(EXE) .

# Installs into TFLint's default plugin folder. Load it with a plugin block
# that has no source or version.
install: build
	mkdir -p $(HOME)/.tflint.d/plugins
	cp $(BINARY)$(EXE) $(HOME)/.tflint.d/plugins/

# Release archives in the layout `tflint --init` expects:
# tflint-ruleset-<name>_<os>_<arch>.zip holding the binary, plus checksums.txt.
# Builds are reproducible (-trimpath, no build ID, fixed file time in the zip),
# so rebuilding a tag yields the same digests.
dist: clean
	mkdir -p release-files dist/build
	@set -e; for p in $(PLATFORMS); do \
	  os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
	  out=dist/build/$${os}_$${arch}; mkdir -p $$out; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath \
	    -ldflags "-s -w -buildid= -X main.version=$(VERSION)" -o $$out/$(BINARY)$$ext .; \
	  chmod 0755 $$out/$(BINARY)$$ext; \
	  TZ=UTC touch -t 198001010000 $$out/$(BINARY)$$ext; \
	  TZ=UTC zip -q -j -X release-files/$(BINARY)_$${os}_$${arch}.zip $$out/$(BINARY)$$ext; \
	done
	cd release-files && sha256sum *.zip > checksums.txt

clean:
	rm -rf dist release-files coverage.out
	rm -f $(BINARY) $(BINARY).exe
