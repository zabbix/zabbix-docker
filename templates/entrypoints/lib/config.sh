# shellcheck shell=bash

source "${ENTRYPOINT_LIBS}/logging.sh"
source "${ENTRYPOINT_LIBS}/format.sh"

# usage: file_env VAR [DEFAULT]
# as example: file_env 'MYSQL_PASSWORD' 'zabbix'
#    (will allow for "$MYSQL_PASSWORD_FILE" to fill in the value of "$MYSQL_PASSWORD" from a file)
# unsets the VAR_FILE afterwards and just leaving VAR
file_env() {
    local var="$1"
    local fileVar="${var}_FILE"
    local defaultValue="${2:-}"

    if [ "${!var:-}" ] && [ "${!fileVar:-}" ]; then
        error "**** Both variables $var and $fileVar are set (but are exclusive)"
    fi

    local val="$defaultValue"

    if [ "${!var:-}" ]; then
        val="${!var}"
        info "** Using ${var} variable from ENV"
    elif [ "${!fileVar:-}" ]; then
        if [ ! -f "${!fileVar}" ]; then
            error "**** Secret file \"${!fileVar}\" is not found"
        fi
        val="$(< "${!fileVar}")"
        info "** Using ${var} variable from secret file"
    fi
    export "$var"="$val"
    unset "$fileVar"
}

set_frontend_db_tls() {
    if [ "${ZBX_DB_ENCRYPTION:-}" != "true" ]; then
        return
    fi

    ZBX_DBTLSCONNECT=required
    if [ -n "${ZBX_DB_CA_FILE:-}" ]; then
        ZBX_DBTLSCONNECT=verify_ca

        if [ "${ZBX_DB_VERIFY_HOST:-}" = "true" ]; then
            ZBX_DBTLSCONNECT=verify_full
        fi
    fi

    ZBX_DBTLSCAFILE="${ZBX_DB_CA_FILE:-}"
    ZBX_DBTLSCERTFILE="${ZBX_DB_CERT_FILE:-}"
    ZBX_DBTLSKEYFILE="${ZBX_DB_KEY_FILE:-}"
}

is_masked_config_var() {
    local var_name="${1:-}"
    case "$var_name" in
        TLSPSKIdentity) return 0 ;;
        DBPassword) return 0 ;;
        *) return 1 ;;
    esac
}

update_config_var() {
    local config_path="${1:-}"
    local var_name="${2:-}"
    local var_value="${3:-}"
    local is_multiple="${4:-false}"
    local var_name_raw="$var_name"
    local var_value_raw="$var_value"
    local log_message

    [[ -f "$config_path" ]] || error "Missing configuration file: $config_path"

    if is_masked_config_var "$var_name" && [ -n "$var_value" ]; then
        log_message="** Updating $config_path parameter '$var_name': '****'. Enable DEBUG_MODE to view value..."
    else
        log_message="** Updating $config_path parameter '$var_name': '$var_value'..."
    fi

    # Remove configuration parameter definition in case of unset or empty parameter value
    if [ -z "$var_value" ]; then
        sed -i -e "/^${var_name}=/d" "$config_path"
        info "$log_message removed"
        return
    fi

    # Remove value from configuration parameter in case of set to double quoted parameter value
    if [[ "$var_value" == '""' ]]; then
        if grep -qE "^${var_name}=" "$config_path"; then
            sed -i -e "/^${var_name}=/s/=.*/=/" "$config_path"
        else
            sed -i -e "/^[#;] ${var_name}=/s/.*/&\n${var_name}=/" "$config_path"
        fi
        info "$log_message undefined"
        return
    fi

    # Escaping characters in parameter value and name
    var_value="$(escape_special_chars "$var_value")"
    var_name="$(escape_special_chars "$var_name")"

    local var_value_exact="${var_value_raw//$'\n'/}"
    if grep -Fxq -- "${var_name_raw}=${var_value_exact}" "$config_path"; then
        log_message="$log_message exists"
    elif grep -qE "^${var_name}=" "$config_path" && [ "$is_multiple" != "true" ]; then
        sed -i -e "/^${var_name}=/s/=.*/=${var_value}/" "$config_path"
        log_message="$log_message updated"
    elif [ "$(grep -Ec "^# ${var_name}=" "$config_path")" -gt 1 ]; then
        sed -i -e "/^[#;] ${var_name}=$/i\\${var_name}=${var_value}" "$config_path"
        log_message="$log_message added first occurrence"
    elif [ "$(grep -Ec "^[#;] ${var_name}=" "$config_path")" -gt 0 ]; then
        sed -i -e "/^[#;] ${var_name}=/s/.*/&\n${var_name}=${var_value}/" "$config_path"
        log_message="$log_message added"
    else
        printf '\n%s=%s\n' "$var_name_raw" "$var_value_raw" >> "$config_path"
        log_message="$log_message added at the end"
    fi

    info "$log_message"
}

update_config_run_user() {
    local config_path="${1:-}"
    local user

    if [ "$(id -u)" -eq 0 ]; then
        update_config_var "$config_path" "AllowRoot" "1"
    elif user="$(id -un 2>/dev/null)"; then
        update_config_var "$config_path" "User" "$user"
    else
        update_config_var "$config_path" "User" ""
    fi
}

update_config_multiple_var() {
    local config_path="${1:-}"
    local var_name="${2:-}"
    local var_value="${3:-}"
    local value

    var_value="${var_value%\"}"
    var_value="${var_value#\"}"

    local IFS=,
    read -r -a opt_list <<< "$var_value"

    for value in "${opt_list[@]}"; do
        [[ -n "$value" ]] || continue
        update_config_var "$config_path" "$var_name" "$value" true
    done
}

configure_item_key_rules() {
    local config_path="$1"
    local name env_name value rule
    local -a rules

    # Leave user-provided or read-only rule files untouched when no rules are set
    [[ -n "${ZBX_DENYKEY:-}${ZBX_ALLOWKEY:-}" ]] || return 0

    [[ -f "$config_path" ]] || error "Missing configuration file: $config_path"

    sed -i -e \
        '/^[[:space:]]*AllowKey[[:space:]]*=/d; /^[[:space:]]*DenyKey[[:space:]]*=/d' \
        "$config_path"

    for name in DenyKey AllowKey; do
        env_name="ZBX_${name^^}"
        value="${!env_name:-}"
        value="${value%\"}"
        value="${value#\"}"
        IFS=, read -r -a rules <<< "$value"

        for rule in "${rules[@]}"; do
            [ -z "$rule" ] || printf '%s=%s\n' "$name" "$rule" >> "$config_path"
        done
    done
}

file_process_from_env() {
    local dir_name="${1:-}"
    local config_path="${2:-}"
    local var_name="${3:-}"
    local file_name="${4:-}"
    local var_value="${5:-}"

    if [ -n "$var_value" ]; then
        file_name="${dir_name}/${var_name}"
        printf '%s' "$var_value" > "$file_name"
    elif [ -n "$file_name" ] && [[ "$file_name" != /* ]]; then
        file_name="${ZABBIX_USER_HOME_DIR}/enc/${file_name}"
    fi

    update_config_var "$config_path" "$var_name" "$file_name"

    # Remove variable with plain text data, for example ZBX_TLSCAFILE -> ZBX_TLSCA
    unset "${var_name%%FILE}"
}
