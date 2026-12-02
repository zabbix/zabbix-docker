# shellcheck shell=bash

source "${ENTRYPOINT_LIBS}/bootstrap.sh"
source "${ENTRYPOINT_LIBS}/openssl.sh"
source "${ENTRYPOINT_LIBS}/vault.sh"

# Internal directory for TLS related files, used when TLS*File specified as plain text values
readonly ZABBIX_INTERNAL_ENC_DIR="${ZABBIX_USER_HOME_DIR}/enc_internal"
# Directory for user-provided CA certificates
readonly ZABBIX_SSL_CA_DIR="${ZABBIX_USER_HOME_DIR}/ssl/ssl_ca"

server_config() {
    resolve_vault_token

    if [ -z "${ZBX_EXPORTFILESIZE:-}" ]; then
        unset ZBX_EXPORTDIR
    fi

    : "${ZBX_ENABLE_SNMP_TRAPS:=false}"
    [[ "${ZBX_ENABLE_SNMP_TRAPS,,}" == "true" ]] && export ZBX_STARTSNMPTRAPPER=1
    unset ZBX_ENABLE_SNMP_TRAPS

    update_config_multiple_var "${ZABBIX_CONF_DIR}/zabbix_server_modules.conf" "LoadModule" "${ZBX_LOADMODULE:-}"

    file_process_from_env "${ZABBIX_INTERNAL_ENC_DIR}" "ZBX_TLSCAFILE" "${ZBX_TLSCAFILE:-}" "${ZBX_TLSCA:-}"
    file_process_from_env "${ZABBIX_INTERNAL_ENC_DIR}" "ZBX_TLSCRLFILE" "${ZBX_TLSCRLFILE:-}" "${ZBX_TLSCRL:-}"
    file_process_from_env "${ZABBIX_INTERNAL_ENC_DIR}" "ZBX_TLSCERTFILE" "${ZBX_TLSCERTFILE:-}" "${ZBX_TLSCERT:-}"
    file_process_from_env "${ZABBIX_INTERNAL_ENC_DIR}" "ZBX_TLSKEYFILE" "${ZBX_TLSKEYFILE:-}" "${ZBX_TLSKEY:-}"

    if [ "${ZBX_AUTOHANODENAME:-}" == 'fqdn' ] && [ -z "${ZBX_HANODENAME:-}" ]; then
        ZBX_HANODENAME="$(hostname -f)"
        export ZBX_HANODENAME
    elif [ "${ZBX_AUTOHANODENAME:-}" == 'hostname' ] && [ -z "${ZBX_HANODENAME:-}" ]; then
        ZBX_HANODENAME="$(hostname)"
        export ZBX_HANODENAME
    fi
    unset ZBX_AUTOHANODENAME

    : "${ZBX_NODEADDRESSPORT:=10051}"
    if [ "${ZBX_AUTONODEADDRESS:-}" == 'fqdn' ] && [ -z "${ZBX_NODEADDRESS:-}" ]; then
        ZBX_NODEADDRESS="$(hostname -f):${ZBX_NODEADDRESSPORT}"
        export ZBX_NODEADDRESS
    elif [ "${ZBX_AUTONODEADDRESS:-}" == 'hostname' ] && [ -z "${ZBX_NODEADDRESS:-}" ]; then
        ZBX_NODEADDRESS="$(hostname):${ZBX_NODEADDRESSPORT}"
        export ZBX_NODEADDRESS
    fi
    unset ZBX_AUTONODEADDRESS

    configure_zabbix_user

    openssl_prepare_ca "${ZABBIX_SSL_CA_DIR}" "${ZBX_SSLCALOCATION}"
}
