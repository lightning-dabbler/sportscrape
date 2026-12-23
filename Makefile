.DEFAULT_GOAL := help

# Options for unit-tests and all-tests
# test_timeout applies to each package.
test_timeout ?= 10m
verbose ?= false
json ?= false

go_test_args = $(1) -timeout $(test_timeout) -coverprofile=coverage.out ./...
ifeq ($(json),true)
# For CI: saves every event, prints one line per package and keeps go test's exit code.
define go-test
	bash -o pipefail -c 'go test -json $(go_test_args) 2>test-stderr.log | tee test-output.json | \
		jq -Rr --unbuffered "fromjson? | select(.Test == null and (.Action == \"pass\" or .Action == \"fail\")) | \"\(.Action) \(.Package) \(.Elapsed)s\""'
endef
else
define go-test
	go test $(if $(filter true,$(verbose)),-v) $(go_test_args)
endef
endif

help: # generate annotations of each target
	@grep -hE '^[a-zA-Z_-]+:.*?#+ .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?#+ "}; {printf "\033[36m%-30s\033[0m %s\n", $$1, $$2}'

build: # Build sportscrape-development docker image
	docker compose -p sportscrape -f docker-compose.yml --project-directory . build --force-rm sportscrape-local

build-no-cache: # Build sportscrape-development docker image no cache
	docker compose -p sportscrape -f docker-compose.yml --project-directory . build --force-rm --no-cache sportscrape-local

enter: # spin up sportscrape-local-container docker container and shell into it
	docker compose -p sportscrape -f docker-compose.yml --project-directory . up -d
	docker exec -it sportscrape-local-container sh

down: # stop and kill sportscrape-local-container and sportscrape-local network
	docker compose -p sportscrape --project-directory . -f docker-compose.yml down

pre-commit-all: # Run pre-commit on all files
	pre-commit run --all-files

coverage-html: # Converts coverage.out to coverage.html
	go tool cover -html=coverage.out -o coverage.html

mocks-gen: # Generates mocks using mockery
	mockery

unit-tests: # Run unit tests (verbose=true for full output)
	$(call go-test,-short -tags=unit)
	$(MAKE) coverage-html

all-tests: # Run all tests regardless of tags (verbose=true for full output)
	$(call go-test,-tags="unit integration")
	$(MAKE) coverage-html

build-tools: # Compile binary for tools
	go build -v -o bin/tools internal/tools/cli/*.go

generate-data-providers-table: # Regenerate the Data providers table (docs/DATA_PROVIDERS.md) from internal/catalogdocs
	go run internal/tools/cli/*.go data-providers-table --target docs/DATA_PROVIDERS.md

check-data-providers-table: # Check the Data providers table (docs/DATA_PROVIDERS.md) is up to date with internal/catalogdocs
	go run internal/tools/cli/*.go data-providers-table --target docs/DATA_PROVIDERS.md --check

build-sportscrape: # Compile binary for sportscrape
	go build -o bin/sportscrape ./cmd/sportscrape
