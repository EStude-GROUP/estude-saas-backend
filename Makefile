.DEFAULT_GOAL := help
.DELETE_ON_ERROR:

GO ?= go
GOFMT ?= gofmt
BIN_DIR ?= bin
CGO_ENABLED ?= 0
LDFLAGS ?= -s -w
IMAGE ?= estude-go:local

COMMANDS := api worker dispatcher scheduler control provisioner estude
BUILD_TARGETS := $(addprefix build-,$(COMMANDS))
RUN_COMMANDS := api worker dispatcher scheduler control provisioner
RUN_TARGETS := $(addprefix run-,$(RUN_COMMANDS))
APP_SERVICES := api worker dispatcher scheduler
CONTROL_SERVICES := control provisioner

# Let Compose parse dotenv files itself. Never include secrets as Make syntax.
COMPOSE_ENV_FILES := $(if $(wildcard .env),--env-file .env)
COMPOSE_ENV_FILES += $(if $(wildcard .env.platform-local),--env-file .env.platform-local)
COMPOSE = docker compose $(COMPOSE_ENV_FILES)

.PHONY: help build $(BUILD_TARGETS) $(RUN_TARGETS) check fmt fmt-check vet test \
        integration test-g03 test-g04 test-g05 test-g06 test-g07 test-g08 test-g09 test-g10 test-g11 test-g12 test-console docker-build infra-up start up control-up down ps logs \
        migrate migrate-control migrate-tenants setup-console

help: ## Hiển thị các lệnh thường dùng
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  %-22s %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@printf '\nBuild riêng: make build-api / build-worker / build-control / build-estude ...\n'
	@printf 'Chạy host: make run-api / run-worker / run-control ... (cần export env).\n'

build: $(BUILD_TARGETS) ## Build toàn bộ 7 binary vào bin/

$(BUILD_TARGETS): build-%:
	@mkdir -p "$(BIN_DIR)"
	CGO_ENABLED="$(CGO_ENABLED)" $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o "$(BIN_DIR)/$*" "./cmd/$*"

$(RUN_TARGETS): run-%: build-%
	@case "$*" in \
	  worker|scheduler) DATABASE_URL="$${WORKER_DATABASE_URL:?Cần export WORKER_DATABASE_URL}" "$(BIN_DIR)/$*" ;; \
	  dispatcher) DATABASE_URL="$${DISPATCHER_DATABASE_URL:?Cần export DISPATCHER_DATABASE_URL}" "$(BIN_DIR)/$*" ;; \
	  *) "$(BIN_DIR)/$*" ;; \
	esac

check: fmt-check vet test ## Kiểm tra format, go vet và test với race detector

fmt: ## Format source Go
	$(GOFMT) -w cmd internal migrations tests

fmt-check: ## Kiểm tra format, không sửa source
	@set -e; files="$$($(GOFMT) -l cmd internal migrations tests)"; \
	if [ -n "$$files" ]; then printf '%s\n' "$$files"; exit 1; fi

vet: ## Phân tích tĩnh Go
	$(GO) vet ./...

test: ## Chạy Go tests; integration đầy đủ dùng make integration
	CGO_ENABLED=1 $(GO) test -race -count=1 ./...

integration: ## Chạy integration trên PostgreSQL/Redis fixture cô lập
	bash scripts/test-g01.sh

test-g03: ## Build FE trường và kiểm tra G03 + G02 bằng Chrome/Go fixture
	bash scripts/test-g03.sh

test-g04: ## Build FE trường và kiểm tra G04 + G03 + G02 bằng Chrome/Go/S3 fixture
	bash scripts/test-g04.sh

test-g05: ## Build FE và nghiệm thu Assignment/Grade core với Chrome/Go/S3 fixture
	bash scripts/test-g05.sh

test-g06: ## Build FE và nghiệm thu ngân hàng câu hỏi với Chrome/Go/private S3
	bash scripts/test-g06.sh

test-g07: ## Build FE và kiểm tra bài thi, attempt, chấm/công bố, recovery với Chrome/Go
	bash scripts/test-g07.sh

test-g09: ## Kiểm tra điểm danh, calendar, thông báo và WebSocket với hồi quy
	bash scripts/test-g09.sh

test-g08: ## Kiểm tra sổ điểm, kết quả và tiến độ với Go/Chrome và hồi quy G02–G07
	bash scripts/test-g08.sh

test-g11: ## Kiểm learning evidence/plans/support/reassessment và hồi quy Go/Next
	bash scripts/test-g11.sh

test-g10: ## Kiểm tra AI/RAG/Study Coach, hồi quy và Chrome trên fixture riêng
	bash scripts/test-g10.sh

test-console: ## Build SaaS admin và kiểm tra Chrome với Go fixture cô lập
	bash scripts/test-console.sh

docker-build: ## Build image chứa toàn bộ backend binary
	docker build -t "$(IMAGE)" .

infra-up: ## Khởi động PostgreSQL và Redis local
	$(COMPOSE) up -d --wait postgres redis

start: ## Build và khởi động toàn bộ backend nghiệp vụ và quản trị SaaS
	$(COMPOSE) --profile app --profile control up -d --build $(APP_SERVICES) $(CONTROL_SERVICES)

up: ## Build và chạy API, worker, dispatcher, scheduler bằng Compose
	$(COMPOSE) --profile app up -d --build $(APP_SERVICES)

control-up: ## Build và chạy control API, provisioner bằng Compose
	$(COMPOSE) --profile control up -d --build $(CONTROL_SERVICES)

down: ## Dừng và gỡ container Compose, giữ volume dữ liệu
	$(COMPOSE) --profile app --profile control down

ps: ## Xem trạng thái dịch vụ Compose
	$(COMPOSE) --profile app --profile control ps

logs: ## Theo dõi log; có thể chọn SERVICES="api control"
	$(COMPOSE) --profile app --profile control logs --tail 100 -f $(SERVICES)

migrate: migrate-control ## Migration platform trước, sau đó từng tenant (host env)
	@$(MAKE) --no-print-directory migrate-tenants

migrate-control: build-estude ## Migration platform, cần export MIGRATION_DATABASE_URL
	@"$(BIN_DIR)/estude" migrate-control

migrate-tenants: build-estude ## Migration các tenant, cần export MIGRATION_DATABASE_URL
	@"$(BIN_DIR)/estude" migrate-tenants

setup-console: ## Bootstrap SaaS control local bằng helper hiện có
	python3 scripts/setup-console-local.py


test-g12: ## Kiểm dashboard/phụ huynh/branding/SaaS jobs và hồi quy Go/Next
	bash scripts/test-g12.sh
