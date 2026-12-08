VERSION ?= 0.1.0

.PHONY: build test run docker data

build:
	go build -trimpath -ldflags "-s -w -X main.Version=$(VERSION)" -o ipmeld ./cmd/ipmeld

test:
	go test ./...

run: build
	IPMELD_TOKEN=dev-token ./ipmeld

docker:
	docker build -t ipmeld:$(VERSION) .

data:
	bash scripts/download-data.sh ./data
