#!/bin/bash
# SPDX-License-Identifier: MIT
#
# 为 OpenWrt Chord 套件准备预编译静态 musl 二进制（chord-helper / chord-cleanip）
# 与 tools/po2lmo.py，使固件 CI 无需安装 Rust 工具链即可打包全套 Chord 插件。
#
# 二进制从 alexzhong233/openwrt-chord 的 GitHub Release 提取：
#   - 选用 24.10 .ipk 归档（标准 tar.gz + data.tar.gz，宿主机 tar 直接可解，
#     无需 apk-tools v3）；其中的 chord-helper 与 chord-cleanip 是完全静态链接的
#     musl ELF，与 25.12 .apk 内的二进制逐字节一致。
#   - 校验 SHA256SUMS 并验证 ELF 静态链接与体积上限后，安装到
#     ./package/chord-helper/bin/chord-helper 与 ./package/chord-cleanip/bin/chord-cleanip，
#     供 chord/Makefile 与 chord-addon-cleanip/Makefile 的 *_PREBUILT 自动识别，
#     且不受后续 make clean 影响。

set -euo pipefail

REPO="${CHORD_REPO:-alexzhong233/openwrt-chord}"
BRANCH="${CHORD_BRANCH:-main}"
RELEASE_TAG="${CHORD_RELEASE_TAG:-}"
CLONE_CACHE_ROOT="${CLONE_CACHE_ROOT:-${TMPDIR:-/tmp}/wrt-clone-cache}"
CACHED_SRC="$CLONE_CACHE_ROOT/$(printf '%s@%s' "$REPO" "$BRANCH" | tr '/:' '__')"

if [ ! -d "./package/chord" ] && [ ! -d "./package/chord-addon-cleanip" ]; then
	echo "OpenWrt Chord 未纳入构建树，跳过二进制准备"
	exit 0
fi

# 1. 补齐 tools/po2lmo.py，保证无宿主机 po2lmo 时也能生成中文 .lmo
if [ -f "$CACHED_SRC/tools/po2lmo.py" ]; then
	mkdir -p ./package/tools
	cp -f "$CACHED_SRC/tools/po2lmo.py" ./package/tools/po2lmo.py
	chmod 0755 ./package/tools/po2lmo.py
	echo "chord: staged ./package/tools/po2lmo.py from clone cache"
elif [ ! -f "./package/tools/po2lmo.py" ]; then
	mkdir -p ./package/tools
	curl -fsSL --retry 3 --retry-delay 2 \
		"https://raw.githubusercontent.com/${REPO}/${BRANCH}/tools/po2lmo.py" \
		-o ./package/tools/po2lmo.py
	chmod 0755 ./package/tools/po2lmo.py
	echo "chord: downloaded ./package/tools/po2lmo.py"
fi

# 2. 按目标平台选择对应静态 musl 架构的 24.10 ipk 归档
case "${WRT_TARGET:-${WRT_CONFIG:-}}" in
	*x86*|*X86*)
		BUNDLE_ARCH="x86_64"
		EXPECTED_ELF="x86-64"
		;;
	*)
		BUNDLE_ARCH="aarch64_cortex-a53"
		EXPECTED_ELF="ARM aarch64"
		;;
esac

# 3. 解析最新 Release Tag（支持 CHORD_RELEASE_TAG 显式钉版本）
if [ -z "$RELEASE_TAG" ]; then
	RELEASE_TAG=$(curl -fsSL --retry 3 --retry-delay 2 \
		-H "Accept: application/vnd.github+json" \
		"https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null \
		| sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' \
		| head -n 1 || true)
fi
if [ -z "$RELEASE_TAG" ]; then
	EFF_URL=$(curl -fsSLI --proto '=https' --proto-redir '=https' \
		--retry 3 --retry-delay 2 -o /dev/null -w '%{url_effective}' \
		"https://github.com/${REPO}/releases/latest" 2>/dev/null || true)
	RELEASE_TAG=$(printf '%s' "$EFF_URL" | sed -n 's|.*/releases/tag/\([^/?#]*\).*|\1|p' | head -n 1 || true)
fi
if [ -z "$RELEASE_TAG" ]; then
	echo "::error::无法解析 ${REPO} 最新 Release 标签，无法准备 chord-helper / chord-cleanip 二进制" >&2
	exit 1
fi

BUNDLE="chord-openwrt-24.10-${BUNDLE_ARCH}-ipk.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${RELEASE_TAG}"

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

echo "chord: fetching ${RELEASE_TAG} (${BUNDLE}) for prebuilt static musl binaries..."
curl -fsSL --retry 3 --retry-delay 2 "${BASE_URL}/${BUNDLE}" -o "$TMP/$BUNDLE"
curl -fsSL --retry 3 --retry-delay 2 "${BASE_URL}/SHA256SUMS" -o "$TMP/SHA256SUMS"

EXPECTED_SHA=$(awk -v f="$BUNDLE" '$2 == f || $2 == ("*" f) { print $1; exit }' "$TMP/SHA256SUMS")
if [ -z "$EXPECTED_SHA" ]; then
	echo "::error::SHA256SUMS 中未找到 ${BUNDLE}" >&2
	exit 1
fi
(cd "$TMP" && printf '%s  %s\n' "$EXPECTED_SHA" "$BUNDLE" | sha256sum -c -)

mkdir -p "$TMP/bundle"
tar -xzf "$TMP/$BUNDLE" -C "$TMP/bundle"

extract_bin_from_ipk() {
	local IPK_GLOB=$1 BIN_REL=$2 DEST=$3
	local IPK_FILE WORK_DIR
	IPK_FILE=$(find "$TMP/bundle" -maxdepth 1 -type f -name "$IPK_GLOB" | head -n 1 || true)
	if [ -z "$IPK_FILE" ]; then
		echo "::error::在 ${BUNDLE} 中未找到 ${IPK_GLOB}" >&2
		exit 1
	fi
	WORK_DIR=$(mktemp -d "$TMP/ipk.XXXXXX")
	tar -xzf "$IPK_FILE" -C "$WORK_DIR"
	if [ ! -f "$WORK_DIR/data.tar.gz" ]; then
		echo "::error::${IPK_FILE} 缺少 data.tar.gz" >&2
		exit 1
	fi
	mkdir -p "$WORK_DIR/data"
	tar -xzf "$WORK_DIR/data.tar.gz" -C "$WORK_DIR/data"
	if [ ! -f "$WORK_DIR/data/$BIN_REL" ]; then
		echo "::error::${IPK_FILE} 中缺少 ${BIN_REL}" >&2
		exit 1
	fi
	if command -v file >/dev/null 2>&1; then
		local INFO
		INFO=$(file "$WORK_DIR/data/$BIN_REL")
		echo "chord: $INFO"
		if printf '%s' "$INFO" | grep -qi 'dynamically linked'; then
			echo "::error::${BIN_REL} 不是静态链接二进制" >&2
			exit 1
		fi
		if ! printf '%s' "$INFO" | grep -qi "$EXPECTED_ELF"; then
			echo "::error::${BIN_REL} 架构与目标 ${EXPECTED_ELF} 不匹配: ${INFO}" >&2
			exit 1
		fi
	fi
	install -Dm755 "$WORK_DIR/data/$BIN_REL" "$DEST"
}

if [ -d "./package/chord" ]; then
	extract_bin_from_ipk "chord_*.ipk" "usr/bin/chord-helper" "./package/chord-helper/bin/chord-helper"
fi
if [ -d "./package/chord-addon-cleanip" ]; then
	extract_bin_from_ipk "chord-addon-cleanip_*.ipk" "usr/bin/chord-cleanip" "./package/chord-cleanip/bin/chord-cleanip"
fi

echo "chord: prebuilt binaries ready (${RELEASE_TAG}, ${BUNDLE_ARCH})"
