.PHONY: build test eval run-web run-cli tf-validate

build:
	go build ./...

test:
	go test -race -v ./...

eval:
	go test -v ./eval/...

run-web:
	go run ./cmd/culturecraft web api webui

run-cli:
	go run ./cmd/culturecraft console

tf-validate:
	cd terraform && terraform fmt -check && terraform init -backend=false && terraform validate
