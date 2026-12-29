GO_IMAGE := golang:1.27.5-trixie

# Stops Git Bash on Windows from rewriting container paths such as /src.
export MSYS_NO_PATHCONV := 1

.PHONY: test
test: ## Vet and test the backend. Needs only Docker.
	docker run --rm -v "$(CURDIR)/backend:/src:ro" -w /src $(GO_IMAGE) sh -c "go vet ./... && go test -race ./..."
