#!/bin/bash
# 从发布目录使用 nohup 启动；MySQL、Nginx 和 systemd 由部署人员单独配置。
# 后台保存的 .runtime.json MySQL 配置由程序读取，优先于此脚本的 MYSQL_*。
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "${SCRIPT_DIR}"
BIN_PATH="${SCRIPT_DIR}/bin/zeroone"
ENV_FILE="${SCRIPT_DIR}/.service.env"
PID_FILE="${SCRIPT_DIR}/temp/run/app.pid"
LOG_FILE="${SCRIPT_DIR}/logs/app.log"
# Keep control of a process started by an older script until it is stopped.
if [[ ! -f "${PID_FILE}" && -f "${SCRIPT_DIR}/app.pid" ]]; then
  PID_FILE="${SCRIPT_DIR}/app.pid"
fi
ACTION="${1:-start}"
CONFIG_KEYS=(ADMIN_INIT_PASSWORD PORT MYSQL_HOST MYSQL_PORT MYSQL_USER
  MYSQL_PASSWORD MYSQL_DBNAME SMTP_HOST SMTP_PORT SMTP_USERNAME
  SMTP_PASSWORD SMTP_FROM SMTP_TLS TRUSTED_PROXIES)

fail() { echo "$*" >&2; exit 1; }

show_usage() {
  cat <<'EOF'
用法：./start.sh [start|restart|stop|status|logs|configure|systemd|run|check-permissions]
不传参数或传 start：以 nohup 启动。
systemd：显示服务模板位置和迁移步骤，不启动服务。
run：前台运行，供 systemd 的 ExecStart 使用。
check-permissions：使用服务运行账号执行，只检查权限，不启动服务。
EOF
}

show_systemd() {
  printf 'systemd 模板：%s/config/zeroone.service\n' "${SCRIPT_DIR}"
  cat <<'EOF'
模板默认使用 Linux 账号 zeroone 和目录 /opt/zeroone。
如果不同，请先修改模板中的 User、WorkingDirectory、ExecStart。
迁移前先备份数据库和应用数据，并核对新目录的配置、密钥、上传文件及运行账号权限。
如果由 root 解压，先把本次解压出的新版目录交给运行账号，再做权限预检：
  dir=/opt/zeroone_v1.2.9  # 改为本次实际解压的新版目录
  sudo chown -R zeroone: "$dir" &&
    sudo chmod u+rwx "$dir" &&
    sudo -u zeroone /bin/bash "$dir/start.sh" check-permissions
如果 User= 或 Group= 与默认值不同，请使用实际的运行账号和组。
预检通过后再迁移，迁移完成后再次预检，再切换服务。

在 Linux 服务器准备好新目录后：
  sudo install -m 644 /opt/zeroone/config/zeroone.service /etc/systemd/system/zeroone.service
  sudo systemd-analyze verify /etc/systemd/system/zeroone.service
  sudo systemctl daemon-reload
  # 仅从旧 systemd 服务升级时执行：如果当前服务叫 lingyi_notes.service，则用它替换 gin-blog.service。
  # 如果原服务用 nohup，由旧目录的 start.sh stop 停止。
  sudo systemctl stop gin-blog.service
  # 如果此前启动失败并触发重启次数限制，先执行：
  # sudo systemctl reset-failed zeroone.service
  sudo systemctl start zeroone.service
  sudo systemctl status zeroone.service --no-pager
  sudo journalctl -u zeroone.service -n 80 --no-pager

确认首页、后台登录及上传正常后，执行 sudo systemctl enable zeroone.service。
若旧服务原来开机启动，再对实际的旧服务执行 sudo systemctl disable。
交给 systemd 后，通过 systemctl 启停；不要再直接执行 ./start.sh 启动 nohup。
EOF
}

permission_error() {
  fail "权限预检失败：运行账号 $(id -un) 无法$1 $2。请核对 systemd 的 User=、部署路径及对应文件的所有权和权限。"
}

check_writable_dir() {
  local dir="$1"
  # Startup creates missing directories; check their nearest existing parent.
  while [[ ! -e "$dir" && ! -L "$dir" ]]; do dir="$(dirname -- "$dir")"; done
  [[ -d "$dir" && -x "$dir" && -w "$dir" ]] || permission_error '写入目录' "$dir"
}

check_permissions() {
  local file
  check_writable_dir "${SCRIPT_DIR}"
  check_writable_dir "${SCRIPT_DIR}/logs"
  check_writable_dir "${SCRIPT_DIR}/upload/images"
  check_writable_dir "${SCRIPT_DIR}/backups"
  if [[ "${ACTION}" != run ]]; then
    check_writable_dir "${SCRIPT_DIR}/temp/run"
  fi
  for file in "${SCRIPT_DIR}"/logs/{app,access,operation}.log; do
    if [[ -e "$file" || -L "$file" ]]; then
      [[ -f "$file" && -w "$file" ]] || permission_error '追加日志' "$file"
    fi
  done
  for file in "${ENV_FILE}" "${SCRIPT_DIR}"/{.app_keys,.jwt_secret,.admin_init_password,.runtime.json,config/config.yaml}; do
    if [[ -e "$file" || -L "$file" ]]; then
      [[ -f "$file" && -r "$file" ]] || permission_error '读取' "$file"
    fi
  done
}

load_config() {
  local key i
  local keys=() values=()
  for key in "${CONFIG_KEYS[@]}"; do
    if [[ "${!key+x}" == x ]]; then keys+=("${key}"); values+=("${!key}"); fi
  done
  if [[ -f "${ENV_FILE}" ]]; then source "${ENV_FILE}"; fi
  for ((i=0; i<${#keys[@]}; i++)); do
    printf -v "${keys[i]}" '%s' "${values[i]}"
  done
}

export_config() {
  local key
  for key in "${CONFIG_KEYS[@]}"; do
    if [[ "${!key+x}" == x ]]; then export "${key}"; fi
  done
}

prompt_secret() {
  local key="$1" label="$2" value
  if [[ -n "${!key:-}" ]]; then
    printf '%s' "${label}（回车保留当前值；输入不显示）: "
  else
    printf '%s' "${label}（必填；输入不显示）: "
  fi
  read -r -s value
  echo
  if [[ -n "${value}" ]]; then printf -v "${key}" '%s' "${value}"; fi
  [[ "${!key:-}" =~ [^[:space:]] ]] || fail "${label}不能为空。"
}

write_config() {
  local generated=false confirmation input_port tmp key
  if [[ -z "${ADMIN_INIT_PASSWORD:-}" && -f .admin_init_password ]]; then
    ADMIN_INIT_PASSWORD="$(cat .admin_init_password)"
  fi
  if [[ -z "${ADMIN_INIT_PASSWORD:-}" ]]; then
    ADMIN_INIT_PASSWORD="$(od -An -N18 -tx1 /dev/urandom | tr -d ' \n')"
    [[ "${ADMIN_INIT_PASSWORD}" =~ ^[0-9a-f]{36}$ ]] || fail "生成初始化密码失败。"
    generated=true
  fi
  PORT="${PORT:-8081}"
  # 普通首次启动直接保存默认值；只有 configure 才进行交互设置。
  if [[ "${ACTION}" == configure ]]; then
    prompt_secret ADMIN_INIT_PASSWORD "首次初始化管理员密码"
    printf '%s' "再次确认初始化密码（回车使用上一步的值；输入不显示）: "
    read -r -s confirmation
    echo
    [[ "${confirmation:-${ADMIN_INIT_PASSWORD}}" == "${ADMIN_INIT_PASSWORD}" ]] ||
      fail "两次密码不一致。"
    read -r -p "服务端口（回车使用 ${PORT}）: " input_port
    PORT="${input_port:-${PORT}}"
  fi
  [[ "${ADMIN_INIT_PASSWORD}" =~ [^[:space:]] ]] || fail "初始化密码不能为空。"
  [[ "${PORT}" =~ ^[0-9]{1,5}$ ]] && (( 10#${PORT} >= 1 && 10#${PORT} <= 65535 )) ||
    fail "端口必须为 1–65535。"
  umask 077
  tmp="$(mktemp "${ENV_FILE}.XXXXXX")"
  # Preserve legacy key assignments until the program imports them. No key
  # prompts or exports are needed; the program reads these literal assignments.
  if [[ ! -f "${SCRIPT_DIR}/.app_keys" && -f "${ENV_FILE}" ]]; then
    while IFS= read -r line || [[ -n "${line}" ]]; do
      case "${line}" in JWT_SECRET=*|MAIL_CONFIG_KEY=*) printf '%s\n' "${line}" >> "${tmp}" ;; esac
    done < "${ENV_FILE}"
  fi
  for key in "${CONFIG_KEYS[@]}"; do
    if [[ "${!key+x}" == x ]]; then printf '%s=%q\n' "${key}" "${!key}" >> "${tmp}"; fi
  done
  chmod 600 "${tmp}"
  mv -f "${tmp}" "${ENV_FILE}"
  if [[ "${generated}" == true ]]; then
    echo "初始化密码已保存到 .service.env 的 ADMIN_INIT_PASSWORD；首次登录前请在本机查看。"
  fi
}

read_pid() {
  [[ -f "${PID_FILE}" ]] || return 1
  IFS= read -r APP_PID < "${PID_FILE}" || true
  [[ "${APP_PID}" =~ ^[0-9]+$ && "${APP_PID}" -gt 1 ]] ||
    fail "${PID_FILE} 无效，请核查后移除该文件。"
}

check_pid_owner() {
  local actual command_line
  if [[ -e "/proc/${APP_PID}/exe" ]]; then
    actual="$(readlink "/proc/${APP_PID}/exe")"
    [[ "${actual}" == "${BIN_PATH}" || "${actual}" == "${BIN_PATH} (deleted)" ]] ||
      fail "${PID_FILE} 指向其他程序，未停止。请核查旧进程。"
  else
    command_line="$(ps -p "${APP_PID}" -o command=)"
    [[ "${command_line}" == "${BIN_PATH}" || "${command_line}" == "${BIN_PATH} "* ]] ||
      fail "${PID_FILE} 指向其他程序，未停止。请核查旧进程。"
  fi
}

stop_app() {
  local i
  if read_pid && kill -0 "${APP_PID}" 2>/dev/null; then
    check_pid_owner
    echo "正在停止 PID=${APP_PID} ..."
    kill -TERM "${APP_PID}"
    for ((i=0; i<20; i++)); do
      kill -0 "${APP_PID}" 2>/dev/null || break
      sleep 1
    done
    kill -0 "${APP_PID}" 2>/dev/null && fail "进程尚未退出，请检查日志后重试。"
  fi
  rm -f "${PID_FILE}"
}

start_app() {
  if read_pid && kill -0 "${APP_PID}" 2>/dev/null; then
    check_pid_owner
    echo "服务已运行：PID=${APP_PID}；重启请执行 ./start.sh restart"
    return
  fi
  rm -f "${PID_FILE}"
  export_config
  mkdir -p upload/images logs backups temp/run
  PID_FILE="${SCRIPT_DIR}/temp/run/app.pid"
  umask 077
  ZEROONE_LOG_NO_STDIO=1 nohup /bin/bash "${SCRIPT_DIR}/start.sh" run </dev/null >> "${LOG_FILE}" 2>&1 &
  APP_PID=$!
  printf '%s\n' "${APP_PID}" > "${PID_FILE}"
  sleep 2
  if ! kill -0 "${APP_PID}" 2>/dev/null; then
    rm -f "${PID_FILE}"
    tail -n 30 "${LOG_FILE}" >&2
    fail "启动失败，请查看 logs/app.log。"
  fi
  echo "已使用 nohup 后台启动：PID=${APP_PID}"
  echo "日志：tail -f logs/app.log；停止：./start.sh stop"
}

case "${ACTION}" in
  -h|--help|help) show_usage; exit 0 ;;
  systemd) show_systemd; exit 0 ;;
  check-permissions)
    check_permissions
    printf '权限预检通过（运行账号：%s）\n' "$(id -un)"
    exit 0
    ;;
  start|restart|stop|status|logs|configure|run) ;;
  *) show_usage >&2; exit 1 ;;
esac
if [[ "${ACTION}" == start ]]; then
  echo "当前为 nohup 启动模式；如果线上由 systemd 托管，请用 ./start.sh systemd 查看说明，再通过 systemctl 启停。"
fi
if [[ "${ACTION}" == stop ]]; then stop_app; echo "服务已停止。"; exit 0; fi
if [[ "${ACTION}" == logs ]]; then exec tail -n 80 -f "${LOG_FILE}"; fi
if [[ "${ACTION}" == status ]]; then
  if read_pid && kill -0 "${APP_PID}" 2>/dev/null; then
    check_pid_owner
    echo "服务正在运行：PID=${APP_PID}"
  else
    echo "服务未运行。"
    exit 1
  fi
  exit 0
fi
[[ -x "${BIN_PATH}" ]] || fail "缺少可执行文件 bin/zeroone，请先构建并使用匹配平台的发布包。"
check_permissions
load_config
if [[ "${ACTION}" == configure || ! -f "${ENV_FILE}" || -z "${ADMIN_INIT_PASSWORD:-}" ]]; then write_config; fi
if [[ "${ACTION}" == run ]]; then
  export_config
  exec "${BIN_PATH}"
fi
if [[ "${ACTION}" == restart || "${ACTION}" == configure ]]; then stop_app; fi
start_app
