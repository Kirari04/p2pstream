#!/usr/bin/env bash
set -Eeuo pipefail

readonly SERVICE_NAME="p2pstream-agent"
readonly CONFIG_DIR="${P2PSTREAM_CONFIG_DIR:-/etc/p2pstream}"
readonly INSTALL_PATH="${P2PSTREAM_INSTALL_PATH:-/usr/local/bin/p2pstream}"
readonly AGENT_INSTALL_ROOT="${P2PSTREAM_AGENT_INSTALL_ROOT:-/opt/p2pstream-agent}"
readonly SYSTEMD_DIR="${P2PSTREAM_SYSTEMD_DIR:-/etc/systemd/system}"
readonly SERVICE_FILE="${SYSTEMD_DIR}/${SERVICE_NAME}.service"
readonly SERVICE_DROPIN_DIR="${SERVICE_FILE}.d"
readonly AGENT_STATE_DIR="${P2PSTREAM_AGENT_STATE_DIR:-/var/lib/p2pstream-agent}"
readonly UPDATER_CONFIG_DIR="${P2PSTREAM_UPDATER_CONFIG_DIR:-/etc/p2pstream-updater}"
readonly UPDATER_STATE_DIR="${P2PSTREAM_UPDATER_STATE_DIR:-/var/lib/p2pstream-updater}"
readonly UPDATER_USER="p2pstream-updater"
readonly UPDATER_GROUP="p2pstream-updater"
readonly SERVICE_USER="p2pstream"
readonly SERVICE_GROUP="p2pstream"
readonly CONFIRM_VALUE="full-purge"

fail() {
  printf 'p2pstream agent uninstall failed: %s\n' "$*" >&2
  exit 1
}

warn() {
  printf 'warning: %s\n' "$*" >&2
}

info() {
  printf '%s\n' "$*"
}

require_local_pinned_uninstaller() {
  local source_path="${BASH_SOURCE[0]:-}"
  [[ "$source_path" == /* && -f "$source_path" && ! -L "$source_path" ]] \
    || fail "run a locally supplied, pinned uninstaller file by absolute path; piping remote code into root is forbidden"
}

is_dry_run() {
  [[ "${P2PSTREAM_UNINSTALL_DRY_RUN:-}" == "true" ]]
}

run_cmd() {
  if is_dry_run; then
    printf 'DRY RUN:'
    printf ' %q' "$@"
    printf '\n'
    return 0
  fi
  "$@"
}

run_cmd_tolerate() {
  if ! run_cmd "$@"; then
    warn "command failed and was skipped: $*"
  fi
}

require_confirmation() {
  if [[ "${P2PSTREAM_UNINSTALL_CONFIRM:-}" != "$CONFIRM_VALUE" ]]; then
    fail "set P2PSTREAM_UNINSTALL_CONFIRM=${CONFIRM_VALUE} to remove the agent service, config directory, binary, and service user"
  fi
}

require_linux() {
  [[ "$(uname -s)" == "Linux" ]] || fail "this uninstaller supports Linux only"
}

require_root_for_changes() {
  if ! is_dry_run && [[ "$(id -u)" != "0" ]]; then
    fail "run this uninstaller with sudo"
  fi
}

require_canonical_path() {
  local path="$1"
  [[ "$path" =~ ^(/[A-Za-z0-9._-]+)+$ && "$path/" != *"/../"* && "$path/" != *"/./"* ]] \
    || fail "refusing noncanonical absolute path: $path"
  case "$path" in
    /etc|/usr|/usr/local|/usr/local/bin|/lib|/bin|/opt|/home|/root|/var|/var/lib|/tmp|/run|/boot|/sys|/dev|/proc)
      fail "refusing unsafe path: $path" ;;
  esac
}

require_safe_config_dir() {
  case "$CONFIG_DIR" in
    ""|"/"|"/etc"|"/usr"|"/usr/local"|"/usr/local/bin")
      fail "refusing to remove unsafe P2PSTREAM_CONFIG_DIR: ${CONFIG_DIR}"
      ;;
  esac
}

require_safe_install_path() {
  case "$INSTALL_PATH" in
    ""|"/"|"/etc"|"/etc/p2pstream"|"/usr"|"/usr/local"|"/usr/local/bin")
      fail "refusing to remove unsafe P2PSTREAM_INSTALL_PATH: ${INSTALL_PATH}"
      ;;
  esac
}

require_safe_updater_paths() {
  local path
  for path in "$AGENT_INSTALL_ROOT" "$UPDATER_CONFIG_DIR" "$UPDATER_STATE_DIR"; do
    case "$path" in
      ""|"/"|"/etc"|"/opt"|"/usr"|"/usr/local"|"/usr/local/bin"|"/var"|"/var/lib")
        fail "refusing unsafe managed updater path: ${path}"
        ;;
    esac
  done
}

require_safe_state_dir() {
  [[ "$AGENT_STATE_DIR" =~ ^/[A-Za-z0-9._/-]+$ ]] \
    || fail "P2PSTREAM_AGENT_STATE_DIR must be an absolute path containing only letters, numbers, dots, underscores, dashes, and slashes"
  [[ "/${AGENT_STATE_DIR#/}/" != *"/../"* ]] \
    || fail "P2PSTREAM_AGENT_STATE_DIR must not contain a parent-directory segment"
  [[ "/${AGENT_STATE_DIR#/}/" != *"/./"* && "$AGENT_STATE_DIR" != *"//"* ]] \
    || fail "P2PSTREAM_AGENT_STATE_DIR must not contain dot or repeated-slash segments"
  case "$AGENT_STATE_DIR" in
    ""|"/"|"/var"|"/var/lib"|"/etc"|"/usr"|"/usr/local")
      fail "refusing to remove unsafe P2PSTREAM_AGENT_STATE_DIR: ${AGENT_STATE_DIR}"
      ;;
  esac
}

remove_file() {
  local path="$1"
  if [[ -e "$path" || -L "$path" ]]; then
    run_cmd rm -f -- "$path"
  else
    info "Already absent: ${path}"
  fi
}

remove_dir() {
  local path="$1"
  if [[ -d "$path" || -L "$path" ]]; then
    run_cmd rm -rf -- "$path"
  else
    info "Already absent: ${path}"
  fi
}

systemd_unit_known() {
  [[ -f "$SERVICE_FILE" ]] && return 0
  systemctl list-unit-files --no-legend "${SERVICE_NAME}.service" 2>/dev/null | grep -q "^${SERVICE_NAME}[.]service[[:space:]]"
}

stop_service() {
  if ! command -v systemctl >/dev/null 2>&1; then
    warn "systemctl not found; skipping systemd stop and disable"
    return
  fi

  if systemd_unit_known; then
    run_cmd_tolerate systemctl disable --now "$SERVICE_NAME"
  else
    info "Systemd unit is not registered: ${SERVICE_NAME}"
  fi

  local updater_unit
  for updater_unit in p2pstream-updater.timer p2pstream-updater-activate.path p2pstream-updater.service p2pstream-updater-activate.service; do
    if [[ -f "${SYSTEMD_DIR}/${updater_unit}" ]]; then
      run_cmd_tolerate systemctl disable --now "$updater_unit"
    fi
  done
}

reload_systemd() {
  if ! command -v systemctl >/dev/null 2>&1; then
    return
  fi

  run_cmd_tolerate systemctl daemon-reload
  run_cmd_tolerate systemctl reset-failed "$SERVICE_NAME"
  run_cmd_tolerate systemctl reset-failed p2pstream-updater.service p2pstream-updater-activate.service
}

delete_service_user() {
  if id -u "$UPDATER_USER" >/dev/null 2>&1; then
    run_cmd_tolerate userdel "$UPDATER_USER"
  else
    info "User is already absent: ${UPDATER_USER}"
  fi

  if getent group "$UPDATER_GROUP" >/dev/null 2>&1; then
    run_cmd_tolerate groupdel "$UPDATER_GROUP"
  else
    info "Group is already absent: ${UPDATER_GROUP}"
  fi

  if id -u "$SERVICE_USER" >/dev/null 2>&1; then
    run_cmd_tolerate userdel "$SERVICE_USER"
  else
    info "User is already absent: ${SERVICE_USER}"
  fi

  if getent group "$SERVICE_GROUP" >/dev/null 2>&1; then
    run_cmd_tolerate groupdel "$SERVICE_GROUP"
  else
    info "Group is already absent: ${SERVICE_GROUP}"
  fi
}

main() {
  require_local_pinned_uninstaller
  require_confirmation
  require_linux
  require_root_for_changes
  require_safe_config_dir
  require_safe_install_path
  require_safe_state_dir
  require_safe_updater_paths
  local path
  for path in "$CONFIG_DIR" "$INSTALL_PATH" "$AGENT_INSTALL_ROOT" "$UPDATER_CONFIG_DIR" "$UPDATER_STATE_DIR" "$AGENT_STATE_DIR" "$SYSTEMD_DIR"; do
    require_canonical_path "$path"
  done

  info "Uninstalling p2pstream agent with full purge."
  info "Service: ${SERVICE_NAME}"
  info "Service file: ${SERVICE_FILE}"
  info "Service drop-ins: ${SERVICE_DROPIN_DIR}"
  info "Config directory: ${CONFIG_DIR}"
  info "State directory: ${AGENT_STATE_DIR}"
  info "Binary: ${INSTALL_PATH}"
  if is_dry_run; then
    info "Dry run is enabled; no changes will be made."
  fi

  stop_service
  remove_file "$SERVICE_FILE"
  remove_dir "$SERVICE_DROPIN_DIR"
  remove_file "${SYSTEMD_DIR}/p2pstream-updater.service"
  remove_file "${SYSTEMD_DIR}/p2pstream-updater.timer"
  remove_file "${SYSTEMD_DIR}/p2pstream-updater-activate.service"
  remove_file "${SYSTEMD_DIR}/p2pstream-updater-activate.path"
  reload_systemd
  remove_dir "$CONFIG_DIR"
  remove_dir "$AGENT_STATE_DIR"
  remove_dir "$UPDATER_CONFIG_DIR"
  remove_dir "$UPDATER_STATE_DIR"
  remove_dir "$AGENT_INSTALL_ROOT"
  remove_file "$INSTALL_PATH"
  delete_service_user

  info "p2pstream agent uninstall finished."
  info "If the management UI still has this agent registered, delete or disable the agent record there as a separate step."
}

main "$@"
