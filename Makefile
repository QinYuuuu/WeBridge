.PHONY: build run check test mocks-gen

build:
	go build -o webridge-server$(shell go env GOEXE) ./apps/server

run:
	go run ./apps/server

check:
	npm run check

test:
	npm test

mocks-gen:
	go run github.com/vektra/mockery/v2@v2.53.8
