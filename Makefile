FORMULA_DIR ?= ../formula
PLATFORM ?= linux/arm64
TAG ?= popcan-device:16
ARGS ?=
TRANSLATIONS_DIR ?= ../translations
export TRANSLATIONS_TARGET = android
export TRANSLATIONS_DEST = apps/device/res-translations

.PHONY: check lint test root-tests image source licenses boot probe fixtures it network vuln holes-image formula translations translations-drift

check: lint test formula

lint:
	test -z "$$(gofmt -l cmd proto it)"
	python3 -m py_compile build/lpunpack.py build/permissions/check.py build/mediaplayer/patch.py
	@for f in $$(find . -name '*.sh' -not -path './.git/*'); do bash -n "$$f" || exit 1; done
	bash scripts/translations.sh check

test:
	go run ./cmd/pins versions/16.yaml >/dev/null
	sh build/memory/test.sh
	sh build/checks_test.sh
	python3 -B build/mediaplayer/patch_test.py
	sh build/layers/test.sh
	bash scripts/bump-browser_test.sh
	bash scripts/browser-behind_test.sh
	bash scripts/binder-majors_test.sh
	bash scripts/it-shard_test.sh
	bash scripts/image-changed_test.sh
	cc -std=c11 -O2 -Wall -Wextra -Werror -o "$${TMPDIR:-/tmp}/popcan-rate-test" build/hwcomposer/rate_test.c && "$${TMPDIR:-/tmp}/popcan-rate-test"
	cc -std=c11 -O2 -Wall -Wextra -Werror -o "$${TMPDIR:-/tmp}/popcan-peer-test" build/init/peer_test.c && "$${TMPDIR:-/tmp}/popcan-peer-test"
	sh scripts/go-licenses.sh check
	go test ./...
	GOOS=linux GOARCH=amd64 go vet ./...
	GOOS=linux GOARCH=arm64 go vet ./...
	GOOS=linux GOARCH=amd64 go vet -tags it ./...
	GOOS=linux GOARCH=amd64 go vet -tags it,network ./it

root-tests:
	bash scripts/root-tests.sh

image:
	@df -h . | tail -1
	docker buildx build --platform $(PLATFORM) $$(go run ./cmd/pins versions/16.yaml | sed 's/^/--build-arg /') --load -t $(TAG) $(ARGS) .

source:
	docker buildx build --platform $(PLATFORM) $$(go run ./cmd/pins versions/16.yaml | sed 's/^/--build-arg /') --target source -o bin/source .

licenses:
	rm -rf bin/licenses
	docker buildx build --platform $(PLATFORM) $$(go run ./cmd/pins versions/16.yaml | sed 's/^/--build-arg /') --target licenses -o bin/licenses .
	sh scripts/check-licenses.sh bin/licenses

boot:
	IMAGE=$(TAG) bash scripts/boot.sh

probe:
	docker buildx build --platform $(PLATFORM) --target probe -o bin .

fixtures:
	docker buildx build --platform $(PLATFORM) --target fixtures -o bin/fixtures .

it:
	bash scripts/it.sh

network:
	bash scripts/it.sh network

vuln:
	go mod verify
	GOOS=linux govulncheck -tags it ./...

translations:
	bash scripts/translations.sh vendor $(TRANSLATIONS_DIR)

translations-drift:
	bash scripts/translations.sh drift $(TRANSLATIONS_DIR)

holes-image:
	osv-scanner scan image $(or $(IMAGE),ghcr.io/popcan-app/device:16)

formula:
	@if command -v formula >/dev/null 2>&1; then formula check "$(CURDIR)"; \
	elif [ -f "$(FORMULA_DIR)/cmd/formula/main.go" ]; then mise exec -C "$(FORMULA_DIR)" -- go run ./cmd/formula check "$(CURDIR)"; \
	else echo "formula: not installed and no checkout at $(FORMULA_DIR); clone popcan-app/formula there or set FORMULA_DIR" >&2; exit 1; fi
