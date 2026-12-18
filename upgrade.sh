#!/usr/bin/env bash
set -euo pipefail
umask 077

fail() { printf '升级准备失败：%s\n' "$*" >&2; exit 1; }
if [[ ${1:-} == --help || ${1:-} == -h ]]; then
  printf '%s\n' '用法：./upgrade.sh [旧部署目录]' '请从解压后的新版目录运行。省略旧目录时会提示输入。'
  exit 0
fi
[[ $# -le 1 ]] || fail '只接受一个旧部署目录。'

target="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
[[ -f "$target/VERSION" && -x "$target/bin/zeroone" && -f "$target/start.sh" && -d "$target/templates/default" ]] ||
  fail '请使用已解压的新版部署包里的 upgrade.sh。'
source_input="${1:-}"
if [[ -z "$source_input" ]]; then
  IFS= read -r -p '请输入旧版部署目录的路径（例如 /opt/zeroone）：' source_input || fail '未收到旧目录路径。'
fi
[[ -n "$source_input" && -d "$source_input" ]] || fail '旧目录不存在；请提供已解压并运行过的部署目录。'
source_dir="$(cd -- "$source_input" && pwd -P)"
[[ "$source_dir" != "$target" && "$source_dir" != / && "$target" != / &&
   "$source_dir" != "$target/"* && "$target" != "$source_dir/"* ]] ||
  fail '新旧目录必须不同，也不能互相包含。'
[[ -f "$source_dir/config/config.yaml" || -f "$source_dir/.runtime.json" || -f "$source_dir/.service.env" ]] ||
  fail '旧目录没有可识别的运行配置。'

files=(config/config.yaml .app_keys .jwt_secret .runtime.json .service.env upload backups)
selected=()
[[ -d "$target/config" && ! -L "$target/config" && ! -L "$source_dir/config" ]] || fail '配置目录无效或是符号链接。'
for rel in "${files[@]}"; do
  for root in "$source_dir" "$target"; do
    entry="$root/$rel"
    [[ ! -L "$entry" ]] || fail "$entry 是符号链接，请手动迁移。"
    [[ -e "$entry" ]] || continue
    case "$rel" in
      upload|backups)
        [[ -d "$entry" ]] || fail "$entry 应为目录。"
        unexpected="$(find "$entry" ! -type d ! -type f -print -quit)"
        [[ -z "$unexpected" ]] || fail "$entry 含符号链接或特殊文件，请手动迁移。"
        ;;
      *) [[ -f "$entry" ]] || fail "$entry 应为普通文件。" ;;
    esac
  done
  [[ ! -e "$source_dir/$rel" ]] || selected+=("$rel")
done
if [[ ! -f "$source_dir/.app_keys" ]]; then
  [[ ! -f "$target/.app_keys" ]] ||
    fail '旧目录缺少 .app_keys，但新版已经有密钥。如有原密钥请先恢复到旧目录，否则请核对旧版的密钥来源后使用尚未启动的新版目录。'
  printf '%s\n' '旧目录没有 .app_keys；如果旧版使用 systemd 注入的 MAIL_CONFIG_KEY 或 JWT_SECRET，请保留相同环境配置。' >&2
fi

if [[ $(id -u) == 0 ]]; then
  printf '%s\n' '当前以 root 执行；建议先把本次解压的新版目录交给 systemd 的运行账号，再用该账号重新执行本脚本。以 root 检查不能代替服务账号的权限预检。' >&2
fi
bash "$target/start.sh" check-permissions

printf '旧目录：%s\n新目录：%s\n将备份并替换：\n' "$source_dir" "$target"
printf '  %s\n' "${selected[@]}"
printf '%s\n' '请先备份 MySQL，停止旧服务或暂停写入，并确保新版服务尚未启动。'
printf '%s\n' '此操作会整体替换新版中列出的目录（包括 upload/），但会先备份它们。'
IFS= read -r -p '输入 yes 继续：' answer || fail '未确认，已取消。'
[[ "$answer" == yes ]] || fail '已取消，未改动文件。'

stage="$(mktemp -d "$target/.upgrade.XXXXXXXX")"
backup=''
applied=()
saved=()
committed=0
cleanup() {
  local code=$? rel
  trap - EXIT
  if [[ "$committed" == 0 ]]; then
    for rel in ${applied[@]+"${applied[@]}"}; do
      rm -rf -- "$target/$rel" || code=1
    done
    for rel in ${saved[@]+"${saved[@]}"}; do
      if [[ -e "$stage/before/$rel" ]]; then
        mv -- "$stage/before/$rel" "$target/$rel" || {
          printf '无法自动恢复 %s；暂存目录：%s，备份目录：%s\n' "$rel" "$stage" "$backup" >&2
          return 1
        }
      fi
    done
    printf '迁移未完成；已有备份目录（如有）：%s\n' "${backup:-无}" >&2
  fi
  rm -rf -- "$stage" || code=1
  exit "$code"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

backup="$(mktemp -d "$target/.zeroone-upgrade-backup.XXXXXXXX")"
mkdir -p "$stage/import/config" "$stage/before/config"
before=()
for rel in "${selected[@]}"; do
  cp -pR -P -- "$source_dir/$rel" "$stage/import/$rel"
  case "$rel" in
    upload|backups) chmod -R u+rwX,go-w "$stage/import/$rel" ;;
    *) chmod 600 "$stage/import/$rel" ;;
  esac
  [[ ! -e "$target/$rel" ]] || before+=("$rel")
done
if [[ -f "$source_dir/.app_keys" ]]; then
  cmp -s "$source_dir/.app_keys" "$stage/import/.app_keys" || fail '应用密钥复制校验失败。'
fi
COPYFILE_DISABLE=1 tar -czf "$backup/旧版运行文件.tar.gz" -C "$stage/import" "${selected[@]}"
if (( ${#before[@]} )); then
  COPYFILE_DISABLE=1 tar -czf "$backup/新版替换前文件.tar.gz" -C "$target" "${before[@]}"
fi

for rel in "${selected[@]}"; do
  if [[ -e "$target/$rel" ]]; then
    saved+=("$rel")
    mv -- "$target/$rel" "$stage/before/$rel"
  fi
  applied+=("$rel")
  mv -- "$stage/import/$rel" "$target/$rel"
done
bash "$target/start.sh" check-permissions
committed=1
printf '迁移完成。备份目录（含配置和密钥，请限制访问）：%s\n' "$backup"
if [[ $(id -u) == 0 ]]; then
  printf '%s\n' '本次以 root 迁移；切换前须以实际服务账号重新执行 ./start.sh check-permissions。' >&2
fi
printf '%s\n' '请按实际部署方式切换到新版目录并启动，然后验证首页、后台和旧图片。'
