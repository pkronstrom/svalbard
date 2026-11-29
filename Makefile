.PHONY: build build-dev catalog-check build-drive-runtime test verify clean

build: catalog-check build-drive-runtime
	cd host/cli && go build -o ../../bin/svalbard ./cmd/svalbard/

build-dev: catalog-check
	cd host/cli && go build -o ../../bin/svalbard ./cmd/svalbard/

# The CLI embeds catalog/ as it is on disk, and go:embed skips only names
# starting with "." or "_": an npm install or a *.local.yaml there would ship.
catalog-check:
	@stray=$$(git ls-files --others -- catalog 2>/dev/null | grep -Ev '(^|/)[._]' || true); \
	if [ -n "$$stray" ]; then \
		echo "catalog/ holds files git doesn't track, and svalbard would embed them:"; \
		echo "$$stray" | head -20; exit 1; \
	fi

build-drive-runtime:
	scripts/build-drive-runtime.sh

test: verify

verify:
	cd catalog && go vet ./...
	cd lib/tui && go test ./...
	cd lib/bintree && go test ./...
	cd lib/launcher && go test ./...
	cd lib/routegraph && go test ./...
	cd host/tui && go test ./...
	cd host/cli && go test ./...
	cd drive && go test ./...
	cd drive && go test -race ./internal/htmlpack
	cd build-tools && go test ./...

clean:
	rm -rf bin/svalbard bin/svalbard-drive host/cli/internal/toolkit/embedded/*/
