APP_BUNDLE := dist/BurnRate.app
ICONSET := dist/BurnRate.iconset
ICON_SOURCE := packaging/AppIcon.png

VERSION ?= dev
LDFLAGS := -s -w -X github.com/ack3rs/burnrate/internal/cli.Version=$(VERSION)

# Fyne, fyne.io/systray and go-locale each link -lobjc. Apple's linker warns
# about the repeat; it is harmless, so silence it on macOS.
ifeq ($(shell uname -s),Darwin)
LDFLAGS += -extldflags=-Wl,-no_warn_duplicate_libraries
endif

.PHONY: build dist test lint clean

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

clean:
	rm -rf $(APP_BUNDLE) $(ICONSET) burnrate
