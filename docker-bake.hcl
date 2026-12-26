// =========================
// docker-bake.hcl
// =========================

// ----- Variables -----
variable "OS" {
  type        = string
  default     = "alpine"
  description = "Base Operating System for building images. Allowed: alpine|centos|ol|ubuntu|rhel"
}

variable "ZBX_VERSION" {
  type        = string
  default     = "8.0"
  description = "Zabbix version used for build metadata and image layout"
}

variable "GIT_BRANCH" {
  type        = string
  default     = ""
  description = "Optional Git branch or tag passed to builder Dockerfiles"
}

variable "MCP_SERVER_VERSION" {
  type        = string
  default     = ""
  description = "Optional Git branch or tag of the MCP server, which has its own release cycle"
}

variable "OS_BASE_IMAGE" {
  type        = string
  default     = ""
  description = "Optional override for the base image declared in each Dockerfile"
}

variable "ENTRYPOINT_BUILD_IMAGE" {
  type        = string
  default     = "golang:1.27.5-alpine"
  description = "Go image used to build the Zabbix SNMP traps entrypoint"
}

variable "ZBX_IMAGE_TAG" {
  type        = string
  default     = "${OS}-${ZBX_VERSION}-local"
  description = "Image tag for all images. For example, \"alpine-8.0-local\""
}

variable "PLATFORMS" {
  type        = string
  default     = ""
  description = "Target platform list. For example, \"linux/amd64,linux/arm64\""
}

variable "ZBX_IMAGE_NAMESPACE" {
  type        = string
  default     = ""
  description = "Zabbix registry and namespace. For example \"zabbix/\""
}

variable "ZBX_IMAGE_PREFIX" {
  type        = string
  default     = "zabbix-"
  description = "Prefix for Zabbix images"
}

variable "BRIDGE_ADAPTER_SOURCES" {
  type        = string
  default     = "bridge_adapter_sources"
  description = "Path to the private Zabbix Bridge Adapter source tree"
}

// ----- Groups -----
group "base" {
  targets = ["build-base"]
}

group "builder-mysql" {
  targets = ["build-mysql"]
}

group "builder-common" {
  targets = ["build-common"]
}

group "builder-pgsql" {
  targets = ["build-pgsql"]
}

group "builder-sqlite3" {
  targets = ["build-sqlite3"]
}

group "runtime-mysql-all" {
  targets = concat([
    "agent",
    "agent2",
    "java-gateway",
    "web-service",
    "server-mysql",
    "web-nginx-mysql",
    "proxy-mysql",
    "snmptraps",
    "mcp-server",
  ], OS == "rhel" ? [] : ["web-apache-mysql"])
}

group "runtime-pgsql-all" {
  targets = concat([
    "agent",
    "agent2",
    "java-gateway",
    "web-service",
    "server-pgsql",
    "web-nginx-pgsql",
    "snmptraps",
    "mcp-server",
  ], OS == "rhel" ? [] : ["web-apache-pgsql"])
}

group "runtime-mysql-minimal" {
  targets = [
    "agent",
    "server-mysql",
    "web-nginx-mysql",
  ]
}

group "runtime-pgsql-minimal" {
  targets = [
    "agent",
    "server-pgsql",
    "web-nginx-pgsql",
  ]
}

group "runtime-mysql-apache" {
  targets = [
    "agent",
    "server-mysql",
    "web-apache-mysql",
  ]
}

group "runtime-pgsql-apache" {
  targets = [
    "agent",
    "server-pgsql",
    "web-apache-pgsql",
  ]
}

group "runtime-sqlite3" {
  targets = [
    "agent",
    "proxy-sqlite3",
  ]
}

group "default" {
  targets = ["base"]
}

// ----- Common templates -----
target "_common" {
  args = {
    OS_BASE_IMAGE         = notequal(OS_BASE_IMAGE, "") ? OS_BASE_IMAGE : null
    ZBX_VERSION           = notequal(ZBX_VERSION, "8.0") ? ZBX_VERSION : null
    BUILDKIT_INLINE_CACHE = "1"
  }

  platforms = notequal(PLATFORMS, "") ? split(",", replace(PLATFORMS, " ", "")) : null
}

target "_builder_common" {
  inherits   = ["_common"]
  dockerfile = "Dockerfile"

  contexts = {
    config_templates = "templates/config"
    patches          = "templates/patches"
    sbom             = "templates/sbom"
    sources          = "sources"
  }

  args = {
    BUILD_BASE_IMAGE   = "${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}build-base:${ZBX_IMAGE_TAG}"
    GIT_BRANCH         = notequal(GIT_BRANCH, "") ? GIT_BRANCH : null
    MCP_SERVER_VERSION = notequal(MCP_SERVER_VERSION, "") ? MCP_SERVER_VERSION : null
  }
}

target "_runtime_common" {
  inherits = ["_common"]

  contexts = {
    entrypoints = "templates/entrypoints"
  }
}

target "_runtime_build_common" {
  inherits   = ["_runtime_common"]
  depends_on = ["build-common"]

  contexts = {
    builder = "target:build-common"
  }

  args = {
    BUILD_BASE_IMAGE = "${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}build-common:${ZBX_IMAGE_TAG}"
  }
}

target "_runtime_mysql" {
  inherits   = ["_runtime_common"]
  depends_on = ["build-mysql"]

  contexts = {
    builder     = "target:build-mysql"
  }
}

target "_runtime_pgsql" {
  inherits   = ["_runtime_common"]
  depends_on = ["build-pgsql"]

  contexts = {
    builder     = "target:build-pgsql"
  }
}

target "_runtime_nodb" {
  inherits = ["_common"]
}

target "_bridge_adapter_common" {
  context = "Dockerfiles/bridge-adapter"

  contexts = {
    bridge_adapter_sources = BRIDGE_ADAPTER_SOURCES
    config_templates        = "templates/config"
    entrypoints             = "templates/entrypoints"
  }

  args = {
    BUILDKIT_INLINE_CACHE = "1"
    ZBX_VERSION          = notequal(ZBX_VERSION, "8.0") ? ZBX_VERSION : null
  }

  platforms = notequal(PLATFORMS, "") ? split(",", replace(PLATFORMS, " ", "")) : null
}

// =========================
// Phase 1: build-base
// =========================
target "build-base" {
  description = "Zabbix build base image contains all required packages to build Zabbix images"
  inherits    = ["_common"]
  context     = "Dockerfiles/build-base/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}build-base:${ZBX_IMAGE_TAG}"]
}

// =========================
// Phase 2: component builders
// =========================
target "build-common" {
  description = "Zabbix build base for database-independent images"
  inherits    = ["_builder_common"]
  depends_on  = ["build-base"]
  context     = "Dockerfiles/build-common/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}build-common:${ZBX_IMAGE_TAG}"]
}

target "build-mysql" {
  description = "Zabbix build base for MySQL based images"
  inherits    = ["_builder_common"]
  depends_on  = ["build-base"]
  context     = "Dockerfiles/build-mysql/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}build-mysql:${ZBX_IMAGE_TAG}"]
}

target "build-pgsql" {
  description = "Zabbix build base for PostgreSQL based images"
  inherits    = ["_builder_common"]
  depends_on  = ["build-base"]
  context     = "Dockerfiles/build-pgsql/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}build-pgsql:${ZBX_IMAGE_TAG}"]
}

target "build-sqlite3" {
  description = "Zabbix build base for SQLite3 based images"
  inherits    = ["_builder_common"]
  depends_on  = ["build-base"]
  context     = "Dockerfiles/build-sqlite3/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}build-sqlite3:${ZBX_IMAGE_TAG}"]
}

// =========================
// Phase 3: runtime images
// =========================
target "agent" {
  description = "Zabbix agent is deployed on a monitoring target to actively monitor local resources and applications"
  inherits    = ["_runtime_build_common"]
  context     = "Dockerfiles/agent/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}agent:${ZBX_IMAGE_TAG}"]
}

target "agent2" {
  description = "Zabbix agent 2 is deployed on a monitoring target to actively monitor local resources and applications"
  inherits    = ["_runtime_build_common"]
  context     = "Dockerfiles/agent2/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}agent2:${ZBX_IMAGE_TAG}"]
}

target "java-gateway" {
  description = "Zabbix Java Gateway performs native support for monitoring JMX applications"
  inherits    = ["_runtime_build_common"]
  context     = "Dockerfiles/java-gateway/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}java-gateway:${ZBX_IMAGE_TAG}"]
}

target "web-service" {
  description = "Zabbix web service for performing various tasks using headless web browser"
  inherits    = ["_runtime_build_common"]
  context     = "Dockerfiles/web-service/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}web-service:${ZBX_IMAGE_TAG}"]
}

target "mcp-server" {
  description = "Zabbix MCP server speaks the Model Context Protocol (MCP) on one side and the Zabbix API on the other, so that an AI agent can work incidents in Zabbix"
  inherits    = ["_runtime_build_common"]
  context     = "Dockerfiles/mcp-server/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}mcp-server:${ZBX_IMAGE_TAG}"]
}

target "server-mysql" {
  description = "Zabbix server with MySQL database support"
  inherits    = ["_runtime_mysql"]
  context     = "Dockerfiles/server-mysql/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}server-mysql:${ZBX_IMAGE_TAG}"]
}

target "web-nginx-mysql" {
  description = "Zabbix web-interface based on Nginx web server with MySQL database support"
  inherits    = ["_runtime_build_common"]
  context     = "Dockerfiles/web-nginx-mysql/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}web-nginx-mysql:${ZBX_IMAGE_TAG}"]
}

target "web-apache-mysql" {
  description = "Zabbix web-interface based on Apache web server with MySQL database support"
  inherits    = ["_runtime_build_common"]
  context     = "Dockerfiles/web-apache-mysql/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}web-apache-mysql:${ZBX_IMAGE_TAG}"]
}

target "server-pgsql" {
  description = "Zabbix server with PostgreSQL database support"
  inherits    = ["_runtime_pgsql"]
  context     = "Dockerfiles/server-pgsql/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}server-pgsql:${ZBX_IMAGE_TAG}"]
}

target "web-nginx-pgsql" {
  description = "Zabbix web-interface based on Nginx web server with PostgreSQL database support"
  inherits    = ["_runtime_build_common"]
  context     = "Dockerfiles/web-nginx-pgsql/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}web-nginx-pgsql:${ZBX_IMAGE_TAG}"]
}

target "web-apache-pgsql" {
  description = "Zabbix web-interface based on Apache web server with PostgreSQL database support"
  inherits    = ["_runtime_build_common"]
  context     = "Dockerfiles/web-apache-pgsql/${OS}"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}web-apache-pgsql:${ZBX_IMAGE_TAG}"]
}

// =========================
// Runtime (fixed DB targets)
// =========================
target "proxy-mysql" {
  description = "Zabbix proxy with MySQL database support"
  inherits    = ["_runtime_common"]
  depends_on  = ["build-mysql"]
  context     = "Dockerfiles/proxy-mysql/${OS}"

  args = {
    BUILD_BASE_IMAGE = "${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}build-mysql:${ZBX_IMAGE_TAG}"
  }

  tags = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}proxy-mysql:${ZBX_IMAGE_TAG}"]
}

target "proxy-sqlite3" {
  description = "Zabbix proxy with SQLite3 database support"
  inherits    = ["_runtime_common"]
  depends_on  = ["build-sqlite3"]
  context     = "Dockerfiles/proxy-sqlite3/${OS}"

  args = {
    BUILD_BASE_IMAGE = "${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}build-sqlite3:${ZBX_IMAGE_TAG}"
  }

  tags = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}proxy-sqlite3:${ZBX_IMAGE_TAG}"]
}

// =========================
// Runtime (no build image dependency)
// =========================
target "snmptraps" {
  description = "Zabbix SNMP traps receiver"
  inherits    = ["_runtime_nodb"]
  context     = "Dockerfiles/snmptraps/${OS}"
  contexts = {
    config_templates = "templates/config/snmptraps"
    entrypoints      = "templates/entrypoints"
    scripts          = "templates/scripts/snmptraps"
  }
  args = {
    ENTRYPOINT_BUILD_IMAGE = ENTRYPOINT_BUILD_IMAGE
  }
  tags = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}snmptraps:${ZBX_IMAGE_TAG}"]
}

// =========================
// Zabbix Bridge Adapter
// =========================
target "bridge-adapter" {
  description = "Zabbix Bridge Adapter (distroless)"
  inherits    = ["_bridge_adapter_common"]
  dockerfile  = "distroless/Dockerfile"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}bridge-adapter:distroless-${ZBX_VERSION}-latest"]
}

target "bridge-adapter-rhel" {
  description = "Zabbix Bridge Adapter (Red Hat UBI Micro)"
  inherits    = ["_bridge_adapter_common"]
  dockerfile  = "rhel/Dockerfile"
  tags        = ["${ZBX_IMAGE_NAMESPACE}${ZBX_IMAGE_PREFIX}bridge-adapter:rhel-${ZBX_VERSION}-latest"]
}
