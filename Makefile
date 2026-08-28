SHELL := /bin/sh
GO ?= go
PYTHON ?= python3
COMPOSE ?= docker compose -f deploy/docker-compose.yml

.PHONY: fmt fmt-check test vet build verify compose-check frontend-build docker-up docker-down docker-reset smoke load fault chaos audit clean

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './web/*')

fmt-check:
	@files="$$(gofmt -l $$(find . -name '*.go' -not -path './web/*'))"; \
	if [ -n "$$files" ]; then echo "The following Go files need formatting:"; echo "$$files"; exit 1; fi

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

build:
	mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/flashsale-api ./api
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/user-rpc ./services/user/rpc
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/product-rpc ./services/product/rpc
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/flashsale-rpc ./services/seckill/rpc

verify: fmt-check test vet build compose-check
	$(PYTHON) -m compileall -q tests

compose-check:
	$(COMPOSE) config >/dev/null

frontend-build:
	cd web/app && corepack pnpm install --no-frozen-lockfile && corepack pnpm build

docker-up:
	$(COMPOSE) up -d --build

docker-down:
	$(COMPOSE) down

docker-reset:
	$(COMPOSE) down -v

smoke:
	$(PYTHON) tests/integration/smoke_test.py

load:
	$(PYTHON) tests/load/load_test.py

fault:
	$(PYTHON) tests/fault/fault_test.py

chaos:
	$(PYTHON) tests/chaos/chaos_test.py

audit:
	$(PYTHON) tests/integration/consistency_audit.py

clean:
	rm -rf bin coverage web/app/dist web/app/node_modules
	find . -type d -name __pycache__ -prune -exec rm -rf {} +
