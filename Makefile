APP_BUNDLE := dist/BurnRate.app
ICONSET := dist/BurnRate.iconset
ICON_SOURCE := packaging/AppIcon.png

# The version comes from the latest git tag: v0.1.2 on a tagged commit,
# v0.1.2-3-gabc1234 three commits later, with -dirty for uncommitted changes.
VERSION ?= $(shell git describe --tags --always --dirty --match 'v[0-9]*' 2>/dev/null || echo dev)
# Info.plist wants a plain number such as 0.1.2.
PLIST_VERSION := $(shell echo '$(VERSION)' | sed -E 's/^v//; s/-.*//' | grep -E '^[0-9]+(\.[0-9]+)*$$' || echo 0.0.0)
LDFLAGS := -s -w -X github.com/ack3rs/burnrate/internal/version.Version=$(VERSION)

# make version bumps the patch number; BUMP=minor or BUMP=major for others.
BUMP ?= patch

# Fyne, fyne.io/systray and go-locale each link -lobjc. Apple's linker warns
# about the repeat; it is harmless, so silence it on macOS.
ifeq ($(shell uname -s),Darwin)
LDFLAGS += -extldflags=-Wl,-no_warn_duplicate_libraries
endif

.PHONY: build dist test lint clean version

build:
	go build -ldflags="$(LDFLAGS)" -o burnrate ./cmd/burnrate

test:
	go test ./...

lint:
	golangci-lint run ./...

dist:
	mkdir -p $(APP_BUNDLE)/Contents/MacOS $(APP_BUNDLE)/Contents/Resources $(ICONSET)
	go build -trimpath -ldflags="$(LDFLAGS)" -o $(APP_BUNDLE)/Contents/MacOS/burnrate ./cmd/burnrate
	cp packaging/Info.plist $(APP_BUNDLE)/Contents/Info.plist
	plutil -replace CFBundleShortVersionString -string "$(PLIST_VERSION)" $(APP_BUNDLE)/Contents/Info.plist
	plutil -replace CFBundleVersion -string "$(PLIST_VERSION)" $(APP_BUNDLE)/Contents/Info.plist
	sips -z 16 16 $(ICON_SOURCE) --out $(ICONSET)/icon_16x16.png >/dev/null
	sips -z 32 32 $(ICON_SOURCE) --out $(ICONSET)/icon_16x16@2x.png >/dev/null
	sips -z 32 32 $(ICON_SOURCE) --out $(ICONSET)/icon_32x32.png >/dev/null
	sips -z 64 64 $(ICON_SOURCE) --out $(ICONSET)/icon_32x32@2x.png >/dev/null
	sips -z 128 128 $(ICON_SOURCE) --out $(ICONSET)/icon_128x128.png >/dev/null
	sips -z 256 256 $(ICON_SOURCE) --out $(ICONSET)/icon_128x128@2x.png >/dev/null
	sips -z 256 256 $(ICON_SOURCE) --out $(ICONSET)/icon_256x256.png >/dev/null
	sips -z 512 512 $(ICON_SOURCE) --out $(ICONSET)/icon_256x256@2x.png >/dev/null
	sips -z 512 512 $(ICON_SOURCE) --out $(ICONSET)/icon_512x512.png >/dev/null
	sips -z 1024 1024 $(ICON_SOURCE) --out $(ICONSET)/icon_512x512@2x.png >/dev/null
	iconutil -c icns $(ICONSET) -o $(APP_BUNDLE)/Contents/Resources/AppIcon.icns
	rm -rf $(ICONSET)
	@echo "Created $(APP_BUNDLE)"

# Tag the current commit with the next version, push the tag and rebuild
# the app so the title bar and menu show it.
version:
	@if [ -n "$$(git status --porcelain)" ]; then echo "Commit or stash your changes before tagging a version."; exit 1; fi
	@latest=$$(git describe --tags --abbrev=0 --match 'v[0-9]*' 2>/dev/null); \
	if [ -z "$$latest" ]; then next=v0.1.0; else \
		v=$${latest#v}; major=$${v%%.*}; v=$${v#*.}; minor=$${v%%.*}; patch=$${v#*.}; patch=$${patch%%-*}; \
		case "$(BUMP)" in \
			major) next=v$$((major + 1)).0.0 ;; \
			minor) next=v$$major.$$((minor + 1)).0 ;; \
			patch) next=v$$major.$$minor.$$((patch + 1)) ;; \
			*) echo "BUMP must be patch, minor or major"; exit 1 ;; \
		esac; \
	fi; \
	if git rev-parse -q --verify "refs/tags/$$next" >/dev/null; then echo "Tag $$next already exists"; exit 1; fi; \
	echo "Tagging $$next (previous: $${latest:-none})"; \
	git tag -a "$$next" -m "BurnRate $$next" && git push origin "$$next"
	$(MAKE) dist

clean:
	rm -rf $(APP_BUNDLE) $(ICONSET) burnrate
