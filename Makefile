.PHONY: all web build test test-short vet demo rehearse clean

all: web build

web:
	cd web && npm ci && npm run build

build:
	go build -o band ./cmd/band

test:
	go test -race ./...
	cd web && npm test

test-short:
	go test -short ./...

vet:
	gofmt -l . | (! grep .)
	go vet ./...

demo: build
	./band demo --hours 48

rehearse: build
	./band serve --sim --fresh --speed 600

clean:
	rm -f band
	find internal/ui/dist -mindepth 1 ! -name .keep -delete
