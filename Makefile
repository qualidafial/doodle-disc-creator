GO ?= go

.DEFAULT_GOAL := check
.PHONY: build serve fmt fmt-check vet test check ui-smoke screenshots verify drag-perf bench specimen

build:
	$(GO) build ./cmd/doodledisc

serve: build
	./doodledisc serve

fmt:
	gofmt -w cmd internal

fmt-check:
	@out=$$(gofmt -l cmd internal) || exit 1; \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	$(GO) vet ./...

# Takes a few minutes.
test:
	$(GO) test ./...

# Everything that needs no browser.
check: fmt-check vet test

# Screenshots of the run go to SHOTS, if set.
ui-smoke:
	scripts/ui-smoke.mjs $(SHOTS)

# Rewrites docs/images; look at any that change.
screenshots:
	scripts/screenshots.mjs

# Everything to run before committing a change to the app.
verify: check ui-smoke screenshots

# ARGS passes options and drawings, e.g. ARGS="--headed sailboat.svg".
drag-perf:
	scripts/drag-perf.mjs $(ARGS)

# Run before and after search changes.
bench:
	LAYOUT_BENCH=1 $(GO) test -run LayoutBenchmark -timeout 60m -v ./internal/pipeline

specimen:
	FONT_SPECIMEN=$${FONT_SPECIMEN:-/tmp/font.svg} $(GO) test -count=1 -run Specimen ./internal/font
