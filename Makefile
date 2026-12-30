export GOCACHE := $(CURDIR)/build/go-cache
VERSION ?= dev
.PHONY: build test check bundle smoke package publish release
build: bundle
	@mkdir -p dist
	go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o dist/transcribr .

bundle:
	./scripts/bundle.sh

test:
	go test -count=1 ./...

check: test
	go vet ./...
	@test -z "$$(gofmt -l *.go)"
	@for script in scripts/*.sh; do bash -n "$$script" || exit 1; done

smoke: build
	./scripts/smoke.sh

package:
	./scripts/check-version.sh "$(VERSION)"
	$(MAKE) smoke
	./scripts/package.sh "$(VERSION)"

publish:
	./scripts/publish.sh

release:
	./scripts/release.sh "$(VERSION)"
