#!/bin/bash
# SPDX-License-Identifier: MIT
# Copyright (C) 2026 VIKINGYFY

# 统一的仓库克隆入口。
# 任何一次 clone 失败都直接中止构建：以前失败后会继续往下跑，make defconfig
# 静默丢弃找不到源码的包，最后产出一个"构建成功"但少插件的固件。
# 分支传空字符串时不加 --single-branch，供 sparse checkout 之类场景使用。
#
# 同一个仓库在一次构建里经常要被取多次（linkease/istore 有 4 个包、
# openwrt-app-actions 2 个、athena-led 控制器 2 个）。第一次克隆后留一份
# 缓存，后续直接本地复制，省掉重复的网络往返。
CLONE_CACHE_ROOT=${CLONE_CACHE_ROOT:-${TMPDIR:-/tmp}/wrt-clone-cache}
mkdir -p "$CLONE_CACHE_ROOT"

clone_repo() {
	local REPO=$1
	local BRANCH=$2
	local DEST=$3
	shift 3

	# 带额外参数的调用（sparse checkout 等）不走缓存。
	local CACHED=""
	if [ $# -eq 0 ]; then
		CACHED="$CLONE_CACHE_ROOT/$(printf '%s@%s' "$REPO" "${BRANCH:-HEAD}" | tr '/:' '__')"
		if [ -d "$CACHED" ]; then
			rm -rf "$DEST"
			mkdir -p "$(dirname "$DEST")"
			cp -a "$CACHED" "$DEST"
			return 0
		fi
	fi

	local -a ARGS=(--depth=1)
	if [ -n "$BRANCH" ]; then
		ARGS+=(--single-branch --branch "$BRANCH")
	fi

	if ! git clone "${ARGS[@]}" "$@" "https://github.com/$REPO.git" "$DEST"; then
		echo "::error::Failed to clone $REPO (branch: ${BRANCH:-default}) into $DEST" >&2
		rm -rf "$DEST"
		exit 1
	fi

	if [ -n "$CACHED" ]; then
		rm -rf "$CACHED"
		cp -a "$DEST" "$CACHED"
	fi
}

#安装和更新软件包
UPDATE_PACKAGE() {
	local PKG_NAME=$1
	local PKG_REPO=$2
	local PKG_BRANCH=$3
	local PKG_SPECIAL=$4
	local PKG_LIST=("$PKG_NAME" $5)  # 第5个参数为自定义名称列表
	local REPO_NAME=${PKG_REPO#*/}
	local REPO_PATH="./package/$REPO_NAME"

	echo " "

	# 删除本地可能存在的不同名称的软件包
	for NAME in "${PKG_LIST[@]}"; do
		# 查找匹配的目录
		echo "Search directory: $NAME"
		local FOUND_DIRS=$(find ./feeds/luci/ ./feeds/packages/ -maxdepth 3 -type d -iname "*$NAME*" 2>/dev/null)

		# 删除找到的目录
		if [ -n "$FOUND_DIRS" ]; then
			while read -r DIR; do
				rm -rf "$DIR"
				echo "Delete directory: $DIR"
			done <<< "$FOUND_DIRS"
		else
			echo "Not fonud directory: $NAME"
		fi
	done

	# 处理克隆的仓库
	if [[ "$PKG_SPECIAL" == "pkg" ]]; then
		# 这类仓库根目录不是包本身，只提取匹配的子目录。
		# 必须克隆到临时目录：当仓库名与包名相同时（例如
		# xiaodoudou/luci-app-uugamebooster），直接克隆到 package/<仓库名>
		# 会让 cp 把目录拷到自己内部，随后 rm -rf 连提取出来的包一起删掉，
		# 最终 make defconfig 静默丢弃该包，固件里就没有它。
		local PKG_TMP EXTRACTED
		PKG_TMP=$(mktemp -d)
		clone_repo "$PKG_REPO" "$PKG_BRANCH" "$PKG_TMP/$REPO_NAME"
		find "$PKG_TMP/$REPO_NAME"/*/ -maxdepth 3 -type d -iname "*$PKG_NAME*" -prune -exec cp -rf {} ./package \;
		rm -rf "$PKG_TMP"

		EXTRACTED=$(find ./package -maxdepth 3 -type d -iname "*$PKG_NAME*" 2>/dev/null | head -1)
		if [ -z "$EXTRACTED" ]; then
			echo "::error::pkg extraction produced nothing for $PKG_NAME from $PKG_REPO (目录结构可能已变更)" >&2
			exit 1
		fi
	else
		clone_repo "$PKG_REPO" "$PKG_BRANCH" "$REPO_PATH"
	fi
}

# 拉取仓库根目录就是一个 OpenWrt 软件包的项目。
# 这类仓库没有上层 package 目录，不能走 UPDATE_PACKAGE 的 pkg 提取逻辑。
UPDATE_TOPLEVEL_PACKAGE() {
	local PKG_DIR=$1
	local PKG_REPO=$2
	local PKG_BRANCH=$3
	local TMP_DIR

	echo " "
	echo "Update top-level package: $PKG_DIR from $PKG_REPO"
	for ROOT in ./feeds/luci ./feeds/packages; do
		find "$ROOT" -maxdepth 3 -type d -iname "*$PKG_DIR*" -exec rm -rf {} + 2>/dev/null || true
	done
	TMP_DIR=$(mktemp -d)
	clone_repo "$PKG_REPO" "$PKG_BRANCH" "$TMP_DIR/src"

	if [ ! -f "$TMP_DIR/src/Makefile" ]; then
		echo "::error::Top-level Makefile missing in $PKG_REPO" >&2
		rm -rf "$TMP_DIR"
		exit 1
	fi

	rm -rf "./package/$PKG_DIR"
	mkdir -p "./package/$PKG_DIR"
	cp -a "$TMP_DIR/src/." "./package/$PKG_DIR/"
	rm -rf "$TMP_DIR"
}

# 从仓库的指定子目录提取一个 OpenWrt 软件包。
# 适用于仓库根目录包含 README、feed 和测试文件，但真正的包位于子目录的项目。
UPDATE_NESTED_PACKAGE() {
	local PKG_DIR=$1
	local PKG_REPO=$2
	local PKG_BRANCH=$3
	local PKG_SOURCE_DIR=$4
	local TMP_DIR

	echo " "
	echo "Update nested package: $PKG_DIR from $PKG_REPO/$PKG_SOURCE_DIR"
	for ROOT in ./feeds/luci ./feeds/packages; do
		find "$ROOT" -maxdepth 3 -type d -iname "*$PKG_DIR*" -exec rm -rf {} + 2>/dev/null || true
	done
	TMP_DIR=$(mktemp -d)
	clone_repo "$PKG_REPO" "$PKG_BRANCH" "$TMP_DIR/src"

	if [ ! -f "$TMP_DIR/src/$PKG_SOURCE_DIR/Makefile" ]; then
		echo "::error::Nested package Makefile missing in $PKG_REPO/$PKG_SOURCE_DIR" >&2
		rm -rf "$TMP_DIR"
		exit 1
	fi

	rm -rf "./package/$PKG_DIR"
	mkdir -p "./package/$PKG_DIR"
	cp -a "$TMP_DIR/src/$PKG_SOURCE_DIR/." "./package/$PKG_DIR/"
	rm -rf "$TMP_DIR"
}

# 用法：UPDATE_PACKAGE "包名" "项目地址" "项目分支" "pkg，可选，从大杂烩中单独提取包名插件" "额外要清理的旧包名，可选"
# 第5个参数会连同包名一起从 feeds 里删掉同名目录，避免同一插件出现两份、coremark 报错。
UPDATE_PACKAGE "argon" "sbwml/luci-theme-argon" "openwrt-25.12"
UPDATE_PACKAGE "aurora" "eamonxg/luci-theme-aurora" "master"
UPDATE_PACKAGE "aurora-config" "eamonxg/luci-app-aurora-config" "master"
UPDATE_PACKAGE "fluent" "LazuliKao/luci-theme-fluent" "main"
UPDATE_PACKAGE "footstrap" "VizzleTF/luci-theme-footstrap" "main"
UPDATE_PACKAGE "kucat" "sirpdboy/luci-theme-kucat" "master"
UPDATE_PACKAGE "kucat-config" "sirpdboy/luci-app-kucat-config" "master"
UPDATE_PACKAGE "shadcn" "eamonxg/luci-theme-shadcn" "main"
UPDATE_PACKAGE "vantage" "anothaDev/luci-theme-vantage" "main"
# 仅提取 MaoFan 主题本体，不引入 luci-app-maofan / maofan-data / maofan-stun（会与 luci-app-vantage 主页冲突）
UPDATE_NESTED_PACKAGE "luci-theme-maofan" "huladabang/luci-theme-maofan" "main" "packages/luci-theme-maofan"

UPDATE_PACKAGE "momo" "nikkinikki-org/OpenWrt-momo" "main"
# Nikki + 它的 mihomo 内核。官方 feeds（immortalwrt/packages）里没有 mihomo 包，
# 而 nikki 的 DEPENDS 写的是 +mihomo —— 只能从 Nikki 自己的仓库取，
# 那里的 mihomo-meta 声明了 PROVIDES:=mihomo。
# 不能用 UPDATE_PACKAGE "nikki"：它是按 *nikki* 匹配目录名的，只会拷 nikki 和
# luci-app-nikki，mihomo-meta 漏掉，然后依赖解析阶段报 unable to select packages。
UPDATE_NESTED_PACKAGE "nikki" "nikkinikki-org/OpenWrt-nikki" "main" "nikki"
UPDATE_NESTED_PACKAGE "luci-app-nikki" "nikkinikki-org/OpenWrt-nikki" "main" "luci-app-nikki"
UPDATE_NESTED_PACKAGE "mihomo-meta" "nikkinikki-org/OpenWrt-nikki" "main" "mihomo-meta"
# OpenClash 改回作者仓库 dev 分支。
#
# 之前用官方 feeds 的稳定版（vernesong v0.48.002），理由是 Makefile 的 $ 转义
# 更规范。现在改用 dev：dev 分支跟进 QSDK/mihomo 新特性更快，且能在
# 「内核 → 版本」里直接拉 MetaCubeX 的 dev 版内核。
# 代价是 dev 不保证向后兼容，上游改了配置结构时行为可能变，升级前留意 release note。
#
# 仓库根目录不是包本身（根下有 luci-app-openclash/ 子目录），所以用 pkg 模式提取。
# 走 clone 后 feeds 里不能再有同名包，Verify 的 FEED_PKG 检查列表里已同步移除。
UPDATE_PACKAGE "luci-app-openclash" "vernesong/OpenClash" "dev" "pkg"
#
# PassWall 仍走官方 feeds（luci feed）。
#
#   · PassWall：官方 feed 是 26.11.3，上游 main 只是多几天的小修。差别在打包方式：
#     官方版把透明代理固定成 nftables（去掉 Iptables/Nftables 开关）、去掉
#     SSR-libev 客户端、用 geoview 替代 v2ray-geoip/geosite 两个大包。代价是
#     官方版 DEPENDS 里没有 dnsmasq-full，必须由 Config 显式安装（见 GENERAL.txt）。
#
# PassWall 少 clone 一个仓库，也少一份"上游改结构、脚本静默失效"的风险。
UPDATE_PACKAGE "passwall2" "Openwrt-Passwall/openwrt-passwall2" "main" "pkg"
# Dockerman 保持 lisaac 0.5.26（Lua + CBI + luci-lib-docker），不换官方 feeds 版。
#
# 官方 26.309.25350 是 JS + ucode 重写版，体积略小、不依赖 luci-lib-docker，但
# 砍掉了容器内文件管理（浏览/上传/下载容器里的文件），菜单也从顶层 Docker 缩到
# 「服务 / Dockerman JS」。这台机器要用容器内文件管理，所以留下来源不变。
UPDATE_PACKAGE "dockerman" "lisaac/luci-app-dockerman" "master"
# firewall4/APK 对版本字段按 SemVer 校验，不接受 Dockerman Makefile 当前的
# "v0.5.26" 写法；去掉前缀后不改变软件版本，只修正打包元数据。
DOCKERMAN_MAKEFILE="./package/luci-app-dockerman/applications/luci-app-dockerman/Makefile"
if [ -f "$DOCKERMAN_MAKEFILE" ]; then
	sed -i 's/^PKG_VERSION:=v/PKG_VERSION:=/' "$DOCKERMAN_MAKEFILE"
fi

# luci-lib-docker 也要 clone：官方 feed 里早就没有这个库了，而 Dockerman
# 0.5.26（Lua + CBI 版）的依赖里写着 +luci-lib-docker。缺了它，.config 里
# 包照样选中，打 rootfs 时 apk 才报 "luci-lib-docker (no such package)"。
# 只能从 lisaac 的原仓库取。
UPDATE_NESTED_PACKAGE "luci-lib-docker" "lisaac/luci-lib-docker" "master" "collections/luci-lib-docker"
# 新 APK 打包器要求版本号以数字开头，上游写的是 v0.3.4。
DOCKER_LIB_MAKEFILE="./package/luci-lib-docker/Makefile"
if [ -f "$DOCKER_LIB_MAKEFILE" ]; then
	sed -i 's/^PKG_VERSION:=v/PKG_VERSION:=/' "$DOCKER_LIB_MAKEFILE"
fi

# 雅典娜 RE-CS-02 LED：使用控制器仓库根目录下的两个 OpenWrt 软件包。
# 该仓库没有 pkg/ 父目录，因此分别提取 athena-led 和 luci-app-athena-led。
#
# 先把上游 package/emortal 自带的同名包删掉。它是 1.0 版（Lua CBI 界面，
# conffiles 里声明 /etc/config/athena_led，还自带 etc/init.d/athena_led），
# 和下面拷入的 2.5.0 版同名；scan.mk 扫到 package/emortal/luci-app-athena-led
# 时会覆盖 package/luci-app-athena-led，于是固件里装的一直是这个老包。
# 它和 athena-led 2.5.0 本体抢同样的两个文件，apk 直接拒绝安装整个 rootfs：
#   ERROR: luci-app-athena-led-1.0-r20260610: trying to overwrite
#     etc/config/athena_led owned by athena-led-2.5.0-r1
# 删掉上游那份，让配套的 2.5.0 界面生效（它只装界面，不碰 config/init）。
rm -rf ./package/emortal/luci-app-athena-led

UPDATE_NESTED_PACKAGE "athena-led" \
	"577090447/JDC-AX6600-Athena-LED-Controller" \
	"main" \
	"athena-led"
UPDATE_NESTED_PACKAGE "luci-app-athena-led" \
	"577090447/JDC-AX6600-Athena-LED-Controller" \
	"main" \
	"luci-app-athena-led"
UPDATE_TOPLEVEL_PACKAGE "luci-app-harbor-file" "destan19/luci-app-harbor-file" "main"
# 自建 NSS 状态页：已同时兼容 OWRT 的 nss-wifi-drv（/sys/kernel/debug/39000000.nss/）
# 与 LibWrt 的 qca-nss-drv + ecm（/sys/kernel/debug/qca-nss-drv/stats/、/ecm/），
# 仓库根目录就是包本身（Makefile 在根上），所以走 TOPLEVEL。
UPDATE_TOPLEVEL_PACKAGE "luci-app-nss-status" "alexzhong233/luci-app-nss-status" "main"
# ECM 控制页，供 LibWrt（qca-nss-drv + qca-nss-ecm）调整加速引擎。
# 状态展示已统一交给上面的自建 luci-app-nss-status，不再额外引入功能重合的 luci-app-nss。
UPDATE_TOPLEVEL_PACKAGE "luci-app-nssecm" "Arthur97172/luci-app-nssecm" "main"
# 服务合集（luci-app-hub）：qBittorrent / OpenList / 1Panel / WorkBuddy2API / Magpie
# Magpie 是 Docker 镜像（ghcr.io/yetone/magpie），没有 OpenWrt 包，不进固件；
# 固件里带的是 hub 的页面与 hub-ctl，镜像在页面上点「安装」时才拉。
# 五个服务收进一个页面，页签切换。这里合并了原来独立的 luci-app-1panel 与
# luci-app-workbuddy2api —— 那两个仓库仍可单独安装，但固件只引入这一个，
# 避免同一套 ctl 装两遍、菜单重复。qBittorrent 由页面按需安装，openlist2 原生版
# 在下方单独预装进固件。
UPDATE_TOPLEVEL_PACKAGE "luci-app-hub" "alexzhong233/luci-app-hub" "main"

# 订阅转换（alexwrt-subgen）：Go 服务 + LuCI 控制台 + rpcd 插件。
# 包不在仓库根，而在 luci-app/ 子目录，所以走 NESTED 提取。
UPDATE_NESTED_PACKAGE "luci-app-subgen" "alexzhong233/alexwrt-subgen" "main" "luci-app"
# vlmcsd 换回官方 feeds：核心是 Wind4/vlmcsd（pin 在 2020-03-30 e599080，同一个
# 程序的不同 fork，激活行为不变），页面是官方 JS 单页，配置走 uci
# /etc/config/vlmcsd，不再是 mchome 版的 /etc/vlmcsd.ini。
#
# 顺带删掉原来那 40 行补丁：mchome 的 GNUmakefile 会把多个 .c 塞进同一个
# gcc -c -o，和 ccache 包装器冲突，才需要替换整个 Build/Compile；官方 Makefile
# 没这问题。老版的 PKG_VERSION=svn1112 也不合 APK 的版本号规则，官方版是日期式。
# Fork 自 looong-cat/luci-app-netbird，已合入 PassWall 兼容工具页签（VPN → NetBird → 兼容工具）与守护脚本。
UPDATE_NESTED_PACKAGE "luci-app-netbird" "alexzhong233/luci-app-netbird" "main" "luci-app-netbird"

# NetBird is a Go package in the OpenWrt packages feed. Reuse the feed copy
# when available; otherwise fetch only net/netbird into the build tree.
if ! find ./feeds/packages ./package -type d -path '*/netbird' 2>/dev/null | grep -q .; then
	NETBIRD_TMP=$(mktemp -d)
	clone_repo "openwrt/packages" "" "$NETBIRD_TMP/openwrt-packages" --filter=blob:none --sparse
	if ! git -C "$NETBIRD_TMP/openwrt-packages" sparse-checkout set net/netbird; then
		echo "::error::Failed to sparse-checkout net/netbird from openwrt/packages" >&2
		exit 1
	fi
	mkdir -p ./package/netbird
	cp -a "$NETBIRD_TMP/openwrt-packages/net/netbird/." ./package/netbird/
	if [ ! -f ./package/netbird/Makefile ]; then
		echo "::error::netbird Makefile missing after sparse checkout" >&2
		exit 1
	fi
fi

# Tailscale 本体 + 官方 luci-app-tailscale-community 兜底（不引入冲突的第三方 asvow/luci-app-tailscale）
if ! find ./feeds/packages ./package -type d -path '*/tailscale' 2>/dev/null | grep -q .; then
	TAILSCALE_TMP=$(mktemp -d)
	clone_repo "openwrt/packages" "" "$TAILSCALE_TMP/openwrt-packages" --filter=blob:none --sparse
	if ! git -C "$TAILSCALE_TMP/openwrt-packages" sparse-checkout set net/tailscale; then
		echo "::error::Failed to sparse-checkout net/tailscale from openwrt/packages" >&2
		exit 1
	fi
	mkdir -p ./package/tailscale
	cp -a "$TAILSCALE_TMP/openwrt-packages/net/tailscale/." ./package/tailscale/
	rm -rf "$TAILSCALE_TMP"
	if [ ! -f ./package/tailscale/Makefile ]; then
		echo "::error::tailscale Makefile missing after sparse checkout" >&2
		exit 1
	fi
fi
if ! find ./feeds/luci ./package -type d -path '*/luci-app-tailscale-community' 2>/dev/null | grep -q .; then
	TAILSCALE_LUCI_TMP=$(mktemp -d)
	clone_repo "openwrt/luci" "" "$TAILSCALE_LUCI_TMP/openwrt-luci" --filter=blob:none --sparse
	if ! git -C "$TAILSCALE_LUCI_TMP/openwrt-luci" sparse-checkout set applications/luci-app-tailscale-community; then
		echo "::error::Failed to sparse-checkout applications/luci-app-tailscale-community from openwrt/luci" >&2
		exit 1
	fi
	mkdir -p ./package/luci-app-tailscale-community
	cp -a "$TAILSCALE_LUCI_TMP/openwrt-luci/applications/luci-app-tailscale-community/." ./package/luci-app-tailscale-community/
	rm -rf "$TAILSCALE_LUCI_TMP"
	if [ ! -f ./package/luci-app-tailscale-community/Makefile ]; then
		echo "::error::luci-app-tailscale-community Makefile missing after sparse checkout" >&2
		exit 1
	fi
fi

# OpenAppFilter is a three-package stack (appfilter / kmod-oaf / luci-app-oaf).
# Copy the package directories explicitly because the upstream repository has no
# top-level Makefile.
#
# Two things taken from 577090447/ax6600.emmc's UPDATE_PACKAGE:
#
# 1. Drop the feeds copies of the same packages first. The luci feed still ships
#    the retired luci-app-appfilter (6.1.4), which targets the pre-7.0 daemon and
#    pulls "+appfilter" along. A stale tree next to our packages is how a build
#    ends up with a daemon registering the old "appfilter" ubus object while the
#    UI calls "fwx": status fields stay blank and the online feature list cannot
#    be refreshed. Removing it keeps a single source of truth.
# 2. Refuse anything older than 7.0. The 7.0 rewrite is what renamed the ubus
#    service to fwx (open-app-filter/src/fwx_ubus.c); a checkout without that
#    file cannot satisfy luci-app-oaf and would silently ship a broken pair.
if [[ "${WRT_APPFILTER,,}" == "true" ]]; then
	for OAF_FEED in ./feeds/luci ./feeds/packages; do
		[ -d "$OAF_FEED" ] || continue
		while IFS= read -r OAF_STALE; do
			[ -n "$OAF_STALE" ] || continue
			echo "Dropping stale feed package: $OAF_STALE"
			rm -rf "$OAF_STALE"
		done < <(find "$OAF_FEED" -maxdepth 3 -type d \( -iname '*appfilter*' -o -iname '*oaf*' -o -iname '*open-app-filter*' \) 2>/dev/null)
	done
	# feeds install left symlinks behind; clear the ones whose target just went away.
	find ./package/feeds -maxdepth 2 -xtype l -delete 2>/dev/null || true

	OAF_TMP=$(mktemp -d)
	clone_repo "destan19/OpenAppFilter" "master" "$OAF_TMP/OpenAppFilter"
	if [ ! -f "$OAF_TMP/OpenAppFilter/open-app-filter/src/fwx_ubus.c" ]; then
		echo "::error::OpenAppFilter checkout predates 7.0 (open-app-filter/src/fwx_ubus.c missing); refusing to build a daemon that cannot talk to luci-app-oaf" >&2
		exit 1
	fi
	OAF_VERSION=$(sed -n 's/^PKG_VERSION:=//p' "$OAF_TMP/OpenAppFilter/open-app-filter/Makefile" | head -1)
	OAF_LUCI_VERSION=$(sed -n 's/^PKG_VERSION:=//p' "$OAF_TMP/OpenAppFilter/luci-app-oaf/Makefile" | head -1)
	echo "OpenAppFilter: daemon ${OAF_VERSION:-unknown}, luci ${OAF_LUCI_VERSION:-unknown} (ubus service fwx)"
	for OAF_PACKAGE in open-app-filter oaf luci-app-oaf; do
		if [ ! -d "$OAF_TMP/OpenAppFilter/$OAF_PACKAGE" ]; then
			echo "OpenAppFilter package directory missing: $OAF_PACKAGE" >&2
			exit 1
		fi
		rm -rf "./package/$OAF_PACKAGE"
		cp -a "$OAF_TMP/OpenAppFilter/$OAF_PACKAGE" ./package/
	done
	rm -rf "$OAF_TMP"
fi

# NSS 存在性检查（装不装由 Config 决定）：
#   · VIKINGYFY/owrt 走自研 nss-wifi-drv（./package/qca-nss/nss-wifi-drv），
#     真实状态在 /sys/bus/platform/devices/39000000.nss/state；
#   · LiBwrt/25.12-nss 走 nss_packages feed 的 qca-nss-drv + qca-nss-ecm
#     （./feeds/nss_packages/qca-nss-drv），真实状态在
#     /sys/kernel/debug/qca-nss-drv/stats 与 /sys/kernel/debug/ecm/。
if [ -d ./package/qca-nss/nss-wifi-drv ]; then
	echo "NSS Wi-Fi offload driver present (nss-wifi-drv)."
	echo "  live state: /sys/bus/platform/devices/39000000.nss/state"
elif [ -d ./feeds/nss_packages/qca-nss-drv ] || [ -d ./package/feeds/nss_packages/qca-nss-drv ] || [ -d ./package/qca-nss/qca-nss-drv ]; then
	echo "NSS data plane present (qca-nss-drv + ecm)."
	echo "  live state: /sys/kernel/debug/qca-nss-drv/stats & /sys/kernel/debug/ecm/"
else
	echo "::warning::No NSS packages in the base tree; Wi-Fi will run on the host path." >&2
fi

UPDATE_PACKAGE "easytier" "EasyTier/luci-app-easytier" "main"
UPDATE_PACKAGE "qmodem" "FUjr/QModem" "main"
UPDATE_PACKAGE "viking" "VIKINGYFY/packages" "main" "" "axonhub gecoosac miniupnpd luci-app-homeproxy luci-app-timewol luci-app-upnp luci-app-wolplus luci-app-wolultra"
# sing-box 用官方 feeds 的那份（1.14.3 正式版），不拷这个仓库里的 1.15.0-alpha13。
# 第 5 个参数里去掉 sing-box 只是不再删 feeds 的同名目录，克隆下来的整包里
# 仍然带着它，必须单独删掉，否则构建树里同时存在两份 sing-box 定义。
# 官方版另有 libcronet 的问题，补丁在 Handles.sh。
rm -rf ./package/packages/sing-box

# diskman 也回到官方 feeds：
#   · luci-app-diskman 0.2.13（lisaac，Lua + luci-compat）比 sbwml 1.0.0 多了
#     RAID（mdadm + kmod-md-raid456/linear）、btrfs 子卷、NTFS3 与 cp932/936/950
#     三种文件名编码；luci-compat 我们本来就装着，实际只多几个 kmod。
# qBittorrent 不需要在这里 clone：固件不预装它，由 luci-app-hub 的页面在
# 运行时从 apk 源装（官方版 / EE 版二选一）。
UPDATE_PACKAGE "diskmanager" "4IceG/luci-app-mini-diskmanager" "main"
UPDATE_PACKAGE "mosdns" "sbwml/luci-app-mosdns" "v5" "" "v2dat"
# UU 走自建 fork（基于 xiaodoudou/luci-app-uugamebooster，每天 03:23 UTC 自动合并上游）。
# 2.4.1 之后共存引擎已被上游统一（uu-sync.d/*.sh），我们那份 uu-passwall-sync 已删，
# 现在 fork 上只剩三处改动：
#   · 菜单从 admin/services 移到 admin/vpn —— 控制器里的 entry、status 路由、以及
#     uuplugin_status.htm 里的 url() 必须一起改，只改菜单会 404。
#   · uu-detect 先读 $RUN_DIR/activate_status 再回退 /tmp/uu：上游只读后者，而我们的
#     核心把文件写在前者，状态面板的「注册中」判断会一直拿不到值。
#   · uu-sync 每轮 refresh 都 trim_uu_routes（上游只在启动剔一次）：UU 每次刷新会把
#     公共 CDN 段重新塞回路由表，代理共存模式下国内 CDN 会被带进 UU 隧道。
# 上游仍在 xiaodoudou/luci-app-uugamebooster，冲突时以那边为准重新对齐。
UPDATE_PACKAGE "uugamebooster" "alexzhong233/luci-app-uugamebooster" "master" "pkg"
UPDATE_PACKAGE "quickfile" "sbwml/luci-app-quickfile" "main"
# OpenList 的 openlist2 预装进固件（用户要求：原生版挂本机数据比容器版省事）。
# 源码来自 sbwml/luci-app-openlist2，仓库里同时有 openlist2 本体（Go 程序）和
# luci-app-openlist2 页面，Config 里三个包都要显式选上。
# 注意 luci-app-hub 的页面里还留着运行时下载的兜底（hub-ctl 的 ol2_fetch），
# 用户手动卸掉之后可以在页面上重装，不用等下一次编译。
UPDATE_PACKAGE "openlist2" "sbwml/luci-app-openlist2" "main"

# 当前路由器使用的 SysTools 来自 LinkEase 应用扩展仓库。
UPDATE_PACKAGE "systools" "linkease/openwrt-app-actions" "main" "pkg"

# luci.mk 只认 LUCI_LANG.zh_Hans，再经 LUCI_LC_ALIAS.zh_Hans 映射成 -zh-cn
# 的包名。openwrt-app-actions 里这个包还用旧式 po/zh-cn 目录名，对不上就会
# 跳过 i18n 包，配置里的 CONFIG_PACKAGE_luci-i18n-systools-zh-cn 被 make
# defconfig 静默丢弃。改名后中文翻译才真的进固件。
SYSTOOLS_PO="./package/luci-app-systools/po"
if [ -d "$SYSTOOLS_PO/zh-cn" ] && [ ! -d "$SYSTOOLS_PO/zh_Hans" ]; then
	mv "$SYSTOOLS_PO/zh-cn" "$SYSTOOLS_PO/zh_Hans"
	echo "Renamed systools po/zh-cn -> po/zh_Hans so luci.mk emits the i18n package"
fi

# SysTools 的两个依赖任何 feed 都没有，缺了会在打包 rootfs 时挂掉：
#   speedtestcli  —— 同仓 applications/speedtestcli，装的是预编译二进制
#   luci-lib-iform —— LinkEase 的 NAS LuCI 仓库，systools 要求 >=1.1
UPDATE_PACKAGE "speedtestcli" "linkease/openwrt-app-actions" "main" "pkg"
# 上游 speedtestcli/Makefile 指向的 http://fw.koolcenter.com/binary/SpeedTestCli/
# 已 404 失效；改写为直接从 Ookla 官方源下载同版本 1.2.0 静态二进制并仍安装到 /usr/bin/speedtest。
if [ -f "./package/speedtestcli/Makefile" ]; then
	cat <<'EOF' > ./package/speedtestcli/Makefile
include $(TOPDIR)/rules.mk

PKG_NAME:=speedtestcli
PKG_VERSION:=1.2.0
PKG_RELEASE:=3

ifeq ($(ARCH),aarch64)
  PKG_ARCH_SUFFIX:=aarch64
  PKG_HASH:=3953d231da3783e2bf8904b6dd72767c5c6e533e163d3742fd0437affa431bd3
else ifeq ($(ARCH),arm)
  ARM_CPU_FEATURES:=$(word 2,$(subst +, ,$(call qstrip,$(CONFIG_CPU_TYPE))))
  ifeq ($(ARM_CPU_FEATURES),)
    PKG_ARCH_SUFFIX:=armel
    PKG_HASH:=629a455a2879224bd0dbd4b36d8c721dda540717937e4660b4d2c966029466bf
  else
    PKG_ARCH_SUFFIX:=armhf
    PKG_HASH:=e45fcdebbd8a185553535533dd032d6b10bc8c64eee4139b1147b9c09835d08d
  endif
else ifeq ($(ARCH),i386)
  PKG_ARCH_SUFFIX:=i386
  PKG_HASH:=9ff7e18dbae7ee0e03c66108445a2fb6ceea6c86f66482e1392f55881b772fe8
else ifeq ($(ARCH),x86_64)
  PKG_ARCH_SUFFIX:=x86_64
  PKG_HASH:=5690596c54ff9bed63fa3732f818a05dbc2db19ad36ed68f21ca5f64d5cfeeb7
endif

PKG_SOURCE:=ookla-speedtest-$(PKG_VERSION)-linux-$(PKG_ARCH_SUFFIX).tgz
PKG_SOURCE_URL:=https://install.speedtest.net/app/cli
PKG_BUILD_DIR:=$(BUILD_DIR)/$(PKG_NAME)-$(PKG_VERSION)-$(PKG_ARCH_SUFFIX)

PKG_BUILD_PARALLEL:=1
PKG_USE_MIPS16:=0

include $(INCLUDE_DIR)/package.mk

define Package/$(PKG_NAME)
	SECTION:=net
	CATEGORY:=Network
	SUBMENU:=Web Servers/Proxies
	TITLE:=SpeedTestCli - network speed test
	URL:=https://www.speedtest.net
	DEPENDS:=@(aarch64||arm||i386||x86_64) +ca-certificates
endef

define Package/$(PKG_NAME)/description
  SpeedTestCli is a network speed test command (Ookla official CLI)
endef

define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)
	$(TAR) -zxf $(DL_DIR)/$(PKG_SOURCE) -C $(PKG_BUILD_DIR)
endef

define Build/Configure
endef

define Build/Compile
endef

define Package/$(PKG_NAME)/install
	$(INSTALL_DIR) $(1)/usr/bin
	$(INSTALL_BIN) $(PKG_BUILD_DIR)/speedtest $(1)/usr/bin/speedtest
endef

$(eval $(call BuildPackage,$(PKG_NAME)))
EOF
	echo "Rewrote package/speedtestcli/Makefile to use official Ookla CLI mirror"
fi
UPDATE_NESTED_PACKAGE "luci-lib-iform" "linkease/nas-packages-luci" "main" "luci/luci-lib-iform"

# iStore 商店及其任务组件来自同一仓库的嵌套软件包目录。
UPDATE_NESTED_PACKAGE "luci-app-store" "linkease/istore" "main" "luci/luci-app-store"
UPDATE_NESTED_PACKAGE "luci-lib-taskd" "linkease/istore" "main" "luci/luci-lib-taskd"
UPDATE_NESTED_PACKAGE "luci-lib-xterm" "linkease/istore" "main" "luci/luci-lib-xterm"
UPDATE_NESTED_PACKAGE "taskd" "linkease/istore" "main" "luci/taskd"

UPDATE_PACKAGE "ddns-go" "sirpdboy/luci-app-ddns-go" "main"
UPDATE_PACKAGE "netspeedtest" "sirpdboy/netspeedtest" "main" "" "homebox ookla-speedtest"
# Lucky 原生版（核心 + LuCI 界面 + 中文翻译，替代易破坏 DSA wan 口的 netwizard）
UPDATE_PACKAGE "lucky" "gdy666/luci-app-lucky" "main"
UPDATE_PACKAGE "partexp" "sirpdboy/luci-app-partexp" "main"
UPDATE_PACKAGE "timecontrol" "sirpdboy/luci-app-timecontrol" "main"

UPDATE_PACKAGE "natmapt" "muink/openwrt-natmapt" "master"
UPDATE_PACKAGE "stuntman" "muink/openwrt-stuntman" "master"
UPDATE_PACKAGE "luci-app-natmapt" "muink/luci-app-natmapt" "master"

UPDATE_PACKAGE "airpi3000m-fancontrol" "LianXia233/luci-app-airpi3000m-fancontrol" "main"
UPDATE_PACKAGE "chfs" "LianXia233/luci-app-chfs" "main"
UPDATE_PACKAGE "fm350" "LianXia233/luci-app-fm350" "main"
UPDATE_PACKAGE "h5000m-netmode" "LianXia233/luci-app-h5000m-netmode" "main"
UPDATE_PACKAGE "mt5700" "LianXia233/luci-app-mt5700" "main"
UPDATE_PACKAGE "mt5700m" "LianXia233/luci-app-mt5700m" "main"
UPDATE_PACKAGE "netmonitor" "LianXia233/luci-app-netmonitor" "main"
UPDATE_PACKAGE "qmodem-generic" "LianXia233/luci-app-qmodem-generic" "main"

# 改用官方 feeds 的包（passwall / diskman / vlmcsd / sing-box）。
#
# 它们不在上面的自建包清单里，所以 WRT-CORE 的 "Verify Package Selection" 只会
# 报 warning 而不会失败；feeds update/install 出问题时，make defconfig 会静默
# 丢掉对应的 CONFIG_PACKAGE_* 行，最后产出一个"构建成功但少了代理页/网盘页"的
# 固件。这里显式检查一次，缺了就中断。
# 注意：luci-app-openclash 已改成从作者仓库 dev 分支 clone，不在 feeds 里，
# 所以从下面的清单中移除，否则这里会误判成 feeds 失败而中断整个构建。
for FEED_PKG in luci-app-passwall \
	luci-app-diskman \
	vlmcsd luci-app-vlmcsd sing-box; do
	FOUND=""
	for FEED_DIR in ./package/feeds/luci ./package/feeds/packages; do
		[ -e "$FEED_DIR/$FEED_PKG" ] && FOUND=1
	done
	if [ -z "$FOUND" ]; then
		echo "::error::$FEED_PKG 不在 feeds 里（feeds update/install 可能失败），官方包方案无法继续" >&2
		exit 1
	fi
done

echo "feeds packages present: passwall / diskman / vlmcsd / sing-box"

#引入私有扩展脚本
if [ -f "$GITHUB_WORKSPACE/Scripts/PRIVATE.sh" ]; then
	source "$GITHUB_WORKSPACE/Scripts/PRIVATE.sh"
fi
