# Every command a human or an agent needs. `make check` must pass before a change is called done.
GO_DIRS := cmd internal test
PUBLIC_NPM := https://registry.npmjs.org
VERSION := $(shell cat VERSION)
# Only the release workflow builds from a version tag; every other build is a dev build (decision 0094).
RELEASE_TAG ?= dev-build
# Where installed apps look for new releases; only the release workflow sets it, so no other build updates itself.
UPDATE_URL ?=
# RIFT_APP_VARIANT=test builds the test edition, which runs beside the release one (decision 0156); unset is the release.
LDFLAGS := -X main.version=$(VERSION) -X main.releaseTag=$(RELEASE_TAG) -X main.variantName=$(RIFT_APP_VARIANT) -X main.updateURL=$(UPDATE_URL)

.PHONY: setup setup-desktop setup-mobile build web dist release check go-check desktop-check mobile-check mobile-native mobile-native-ios mobile-apk e2e e2e-ci land batch e2e-lan lan-ci-install ci-watch desktop-riftd desktop-package desktop-mac-zip desktop-mac-dmg icons fmt dev-riftd dev-desktop dev-mobile clean

setup: setup-desktop setup-mobile

setup-desktop:
	cd desktop && npm ci --registry $(PUBLIC_NPM)

setup-mobile:
	cd mobile && npm ci --registry $(PUBLIC_NPM)

build:
	go build -ldflags "$(LDFLAGS)" -o bin/ ./cmd/...

# Release binaries for the platforms we deploy to, in bin/<os>-<arch>/.
# The web app rift-server embeds (decision 0077); needs make setup-desktop.
web:
	cd desktop && VERSION=$(VERSION) npx vite build -c vite.web.config.mts
	find internal/server/web/dist -mindepth 1 ! -name .keep -exec rm -rf {} +
	cp -R desktop/out/web/assets internal/server/web/dist/
	cp desktop/out/web/web.html internal/server/web/dist/index.html

dist: web
	for t in linux/amd64 linux/arm64 darwin/arm64; do \
		CGO_ENABLED=0 GOOS=$${t%/*} GOARCH=$${t#*/} go build -ldflags "$(LDFLAGS)" -o bin/$${t%/*}-$${t#*/}/ ./cmd/riftd ./cmd/rift-server || exit 1; \
	done

# Files for a GitHub Release in bin/release/: binaries, install.sh pinned to RELEASE_TAG, SHA256SUMS.
release: dist
	scripts/release-assets.sh $(VERSION) $(RELEASE_TAG)

check: go-check desktop-check mobile-check

go-check:
	@scripts/version-check.sh
	@scripts/gofmt-check.sh $(GO_DIRS)
	go vet ./...
	go vet -tags rifttest ./...
	# On a slow machine internal/tasks takes nearly the ten minutes a package gets by default.
	go test -timeout 20m $$(go list ./... | grep -v /test/integration)
	# Integration tests build riftd at run time, so the test cache cannot see changes under cmd/.
	go test -timeout 20m -count=1 ./test/integration/...
	# This one waits for real minutes and prints how long a broken connection takes to come back (decision 0244).
	go test -count=1 -v -tags realtime -run TestRealtime ./test/integration/...
	go test -tags rifttest ./internal/tailnet/... ./internal/mobilenode/...
	# The phone node is in-process, so phone tests need the fake tailnet compiled into the test binary.
	go test -count=1 -tags rifttest -run TestPhone ./test/integration/...

desktop-check:
	cd desktop && npm run typecheck && npm run lint && npm test
	cd shared && ../desktop/node_modules/.bin/oxlint && ../desktop/node_modules/.bin/oxfmt --check .

mobile-check:
	cd mobile && npx tsc --noEmit && npm run lint && npm test

# The riftd bundled into the desktop app, same version as the app (decision 0029).
desktop-riftd:
	go build -ldflags "$(LDFLAGS)" -o bin/app/riftd ./cmd/riftd

# Desktop installers in desktop/out/make/, with riftd inside.
desktop-package: desktop-riftd
	cd desktop && npm run make

# Run by GitHub Actions on Linux and macOS, not locally (decisions 0068, 0074): packages the desktop app and drives it
# against a real riftd with fake agents. riftd and rift-server are rifttest builds so the multi-device tests can use the fake tailnet (decision 0014).
e2e: desktop-riftd web
	go build -tags rifttest -o bin/e2e/riftd ./cmd/riftd
	go build -tags rifttest -o bin/e2e/rift-server ./cmd/rift-server
	go build -o bin/e2e/fake-tsapi ./test/fake-tsapi
	go build -o bin/e2e/fake-anthropic ./test/fake-anthropic
	go build -o bin/fakes/claude ./test/fake-agents/fakeclaude
	go build -o bin/fakes/agy ./test/fake-agents/fakeagy
	cd desktop && npm run package && npm run e2e

# Runs CI (check + e2e) on a snapshot of the working tree via a temporary branch, then deletes the branch.
# Refuses when HEAD lacks the latest origin/dev; STALE=1 runs anyway (decision 0091).
e2e-ci:
	RIFT_CI_STALE=$(if $(STALE),1,0) scripts/e2e-ci.sh

# Rebases onto the latest dev and pushes there, once make e2e-ci has passed on this change (decision 0164).
# FIX=1 pushes the fix for a dev whose CI failed.
land:
	RIFT_LAND_FIX=$(if $(FIX),1,0) scripts/land.sh

# Puts BRANCHES on top of dev together, runs CI once for all of them and pushes the result (decision 0205).
batch:
	RIFT_LAND_FIX=$(if $(FIX),1,0) scripts/batch.sh $(BRANCHES)

# Queues e2e for COMMIT (default HEAD) on the LAN test Mac and waits; the fallback when GitHub has no macOS runner (decision 0074).
e2e-lan:
	scripts/e2e-lan.sh $(or $(COMMIT),HEAD)

# Installs or updates the e2e queue on the LAN test Mac.
lan-ci-install:
	scripts/lan-ci/install.sh

# Waits for the CI run of BRANCH (default dev) at origin/BRANCH; FULL=1 (before main) also requires macOS e2e.
ci-watch:
	git fetch -q origin
	RIFT_CI_FULL=$(if $(FULL),1,0) scripts/ci-watch.sh $(or $(BRANCH),dev)

# App icons for desktop and mobile from the design in scripts/icons.cjs; macOS only (iconutil).
icons:
	cd desktop && node_modules/.bin/electron ../scripts/icons.cjs
	for i in icon icon-test; do iconutil -c icns desktop/assets/$$i.iconset -o desktop/assets/$$i.icns || exit 1; done
	rm -rf desktop/assets/icon.iconset desktop/assets/icon-test.iconset

fmt:
	gofmt -w $(GO_DIRS)
	cd desktop && npm run lint:fix
	cd shared && ../desktop/node_modules/.bin/oxlint --fix && ../desktop/node_modules/.bin/oxfmt --write .
	cd mobile && npm run lint:fix

dev-riftd:
	go run ./cmd/riftd up --dev-listen 127.0.0.1:17443

dev-desktop:
	cd desktop && npm start

# Needs gomobile, the Android SDK/NDK and JDK 17; not part of check or CI.
mobile-native:
	scripts/mobile-native.sh

# The same for iOS; only on a Mac with Xcode.
mobile-native-ios:
	scripts/mobile-native.sh ios

# Apple-silicon Mac zip of the desktop app, buildable on Linux too (rcodesign signs it there; decision 0075).
desktop-mac-zip:
	scripts/desktop-mac-zip.sh

# The release zip and, from the same app, the dmg people download; only on a Mac (decision 0197).
desktop-mac-dmg: desktop-mac-zip
	scripts/desktop-mac-dmg.sh

# Android APK in bin/: signed via RIFT_ANDROID_SIGNING (locally or CI, decisions 0026, 0117); local RIFT_APP_VARIANT=test may omit it to use the debug key.
mobile-apk:
	scripts/mobile-apk.sh

dev-mobile:
	cd mobile && npx expo start

clean:
	rm -rf bin desktop/out desktop/.vite desktop/test-results desktop/playwright-report
