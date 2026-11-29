.PHONY: install test vet fmt

install:
	./install.sh

test:
	go test -v ./...

vet:
	go vet ./...

fmt:
	gofmt -w .
