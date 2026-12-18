#!/bin/bash

# =================================================================
# 零一手记构建脚本
# =================================================================
# 功能：
# 1. 选择本地编译或交叉编译 linux/amd64
# 2. 输入版本号，按版本、发布日期和平台整理运行文件到 output/<包名>/
# 3. 生成 output/<包名>.tar.gz
#
# 注意：解压发布包，单独配置 MySQL，然后通过 ./start.sh 使用 nohup 启动。

set -euo pipefail

APP_NAME="zeroone"
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
OUTPUT_DIR="${SCRIPT_DIR}/output"
cd "${SCRIPT_DIR}"

echo "==============================================="
echo "零一手记构建（${APP_NAME}）"
echo "==============================================="

echo "请选择编译目标："
echo "1) 本地编译（当前平台）"
echo "2) 交叉编译 linux/amd64（用于部署到 Linux 服务器）"
read -r -p "请输入选项（默认 2）: " BUILD_TARGET
BUILD_TARGET="${BUILD_TARGET:-2}"

case "${BUILD_TARGET}" in
  1)
    TARGET_OS="$(go env GOOS)"
    TARGET_ARCH="$(go env GOARCH)"
    ;;
  2)
    TARGET_OS="linux"
    TARGET_ARCH="amd64"
    ;;
  *)
    echo "无效选项：${BUILD_TARGET}"
    exit 1
    ;;
esac

read -r -p "请输入版本号（例如 1.2 或 v1.2）: " VERSION
VERSION="${VERSION#v}"
if [[ ! "${VERSION}" =~ ^[0-9]+([.][0-9]+)*([-+][A-Za-z0-9]+([.-][A-Za-z0-9]+)*)?$ ]]; then
  echo "版本号无效，请使用 1.2、1.2.0 或 1.2.0-rc.1 等格式。"
  exit 1
fi

RELEASE_DATE="$(date +%Y-%m-%d)"
PACKAGE_DATE="${RELEASE_DATE//-/}"
PACKAGE_NAME="${APP_NAME}-v${VERSION}-${PACKAGE_DATE}-${TARGET_OS}-${TARGET_ARCH}"
RELEASE_DIR="${APP_NAME}_v${VERSION}"
PACKAGE_DIR="${OUTPUT_DIR}/${RELEASE_DIR}"
ARCHIVE_PATH="${OUTPUT_DIR}/${PACKAGE_NAME}.tar.gz"
if [ -e "${PACKAGE_DIR}" ] || [ -e "${ARCHIVE_PATH}" ]; then
  echo "该版本输出已存在：${PACKAGE_NAME}，请使用新版本号或先移走旧输出。"
  exit 1
fi

for resource in static templates config/config.example.yaml "config/${APP_NAME}.service" "config/${APP_NAME}.logrotate.example" start.sh upgrade.sh readme.md LICENSE SECURITY.md; do
  if [ ! -e "${SCRIPT_DIR}/${resource}" ]; then
    echo "缺少发布文件：${resource}"
    exit 1
  fi
done

mkdir -p "${OUTPUT_DIR}" "${SCRIPT_DIR}/temp/build"
WORK_DIR="$(mktemp -d "${SCRIPT_DIR}/temp/build/package.XXXXXX")"
trap 'rm -rf "${WORK_DIR}"' EXIT
STAGING_DIR="${WORK_DIR}/${RELEASE_DIR}"
mkdir -p "${STAGING_DIR}/bin" "${STAGING_DIR}/upload/images" \
  "${STAGING_DIR}/logs" "${STAGING_DIR}/backups"

echo "正在编译 ${TARGET_OS}/${TARGET_ARCH}，版本 v${VERSION}，发布日期 ${RELEASE_DATE} ..."
BUILD_INFO="-X main.releaseVersion=v${VERSION} -X main.releaseDate=${RELEASE_DATE}"
if [ "${BUILD_TARGET}" = "2" ]; then
  CGO_ENABLED=0 GOOS="${TARGET_OS}" GOARCH="${TARGET_ARCH}" \
    go build -trimpath -ldflags "${BUILD_INFO}" -o "${STAGING_DIR}/bin/${APP_NAME}" .
else
  go build -trimpath -ldflags "${BUILD_INFO}" -o "${STAGING_DIR}/bin/${APP_NAME}" .
fi

cp -R "${SCRIPT_DIR}/static" "${STAGING_DIR}/"
mkdir -p "${STAGING_DIR}/config"
cp "${SCRIPT_DIR}/config/config.example.yaml" "${STAGING_DIR}/config/"
cp "${STAGING_DIR}/config/config.example.yaml" "${STAGING_DIR}/config/config.yaml"
cp "${SCRIPT_DIR}/config/${APP_NAME}.service" "${STAGING_DIR}/config/"
cp "${SCRIPT_DIR}/config/${APP_NAME}.logrotate.example" "${STAGING_DIR}/config/"
mkdir -p "${STAGING_DIR}/templates"
for group in admin default; do
  cp -R "${SCRIPT_DIR}/templates/${group}" "${STAGING_DIR}/templates/"
done
cp "${SCRIPT_DIR}/start.sh" "${SCRIPT_DIR}/upgrade.sh" "${STAGING_DIR}/"
cp "${SCRIPT_DIR}/LICENSE" "${SCRIPT_DIR}/SECURITY.md" "${STAGING_DIR}/"
awk -v version="${VERSION}" 'NR == 1 { $0 = "# 零一手记 · ZeroOne v" version } { print }' \
  "${SCRIPT_DIR}/readme.md" > "${STAGING_DIR}/readme.md"
chmod 755 "${STAGING_DIR}/bin/${APP_NAME}" "${STAGING_DIR}/start.sh" "${STAGING_DIR}/upgrade.sh"
printf 'version=v%s\nrelease_date=%s\nplatform=%s/%s\n' \
  "${VERSION}" "${RELEASE_DATE}" "${TARGET_OS}" "${TARGET_ARCH}" \
  > "${STAGING_DIR}/VERSION"

echo "正在生成发布压缩包 ..."
COPYFILE_DISABLE=1 tar --exclude='.DS_Store' --exclude='._*' --exclude='home-welcome.jpg' \
  -czf "${WORK_DIR}/${PACKAGE_NAME}.tar.gz" -C "${WORK_DIR}" "${RELEASE_DIR}"
mv "${STAGING_DIR}" "${PACKAGE_DIR}"
mv "${WORK_DIR}/${PACKAGE_NAME}.tar.gz" "${ARCHIVE_PATH}"

echo "发布目录：${PACKAGE_DIR}"
echo "发布压缩包：${ARCHIVE_PATH}"
echo "部署时解压压缩包，单独配置 MySQL，修改 config/config.yaml，然后执行 ./start.sh。"
echo "默认使用 nohup；使用 systemd 时请先执行 ./start.sh systemd 查看迁移和安装说明。"
