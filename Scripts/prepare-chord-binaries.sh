#!/bin/bash
# SPDX-License-Identifier: MIT
#
# 从 Packages.sh 同源拉取的 OpenWrt Chord 源码树直接交叉编译静态 musl 二进制
# （chord-helper / chord-cleanip），并补齐 tools/po2lmo.py。
#
# 这样无需启用 OpenWrt 树内沉重的 Rust feed，也不依赖外部 Release 预编译包，
# 保证固件内的 Rust 二进制与 LuCI / 脚本 100% 同 commit、零版本漂移；
# 在 ubuntu-latest runner 上利用系统自带 rustup + cargo 现场交叉编译两个小工具
# 通常只需 40~60 秒。

set -euo pipefail

REPO="${CHORD_REPO:-alexzhong233/openwrt-chord}"
BRANCH="${CHORD_BRANCH:-main}"
HELPER_MAX_BYTES="${HELPER_MAX_BYTES:-3145728}"
CLONE_CACHE_ROOT="${CLONE_CACHE_ROOT:-${TMPDIR:-/tmp}/wrt-clone-cache}"
CACHED_SRC="$CLONE_CACHE_ROOT/$(printf '%s@%s' "$REPO" "$BRANCH" | tr '/:' '__')"

if [ ! -d "./package/chord" ] && [ ! -d "./package/chord-addon-cleanip" ]; then
	echo "OpenWrt Chord 未纳入构建树，跳过 Rust 二进制编译"
	exit 0
fi

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# 1. 优先复用 Packages.sh 同一步骤留下的克隆缓存，确保与固件内打包源码 100% 同 commit
if [ -f "$CACHED_SRC/chord-helper/Cargo.toml" ] && [ -f "$CACHED_SRC/chord-cleanip/Cargo.toml" ]; then
	SRC_TREE="$CACHED_SRC"
	echo "chord: reusing cloned source tree at $SRC_TREE"
else
	echo "chord: cloning https://github.com/${REPO}.git (${BRANCH}) for source build..."
	git clone --depth=1 --single-branch --branch "$BRANCH" \
		"https://github.com/${REPO}.git" "$TMP/openwrt-chord"
	SRC_TREE="$TMP/openwrt-chord"
fi

# 2. 补齐同源 tools/po2lmo.py，保证无宿主机 po2lmo 时也能生成中文 .lmo
if [ -f "$SRC_TREE/tools/po2lmo.py" ]; then
	mkdir -p ./package/tools
	cp -f "$SRC_TREE/tools/po2lmo.py" ./package/tools/po2lmo.py
	chmod 0755 ./package/tools/po2lmo.py
	echo "chord: staged ./package/tools/po2lmo.py from source tree"
fi

# 3. 确定目标 musl triple 与交叉链接器
case "${WRT_TARGET:-${WRT_CONFIG:-}}" in
	*x86*|*X86*)
		RUST_TARGET="x86_64-unknown-linux-musl"
		CROSS_LINKER="x86_64-linux-gnu-gcc"
		CROSS_APT_PKG="gcc-x86-64-linux-gnu"
		EXPECTED_ELF="x86-64"
		;;
	*)
		RUST_TARGET="aarch64-unknown-linux-musl"
		CROSS_LINKER="aarch64-linux-gnu-gcc"
		CROSS_APT_PKG="gcc-aarch64-linux-gnu"
		EXPECTED_ELF="ARM aarch64"
		;;
esac

# 确保 rustup / cargo 在 PATH 中（ubuntu-latest 默认已预装）
export PATH="$HOME/.cargo/bin:$PATH"
if ! command -v cargo >/dev/null 2>&1 || ! command -v rustup >/dev/null 2>&1; then
	echo "chord: rustup/cargo not found, installing minimal stable toolchain..."
	curl -fsSL https://sh.rustup.rs | sh -s -- -y --profile minimal --default-toolchain stable
	export PATH="$HOME/.cargo/bin:$PATH"
fi

if ! command -v "$CROSS_LINKER" >/dev/null 2>&1; then
	echo "chord: installing ${CROSS_APT_PKG} musl-tools..."
	sudo apt-get update -qq
	sudo apt-get install -yqq --no-install-recommends "$CROSS_APT_PKG" musl-tools
fi

rustup target add "$RUST_TARGET"

build_and_stage() {
	local CRATE=$1 DEST=$2
	local MANIFEST="$SRC_TREE/$CRATE/Cargo.toml"
	local TARGET_DIR="$TMP/cargo-target-$CRATE"
	local BIN="$TARGET_DIR/$RUST_TARGET/release/$CRATE"

	if [ ! -f "$MANIFEST" ]; then
		echo "::error::missing $MANIFEST" >&2
		exit 1
	fi

	echo "chord: building ${CRATE} (${RUST_TARGET}) from source..."
	RUSTFLAGS="-C target-feature=+crt-static" \
	CARGO_TARGET_AARCH64_UNKNOWN_LINUX_MUSL_LINKER="$CROSS_LINKER" \
	CARGO_TARGET_X86_64_UNKNOWN_LINUX_MUSL_LINKER="$CROSS_LINKER" \
	CARGO_TARGET_DIR="$TARGET_DIR" \
	cargo build --release --target "$RUST_TARGET" --manifest-path "$MANIFEST"

	if [ ! -f "$BIN" ]; then
		echo "::error::compiled binary not found: $BIN" >&2
		exit 1
	fi

	local SIZE_BYTES SIZE_KB
	SIZE_BYTES=$(stat -c '%s' "$BIN")
	SIZE_KB=$(( SIZE_BYTES / 1024 ))
	echo "chord: built ${CRATE} (${RUST_TARGET}): ${SIZE_BYTES} bytes (${SIZE_KB} KiB)"
	if [ "$SIZE_BYTES" -ge "$HELPER_MAX_BYTES" ]; then
		echo "::error::${CRATE} (${SIZE_BYTES} bytes) exceeds size limit (${HELPER_MAX_BYTES} bytes)" >&2
		exit 1
	fi

	if command -v file >/dev/null 2>&1; then
		local INFO
		INFO=$(file "$BIN")
		echo "chord: $INFO"
		if printf '%s' "$INFO" | grep -qi 'dynamically linked'; then
			echo "::error::${CRATE} is dynamically linked; expected static musl binary" >&2
			exit 1
		fi
		if ! printf '%s' "$INFO" | grep -qi "$EXPECTED_ELF"; then
			echo "::error::${CRATE} architecture mismatch (expected ${EXPECTED_ELF}): ${INFO}" >&2
			exit 1
		fi
	fi

	install -Dm755 "$BIN" "$DEST"
}

if [ -d "./package/chord" ]; then
	build_and_stage "chord-helper" "./package/chord-helper/bin/chord-helper"
fi
if [ -d "./package/chord-addon-cleanip" ]; then
	build_and_stage "chord-cleanip" "./package/chord-cleanip/bin/chord-cleanip"
fi

echo "chord: source-built static musl binaries ready (${RUST_TARGET})"
