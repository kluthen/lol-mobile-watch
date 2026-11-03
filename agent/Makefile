VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all test windows linux fakelcu clean

all: test windows linux

test:
	go vet ./...
	GOOS=windows go vet ./...
	go test ./...

windows:            ## bin/lmw-agent.exe, à copier sur les PC Windows
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o bin/lmw-agent.exe ./cmd/agent

linux:              ## build local pour le dev
	go build -ldflags "$(LDFLAGS)" -o bin/lmw-agent ./cmd/agent

fakelcu:            ## faux client League pour le dev sous Linux
	go build -o bin/fakelcu ./cmd/fakelcu

clean:
	rm -rf bin
