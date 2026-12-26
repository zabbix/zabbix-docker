# =========================
# Zabbix images build + run helper (bake v3-phase)
# =========================
.DEFAULT_GOAL := up

COMPOSE_PROFILES ?=

# Container runtime defaults. Override when both Docker and Podman are installed:
#   make CONTAINER=podman up
#   make CONTAINER=docker up
# If CONTAINER is empty, prefer Docker and fall back to Podman.
CONTAINER ?=

ifeq ($(strip $(CONTAINER)),)
  override CONTAINER := $(shell if command -v docker >/dev/null 2>&1; then printf 'docker'; elif command -v podman >/dev/null 2>&1; then printf 'podman'; fi)
endif

# Keep help/print-vars usable on systems without either runtime; real targets will
# fail with a normal "docker: command not found" style error.
ifeq ($(strip $(CONTAINER)),)
  override CONTAINER := docker
endif

# -------- User-facing knobs (override via CLI) --------
OS ?= alpine
DB ?= mysql
ZBX_VERSION ?= 8.0
GIT_BRANCH ?=
# MCP server has its own release cycle, so it is pinned separately
MCP_SERVER_VERSION ?=

# Zabbix Bridge Adapter is built from a separate, non-public source tree.
BRIDGE_ADAPTER_SOURCES ?= bridge_adapter_sources

# Remote defaults (Official image registry)
REMOTE_IMAGE_PREFIX ?= zabbix/
REMOTE_ZBX_TAG ?= $(OS)-$(ZBX_VERSION)-latest

# Local defaults (what bake builds)
LOCAL_IMAGE_PREFIX ?=
LOCAL_ZBX_TAG ?= $(OS)-$(ZBX_VERSION)-local
ZBX_IMAGE_PREFIX ?= zabbix-

# Optional multi-arch platforms: "linux/amd64,linux/arm64"
PLATFORMS ?=

# ---- Base images per OS ----
ALPINE_BASE_IMAGE ?= alpine:3.25
CENTOS_BASE_IMAGE ?= quay.io/centos/centos:stream10-minimal
OL_BASE_IMAGE ?= container-registry.oracle.com/os/oraclelinux:10-slim
UBUNTU_BASE_IMAGE ?= ubuntu:resolute
RHEL_BASE_IMAGE ?= registry.access.redhat.com/ubi10/ubi-minimal:10.3

# Auto-select base image by OS (unless explicitly overridden)
ifeq ($(origin OS_BASE_IMAGE), undefined)
  ifeq ($(OS),alpine)
        OS_BASE_IMAGE := $(ALPINE_BASE_IMAGE)
  else ifeq ($(OS),centos)
        OS_BASE_IMAGE := $(CENTOS_BASE_IMAGE)
  else ifeq ($(OS),ol)
        OS_BASE_IMAGE := $(OL_BASE_IMAGE)
  else ifeq ($(OS),ubuntu)
        OS_BASE_IMAGE := $(UBUNTU_BASE_IMAGE)
  else ifeq ($(OS),rhel)
        OS_BASE_IMAGE := $(RHEL_BASE_IMAGE)
  else
        $(error Unsupported OS: $(OS))
  endif
endif

# Compose / bake / image commands
COMPOSE ?= $(CONTAINER) compose
BAKE ?= $(CONTAINER) buildx bake --provenance=false
IMAGE ?= $(CONTAINER) image
ENV_FILE ?= .env

# -------- Bake group names (as in docker-bake.hcl) --------
BAKE_BASE_GROUP              := base
BAKE_BUILDERS_COMMON_GROUP   := builder-common
BAKE_BUILDERS_MYSQL_GROUP    := builder-mysql
BAKE_BUILDERS_PGSQL_GROUP    := builder-pgsql
BAKE_BUILDERS_SQLITE3_GROUP  := builder-sqlite3

BAKE_RUNTIME_MYSQL_ALL       := runtime-mysql-all
BAKE_RUNTIME_MYSQL_MINIMAL   := runtime-mysql-minimal
BAKE_RUNTIME_PGSQL_ALL       := runtime-pgsql-all
BAKE_RUNTIME_PGSQL_MINIMAL   := runtime-pgsql-minimal
BAKE_RUNTIME_SQLITE3         := runtime-sqlite3

# Export for sub-make / shells
export OS DB MAJOR_VERSION ZBX_VERSION GIT_BRANCH MCP_SERVER_VERSION OS_BASE_IMAGE PLATFORMS
export LOCAL_IMAGE_PREFIX LOCAL_ZBX_TAG REMOTE_IMAGE_PREFIX REMOTE_ZBX_TAG ZBX_IMAGE_PREFIX
export COMPOSE_PROFILES CONTAINER

# Pick compose file based on DB
ifeq ($(DB),mysql)
  COMPOSE_FILE := compose.yaml
else ifeq ($(DB),pgsql)
  COMPOSE_FILE := compose_pgsql.yaml
else
  COMPOSE_FILE := compose.yaml
endif

define compose_env
OS="$(OS)" DB="$(DB)" ZBX_IMAGE_TAG="$(1)" ZBX_IMAGE_REGISTRY="$(2)" ZBX_IMAGE_NAMESPACE="" $(COMPOSE) -f "$(COMPOSE_FILE)" --env-file "$(ENV_FILE)"
endef

# Bake env passthrough (match docker-bake.hcl variable names!)
define bake_env
OS="$(OS)" \
ZBX_VERSION="$(ZBX_VERSION)" \
GIT_BRANCH="$(GIT_BRANCH)" \
MCP_SERVER_VERSION="$(MCP_SERVER_VERSION)" \
OS_BASE_IMAGE="$(OS_BASE_IMAGE)" \
ZBX_IMAGE_TAG="$(LOCAL_ZBX_TAG)" \
PLATFORMS="$(PLATFORMS)" \
ZBX_IMAGE_NAMESPACE="$(LOCAL_IMAGE_PREFIX)" \
$(BAKE)
endef

define bridge_adapter_bake_env
BRIDGE_ADAPTER_SOURCES="$(BRIDGE_ADAPTER_SOURCES)" \
$(bake_env) \
  --allow "fs.read=$(BRIDGE_ADAPTER_SOURCES)"
endef

# Choose runtime groups by DB
ifeq ($(DB),mysql)
  BAKE_RUNTIME_ALL_GROUP     := $(BAKE_RUNTIME_MYSQL_ALL)
  BAKE_RUNTIME_MINIMAL_GROUP := $(BAKE_RUNTIME_MYSQL_MINIMAL)
  BAKE_BUILDERS_GROUP        := $(BAKE_BUILDERS_MYSQL_GROUP)
else ifeq ($(DB),pgsql)
  BAKE_RUNTIME_ALL_GROUP     := $(BAKE_RUNTIME_PGSQL_ALL)
  BAKE_RUNTIME_MINIMAL_GROUP := $(BAKE_RUNTIME_PGSQL_MINIMAL)
  BAKE_BUILDERS_GROUP        := $(BAKE_BUILDERS_PGSQL_GROUP)
else ifeq ($(DB),sqlite3)
  BAKE_BUILDERS_GROUP        := $(BAKE_BUILDERS_SQLITE3_GROUP)
  BAKE_RUNTIME_ALL_GROUP     := $(BAKE_RUNTIME_SQLITE3)
  BAKE_RUNTIME_MINIMAL_GROUP := $(BAKE_RUNTIME_SQLITE3)
endif

# ---- Guards ----
check-rhel-host:
	@if [ "$(OS)" = "rhel" ]; then \
	  if [ -r /etc/os-release ]; then \
	    . /etc/os-release; HOST_ID="$$ID"; \
	  else \
	    HOST_ID="$$(uname -s | tr A-Z a-z)"; \
	  fi; \
	  if [ "$$HOST_ID" != "rhel" ]; then \
	    echo "ERROR: Refusing to build Red Hat images on host '$$HOST_ID'."; \
	    echo "This build requires RHEL subscription repositories. Run the build on a Red Hat host."; \
	    exit 1; \
	  fi; \
	fi

# -------- Targets --------
DIRECT_BAKE_TARGETS := base \
	builders-common builders-mysql builders-pgsql builders-sqlite3 \
	runtime-mysql-all runtime-mysql-minimal runtime-pgsql-all runtime-pgsql-minimal runtime-sqlite3

.PHONY: help print-vars \
	$(DIRECT_BAKE_TARGETS) builders \
	runtime-all runtime-minimal runtime \
	build build-all bridge-adapter \
	up up-local down restart logs ps \
	bake-target clean \
	check-bake

BAKE_MAKE_TARGETS := $(DIRECT_BAKE_TARGETS) builders runtime-all runtime-minimal bake-target

$(BAKE_MAKE_TARGETS): check-bake

help:
	@echo "Usage:"
	@echo "  make base                       # build build-base"
	@echo "  make builders-common            # build database-independent components"
	@echo "  make builders                    # build common + DB=$(DB) builders (mysql/pgsql/sqlite3)"
	@echo "  make runtime-minimal             # build the minimal runtime group for DB"
	@echo "  make runtime-all                 # build the full runtime group for DB"
	@echo "  make build                       # base + builders + minimal runtime group"
	@echo "  make build-all                   # base + builders + full runtime group"
	@echo "  make bake-target TARGET=server-mysql   # build a single bake target by name"
	@echo "  make bridge-adapter                  # build distroless from bridge_adapter_sources"
	@echo "  make bridge-adapter TARGET=rhel      # build RHEL from bridge_adapter_sources"
	@echo ""
	@echo "Compose:"
	@echo "  make up                          # auto-detect Docker/Podman, then pull+up using REMOTE_* images"
	@echo "  make up-local                    # build (minimal) then up using LOCAL_* images"
	@echo "  make pull                        # pull images using REMOTE_* names and tags"
	@echo ""
	@echo "Common overrides:"
	@echo "  make up CONTAINER=podman           # use Podman instead of Docker"
	@echo "  make up CONTAINER=docker            # use Docker explicitly"
	@echo "  make build CONTAINER=docker         # build targets require Docker Buildx bake"
	@echo "  make build DB=mysql"
	@echo "  make build DB=pgsql"
	@echo "  make build DB=sqlite3"
	@echo "  make builders GIT_BRANCH=feature/custom-branch"
	@echo "  make builders MCP_SERVER_VERSION=8.0.1"
	@echo "  make build OS=ubuntu OS_BASE_IMAGE=ubuntu:resolute"
	@echo "  make build PLATFORMS=linux/amd64,linux/arm64"
	@echo "  make build LOCAL_IMAGE_PREFIX=ghcr.io/zabbix/"
	@echo ""
	@echo "Current config:"
	@$(MAKE) --no-print-directory print-vars

print-vars:
	@echo "CONTAINER=$(CONTAINER)"
	@echo "COMPOSE=$(COMPOSE)"
	@echo "BAKE=$(BAKE)"
	@echo "IMAGE=$(IMAGE)"
	@echo "OS=$(OS)"
	@echo "OS_BASE_IMAGE=$(OS_BASE_IMAGE)"
	@echo "DB=$(DB)"
	@echo "MAJOR_VERSION=$(MAJOR_VERSION)"
	@echo "ZBX_VERSION=$(ZBX_VERSION)"
	@echo "GIT_BRANCH=$(GIT_BRANCH)"
	@echo "MCP_SERVER_VERSION=$(MCP_SERVER_VERSION)"
	@echo "LOCAL_ZBX_TAG=$(LOCAL_ZBX_TAG)"
	@echo "LOCAL_IMAGE_PREFIX=$(LOCAL_IMAGE_PREFIX)"
	@echo "PLATFORMS=$(PLATFORMS)"
	@echo "BRIDGE_ADAPTER_SOURCES=$(BRIDGE_ADAPTER_SOURCES)"
	@echo "ENV_FILE=$(ENV_FILE)"
	@echo "COMPOSE_FILE=$(COMPOSE_FILE)"
	@echo "BAKE_BUILDERS_GROUP=$(BAKE_BUILDERS_GROUP)"
	@echo "BAKE_RUNTIME_MINIMAL_GROUP=$(BAKE_RUNTIME_MINIMAL_GROUP)"
	@echo "BAKE_RUNTIME_ALL_GROUP=$(BAKE_RUNTIME_ALL_GROUP)"

check-bake:
	@case "$(strip $(BAKE))" in \
	  "podman buildx bake"*) \
	    echo "ERROR: Podman does not support 'buildx bake'."; \
	    echo "Build targets use docker-bake.hcl and require Docker Buildx bake."; \
	    echo "Use CONTAINER=docker for build targets, or override BAKE with a compatible bake command."; \
	    exit 1; \
	    ;; \
	esac

# ---- Bake groups ----
base: DIRECT_BAKE_GROUP = $(BAKE_BASE_GROUP)
builders-common: DIRECT_BAKE_GROUP = $(BAKE_BUILDERS_COMMON_GROUP)
builders-mysql: DIRECT_BAKE_GROUP = $(BAKE_BUILDERS_MYSQL_GROUP)
builders-pgsql: DIRECT_BAKE_GROUP = $(BAKE_BUILDERS_PGSQL_GROUP)
builders-sqlite3: DIRECT_BAKE_GROUP = $(BAKE_BUILDERS_SQLITE3_GROUP)
runtime-mysql-all: DIRECT_BAKE_GROUP = $(BAKE_RUNTIME_MYSQL_ALL)
runtime-mysql-minimal: DIRECT_BAKE_GROUP = $(BAKE_RUNTIME_MYSQL_MINIMAL)
runtime-pgsql-all: DIRECT_BAKE_GROUP = $(BAKE_RUNTIME_PGSQL_ALL)
runtime-pgsql-minimal: DIRECT_BAKE_GROUP = $(BAKE_RUNTIME_PGSQL_MINIMAL)
runtime-sqlite3: DIRECT_BAKE_GROUP = $(BAKE_RUNTIME_SQLITE3)

$(DIRECT_BAKE_TARGETS): %: check-rhel-host
	@echo "==> Bake group: $(DIRECT_BAKE_GROUP) (OS=$(OS))"
	@$(bake_env) $(DIRECT_BAKE_GROUP)

builders: check-rhel-host
	@echo "==> Bake groups: $(BAKE_BUILDERS_COMMON_GROUP) + $(BAKE_BUILDERS_GROUP) (DB=$(DB), OS=$(OS))"
	@$(bake_env) $(BAKE_BUILDERS_COMMON_GROUP) $(BAKE_BUILDERS_GROUP)

runtime-all: check-rhel-host
	@if [ -z "$(BAKE_RUNTIME_ALL_GROUP)" ]; then \
	  echo "ERROR: runtime-all is not defined for DB=$(DB)."; \
	  exit 1; \
	fi
	@echo "==> Bake group: $(BAKE_RUNTIME_ALL_GROUP) (DB=$(DB), OS=$(OS))"
	@$(bake_env) $(BAKE_RUNTIME_ALL_GROUP)

runtime-minimal: check-rhel-host
	@if [ -z "$(BAKE_RUNTIME_MINIMAL_GROUP)" ]; then \
	  echo "ERROR: runtime-minimal is not defined for DB=$(DB)."; \
	  exit 1; \
	fi
	@echo "==> Bake group: $(BAKE_RUNTIME_MINIMAL_GROUP) (DB=$(DB), OS=$(OS))"
	@$(bake_env) $(BAKE_RUNTIME_MINIMAL_GROUP)

# Alias
runtime: runtime-minimal

# Convenience: full build
build: base
	@$(MAKE) --no-print-directory builders
	@$(MAKE) --no-print-directory runtime-minimal

build-all: base
	@$(MAKE) --no-print-directory builders
	@$(MAKE) --no-print-directory runtime-all

# Build Bridge Adapter from its separate private source tree.
bridge-adapter: TARGET ?= distroless
bridge-adapter: check-bake
	@case "$(TARGET)" in \
	  distroless) BAKE_TARGET="bridge-adapter" ;; \
	  rhel)       BAKE_TARGET="bridge-adapter-rhel" ;; \
	  *) \
	    echo "ERROR: Unsupported Bridge Adapter TARGET=$(TARGET)."; \
	    echo "Allowed values: distroless, rhel."; \
	    exit 1; \
	    ;; \
	esac; \
	echo "==> Bake target: $$BAKE_TARGET (sources=$(BRIDGE_ADAPTER_SOURCES))"; \
	$(bridge_adapter_bake_env) "$$BAKE_TARGET"

# Build a single bake target by name (not group)
bake-target: check-rhel-host
	@if [ -z "$(TARGET)" ]; then \
	  echo "ERROR: TARGET is required. Example: make bake-target TARGET=server-mysql"; \
	  exit 1; \
	fi
	@echo "==> Bake target: $(TARGET) (OS=$(OS), DB=$(DB), local tag=$(LOCAL_ZBX_TAG))"
	@$(bake_env) "$(TARGET)"

# ---- Compose helpers ----
up:
	@$(call compose_env,$(REMOTE_ZBX_TAG),$(REMOTE_IMAGE_PREFIX)) pull --ignore-pull-failures
	@$(call compose_env,$(REMOTE_ZBX_TAG),$(REMOTE_IMAGE_PREFIX)) up -d --pull always

up-local:
	@$(MAKE) --no-print-directory build
	@echo "==> up-local (local) tag=$(LOCAL_ZBX_TAG) prefix=$(LOCAL_IMAGE_PREFIX)"
	@$(call compose_env,$(LOCAL_ZBX_TAG),$(LOCAL_IMAGE_PREFIX)) up -d

# ---- Compose command sets ----
COMPOSE_CMDS := pull down ps logs config restart start stop
LOCAL_COMPOSE_CMDS := $(addprefix l-,$(filter-out pull,$(COMPOSE_CMDS)))

define compose_remote
    @$(call compose_env,$(REMOTE_ZBX_TAG),$(REMOTE_IMAGE_PREFIX)) $(1)
endef

define compose_local
    @$(call compose_env,$(LOCAL_ZBX_TAG),$(LOCAL_IMAGE_PREFIX)) $(1)
endef

.PHONY: $(COMPOSE_CMDS) $(LOCAL_COMPOSE_CMDS)

$(COMPOSE_CMDS):
	$(call compose_remote,$@ $(ARGS))

$(LOCAL_COMPOSE_CMDS): l-%:
	$(call compose_local,$* $(ARGS))

# ---- Cleanup ----
clean:
	@echo "==> Removing local images for OS=$(OS) tag=$(LOCAL_ZBX_TAG) (best-effort)"
	@$(IMAGE) rm -f \
	  "$(LOCAL_IMAGE_PREFIX)$(ZBX_IMAGE_PREFIX)build-base:$(LOCAL_ZBX_TAG)" \
	  "$(LOCAL_IMAGE_PREFIX)$(ZBX_IMAGE_PREFIX)build-common:$(LOCAL_ZBX_TAG)" \
	  "$(LOCAL_IMAGE_PREFIX)$(ZBX_IMAGE_PREFIX)build-mysql:$(LOCAL_ZBX_TAG)" \
	  "$(LOCAL_IMAGE_PREFIX)$(ZBX_IMAGE_PREFIX)build-pgsql:$(LOCAL_ZBX_TAG)" \
	  "$(LOCAL_IMAGE_PREFIX)$(ZBX_IMAGE_PREFIX)build-sqlite3:$(LOCAL_ZBX_TAG)" \
	  2>/dev/null || true
