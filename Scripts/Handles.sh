#!/bin/bash
# SPDX-License-Identifier: MIT
# Copyright (C) 2026 VIKINGYFY

FEEDS_PATH="./feeds"
PACKAGE_PATH="./package"
TARGET_PATH="./target"

#本脚本自己的目录（整份替换某个文件时用它定位 Scripts/patches/）
SCRIPTS_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" 2>/dev/null && pwd)"
[ -n "$SCRIPTS_DIR" ] && [ -d "$SCRIPTS_DIR" ] || SCRIPTS_DIR="$GITHUB_WORKSPACE/Scripts"

#包目录解析：自建包克隆在 ./package/<name>，改用官方 feeds 的包在
#./package/feeds/<feed>/<name>（feeds install 生成的软链）。同一个包只会在其中
#一处，按顺序找，找不到返回空串（调用方用 -f / -d 判断即可）。
PKG_DIR() {
	local NAME=$1 D
	for D in "$PACKAGE_PATH/$NAME" "$PACKAGE_PATH/packages/$NAME" "$PACKAGE_PATH/feeds/luci/$NAME" "$PACKAGE_PATH/feeds/packages/$NAME"; do
		if [ -d "$D" ]; then
			printf '%s' "$D"
			return 0
		fi
	done
	return 1
}

#修补命令统一入口：FIX <名称> <守卫目录> <命令...>
#守卫目录不存在时直接跳过，保证在 bash -e 下不中断
FIX() {
	local NAME=$1
	local GUARD=$2
	shift 2

	[ -d "$GUARD" ] || return 0

	echo " "
	if "$@"; then
		echo "$NAME has been fixed!"
	else
		echo "$NAME fix failed; continuing!"
	fi
}

#修改argon主题字体和颜色
FIX "theme-argon" "$PACKAGE_PATH/luci-theme-argon" sed -i \
	"s/primary '.*'/primary '#31a1a1'/g; s/'0.2'/'0.5'/g; s/'none'/'bing'/g; s/'600'/'normal'/g" \
	"$PACKAGE_PATH/luci-theme-argon/luci-app-argon-config/root/etc/config/argon"

#修改aurora菜单式样
FIX "theme-aurora" "$PACKAGE_PATH/luci-app-aurora-config" find \
	"$PACKAGE_PATH/luci-app-aurora-config/root/usr/share/aurora/" -type f -name '*.template' -exec sed -i \
	"s/nav_type '.*'/nav_type 'dropdown'/g; s/struct_radius_base '.*'/struct_radius_base '0.125rem'/g" {} +

# Vantage 仪表盘与防火墙概览页适配 Aurora 毛玻璃透明度、深浅色与 <header> 重置（去除标题白道）
AURORA_PATCH_DIR="$PACKAGE_PATH/luci-theme-aurora/htdocs/luci-static/aurora/patches"
AURORA_DASH_CSS="$AURORA_PATCH_DIR/admin-dashboard.css"
AURORA_FW_CSS="$AURORA_PATCH_DIR/admin-network-firewall-overview.css"
if [ -d "$AURORA_PATCH_DIR" ] && [ -f "$SCRIPTS_DIR/patches/aurora/vantage-glass.css" ]; then
	if [ -f "$AURORA_DASH_CSS" ] && ! grep -q 'alexwrt-vantage-aurora-glass' "$AURORA_DASH_CSS"; then
		cat "$SCRIPTS_DIR/patches/aurora/vantage-glass.css" >> "$AURORA_DASH_CSS"
		echo "theme-aurora: vantage glass patch appended to admin-dashboard.css"
	fi
	cp -f "$SCRIPTS_DIR/patches/aurora/vantage-glass.css" "$AURORA_FW_CSS"
	echo "theme-aurora: vantage glass patch installed to admin-network-firewall-overview.css"
fi

# Aurora 登录页头像去绿圈底色与 24px 尺寸限制，铺满圆角容器
AURORA_LOGIN_CSS="$PACKAGE_PATH/luci-theme-aurora/htdocs/luci-static/aurora/login.css"
if [ -f "$AURORA_LOGIN_CSS" ] && [ -f "$SCRIPTS_DIR/patches/aurora/login-logo.css" ]; then
	if ! grep -q 'alexwrt-aurora-login-logo' "$AURORA_LOGIN_CSS"; then
		cat "$SCRIPTS_DIR/patches/aurora/login-logo.css" >> "$AURORA_LOGIN_CSS"
		echo "theme-aurora: login-logo patch appended to login.css"
	fi
fi

#无线默认 SSID / 国家码 / 加密 / 信道
#
#首次启动由 /sbin/wifi config 调 ucode /lib/wifi/mac80211.uc 生成
#/etc/config/wireless。各家上游脚本写法已分叉，但本脚本同时兼容两套布局：
#  1) VIKINGYFY/immortalwrt@owrt：用 uci.cursor() + set_section(...) 写配置
#     （带 let lower_band = lc(band_name) 与 maximum_channel_plan）
#  2) LiBwrt/LibWrt@25.12-nss：用 print("set ${s}...") 输出 uci batch
#     （默认 encryption='none'、key=''、country='CN'，必须强制改为 psk2+ccmp + 12345678）
#
#取值来自实机调试结果：
#  radio1 2.4G  channel 6   HE20   （2.4G 固定 20MHz + 标准非重叠信道 6 更抗干扰）
#  radio0 5G    channel 161 HE80   SoC 内置 2x2
#  radio2 5G    channel 36  HE160  PCIe 外挂 4x4
#国家码三个 radio 都是 US，默认加密 psk2+ccmp、密码 12345678。
#
#频段后缀跟着信道走：36 属 U-NII-1（5.2G），161 属 U-NII-3（5.8G）。PCIe 那块
#接在 DTS 的 &pcie0（pci17cb,1104），path 里带 pci，跑的是 36 所以叫 5.2g；
#SoC 内置 phy 同时供 2.4G 和 5.8G 两个 band。
#
#铁律：这只改「默认值」，只在生成配置文件时生效。radio_exists() 会跳过已存在
#的 radio，所以保留配置升级时用户自己改过的 SSID 不会被覆盖。当初删掉
#uci-defaults 版 99-alexwrt-wireless 就是因为运行时脚本会反复覆盖用户配置，
#不要再退回那套写法。
WIFI_UC="$PACKAGE_PATH/network/config/wifi-scripts/files/lib/wifi/mac80211.uc"
if [ -f "$WIFI_UC" ]; then
	echo " "
	if python3 - "$WIFI_UC" <<'PY'
import io
import re
import sys

path = sys.argv[1]
src = io.open(path, encoding="utf-8").read()

if "band_suffix" in src:
    sys.exit(0)

if re.search(r"^[ \t]*let lower_band = lc\(band_name\);", src, re.M) and \
   re.search(r"^([ \t]*)set_section\(name, 'wifi-device', \{\n", src, re.M):
    # Branch A: 新版 uci.cursor() + set_section(...) 布局（VIKINGYFY/immortalwrt）
    m_sec = re.search(r"^([ \t]*)set_section\(name, 'wifi-device', \{\n", src, re.M)
    ind = m_sec.group(1)
    inject = (
        f"{ind}let pci = (match(phy.path, /pci/) != null);\n"
        f"{ind}let band_suffix = lower_band;\n"
        f"{ind}if (lower_band == '2g') {{\n"
        f"{ind}\tband_suffix = '2.4g';\n"
        f"{ind}\tchannel = 6;\n"
        f"{ind}\thtmode = 'HE20';\n"
        f"{ind}\tauto_htmode = null;\n"
        f"{ind}\tchannels = null;\n"
        f"{ind}}} else if (lower_band == '5g') {{\n"
        f"{ind}\tif (pci) {{\n"
        f"{ind}\t\tband_suffix = '5.2g';\n"
        f"{ind}\t\tchannel = 36;\n"
        f"{ind}\t\thtmode = 'HE160';\n"
        f"{ind}\t}} else {{\n"
        f"{ind}\t\tband_suffix = '5.8g';\n"
        f"{ind}\t\tchannel = 161;\n"
        f"{ind}\t\thtmode = 'HE80';\n"
        f"{ind}\t}}\n"
        f"{ind}\tauto_htmode = null;\n"
        f"{ind}\tchannels = null;\n"
        f"{ind}}}\n"
    )
    src = src[:m_sec.start()] + inject + src[m_sec.start():]

    pat_country = re.compile(r"(configured_country \|\| )(['\"])[^'\"]*\2")
    if not pat_country.search(src):
        sys.exit("mac80211.uc: configured_country fallback not found")
    src = pat_country.sub(r"\1'US'", src, count=1)

    pat_ssid = re.compile(r"^([ \t]*ssid:\s*defaults\?\.ssid \|\| )([^\n]+)$", re.M)
    m_ssid = pat_ssid.search(src)
    if not m_ssid:
        sys.exit("mac80211.uc: wifi-iface ssid not found")
    trailing = "," if m_ssid.group(2).rstrip().endswith(",") else ""
    src = pat_ssid.sub(lambda m: m.group(1) + "('alexwrt-jdcloud-' + band_suffix)" + trailing, src, count=1)

    if not re.search(r"encryption:[^\n]*psk2\+ccmp", src):
        sys.exit("mac80211.uc: psk2+ccmp default missing in wifi-iface")
    if not re.search(r"key:[^\n]*12345678", src):
        sys.exit("mac80211.uc: 12345678 key default missing in wifi-iface")

elif "\t\tband_name = lc(band_name);\n" in src:
    # Branch B: 传统 print("set ...") 布局（LibWrt 25.12-nss 等）
    anchor = "\t\tband_name = lc(band_name);\n"
    inject = (
        "\n\t\tlet pci = (match(phy.path, /pci/) != null);\n"
        "\t\tlet band_suffix = band_name;\n"
        "\t\tif (band_name == '2g') {\n"
        "\t\t\tband_suffix = '2.4g';\n"
        "\t\t\tchannel = 6;\n"
        "\t\t\thtmode = 'HE20';\n"
        "\t\t} else if (band_name == '5g') {\n"
        "\t\t\tif (pci) {\n"
        "\t\t\t\tband_suffix = '5.2g';\n"
        "\t\t\t\tchannel = 36;\n"
        "\t\t\t\thtmode = 'HE160';\n"
        "\t\t\t} else {\n"
        "\t\t\t\tband_suffix = '5.8g';\n"
        "\t\t\t\tchannel = 161;\n"
        "\t\t\t\thtmode = 'HE80';\n"
        "\t\t\t}\n"
        "\t\t}\n"
    )
    src = src.replace(anchor, anchor + inject, 1)

    pat = re.compile(r"(\$\{defaults\?\.ssid \|\| )(['\"])([^'\"]*)\2")
    if not pat.search(src):
        sys.exit("mac80211.uc: ssid fallback not found")
    src = pat.sub(
        lambda m: m.group(1) + m.group(2) + "alexwrt-jdcloud-" + m.group(2) + " + band_suffix",
        src, count=1)

    pat = re.compile(r"(\$\{country \|\| )(['\"])([^'\"]*)\2")
    if not pat.search(src):
        sys.exit("mac80211.uc: country fallback not found")
    src = pat.sub(lambda m: m.group(1) + m.group(2) + "US" + m.group(2), src, count=1)

    # LibWrt 上游默认 encryption='none' 且 key=''，必须兜底成 psk2+ccmp / 12345678
    src = re.sub(r"encryption\s*=\s*(['\"])none\1;", "encryption = 'psk2+ccmp';", src)
    src = re.sub(
        r"(\$\{defaults\?\.encryption \|\| )(['\"])none\2",
        lambda m: m.group(1) + m.group(2) + "psk2+ccmp" + m.group(2),
        src,
        count=1,
    )
    if "psk2+ccmp" not in src:
        sys.exit("mac80211.uc: psk2+ccmp encryption fallback not found")

    pat_key = re.compile(r"(\$\{defaults\?\.key \|\| )(['\"])([^'\"]*)\2")
    if not pat_key.search(src):
        sys.exit("mac80211.uc: key fallback not found")
    src = pat_key.sub(
        lambda m: m.group(1) + "(band_name == '6g' ? " + m.group(2) + m.group(2) + " : " + m.group(2) + "12345678" + m.group(2) + ")",
        src,
        count=1,
    )

else:
    sys.exit("mac80211.uc: unsupported layout (neither lower_band/set_section nor band_name anchor found)")

io.open(path, "w", encoding="utf-8", newline="\n").write(src)
PY
	then
		echo "wireless-ssid has been fixed!"
	else
		#这里不能只告警：补丁没打上时 SSID 会退回上游默认，而 ucode 语法错会让
		#/sbin/wifi config 直接失败、设备起来没有无线。宁可构建失败。
		echo "wireless-ssid fix failed!"
		exit 1
	fi
fi

#菜单归类
#
#顶层 admin/status(10) admin/system(20) admin/services(30) admin/nas(40)
#admin/vpn(50) admin/network(60) 都由 luci-base 的 menu.d 定义，只要有子项就
#会自动出现，所以这里只改各包的菜单键，不需要自己建分类节点。
#
#两类包的改法不同，不能混：
#  · JS 版（root/usr/share/luci/menu.d/*.json）：菜单是 JSON 的键，
#    形如 "admin/services/openlist2"，子项键是 "admin/services/openlist2/basic"，
#    父键是子键的前缀，所以替换不带结尾引号，一次覆盖父项和所有子项。
#  · Lua 版（luasrc/controller/*.lua）：这些包根本没有 menu.d，菜单完全来自
#    控制器里的 entry({"admin", "services", ...})，必须改 entry 的路径数组。
#    passwall 用变量 appname 拼接路径，openclash / uuplugin 是字面量。
#
#改错的表现是页面上出现两个同名菜单（旧路径没删干净），或者点进去 404。
RELOCATE_MENU() {
	local NAME=$1 ROOT=$2 OLD=$3 NEW=$4 CNT=0 F

	[ -d "$ROOT" ] || return 0

	#-L 不能省：改用官方 feeds 的包，ROOT 是 feeds install 建出来的符号链接
	#（./package/feeds/<feed>/<name> -> ../../feeds/<feed>/applications/<name>），
	#find 默认不下降「起始点本身是符号链接」的目录，会扫出 0 个文件并且一声不响
	#地跳过改写 —— 之前 openlist2 / qbittorrent 的菜单就因此一直留在「服务」里。
	for F in $(find -L "$ROOT" -type f -path '*/menu.d/*.json' 2>/dev/null); do
		sed -i "s#\"$OLD#\"$NEW#g" "$F" && CNT=$((CNT + 1))
	done
	if [ "$CNT" -eq 0 ]; then
		echo "menu: $NAME -> $NEW (0 files; no menu.d under $ROOT)"
	else
		echo "menu: $NAME -> $NEW ($CNT files)"
	fi
}

# 菜单位置调整：将常见高频代理、存储/影音与网络入口归位到对应分类下；
# netbird 与 uugamebooster 已分别在自建 fork 内直接迁移到 admin/vpn/，无需构建期再改。
RELOCATE_MENU "nikki" "$(PKG_DIR "luci-app-nikki" || true)" \
	"admin/services/nikki" "admin/vpn/nikki"
RELOCATE_MENU "openlist2" "$(PKG_DIR "luci-app-openlist2" || true)" \
	"admin/services/openlist2" "admin/nas/openlist2"
RELOCATE_MENU "rtp2httpd" "$(PKG_DIR "luci-app-rtp2httpd" || true)" \
	"admin/services/rtp2httpd" "admin/nas/rtp2httpd"
RELOCATE_MENU "upnp" "$(PKG_DIR "luci-app-upnp" || true)" \
	"admin/services/upnp" "admin/network/upnp"

#NATMap 上游本来就在「网络」，之前这里有个 s/network/services/g 把它搬进了
#「服务」，现在搬回去。写成显式反向替换，上游哪天又改回 services 也能纠正。
RELOCATE_MENU "natmapt" "$PACKAGE_PATH/luci-app-natmapt" \
	"admin/services/natmap" "admin/network/natmap"

#VPN 两个 Lua 界面：passwall / openclash
#
#这两个刻意留在「服务」里，不做迁移。原因是它们不只是菜单路径写在控制器里，
#还把 admin/services/<自己> 硬编码进页面内的链接和 AJAX：
#  · passwall 的 api.url() 是状态轮询、日志窗口、节点跳转、备份恢复共用的
#    URL 生成器（luasrc/passwall/api.lua 里 string.format("admin/services/%s",
#    appname)），只搬菜单的话整页 AJAX 全 404；
#  · openclash 有 90 处引用散在 36 个文件，含保存后的 DISP.build_url 跳转和
#    <script src> 里的 translate_js；
#改别人的代码容易在上游更新时静默失效，所以统一按上游位置放，不折腾。
#（uu 加速器已在自建 fork alexzhong233/luci-app-uugamebooster 中迁移到 admin/vpn/uuplugin；
#NetBird 已在自建 fork alexzhong233/luci-app-netbird 中迁移到 admin/vpn/netbird。）

#修复 luci-app-uugamebooster 打包期 postinst 失败
#
#上游 postinst 用绝对路径 chmod：
#	chmod +x /etc/init.d/uuplugin
#	chmod +x /usr/libexec/uuplugin/*
#打包阶段（package/install）这段脚本会被直接在宿主机上执行，此时
#/etc/init.d/uuplugin 并不存在，而该仓库的 root/usr/libexec 本身是空目录，
#于是三条 chmod 全部返回 1，post-install 以 exit code 1 结束，整个构建挂在：
#	package/Makefile:164: package/install] Error 1
#	include/toplevel.mk:268: world] Error 2
#处理方式：仅在 Package/*/postinst 块内为 chmod 加 2>/dev/null 容错、末尾补 exit 0，
#再用 IPKG_INSTROOT 守卫让脚本只在设备上真正执行（避免全局匹配 endef 误伤
#其他 define 块）。注意 Makefile 里必须写成 $$IPKG_INSTROOT，单写 $ 会被 make
#当成变量展开，守卫条件会永久成立。
#
#另外把 DEPENDS 里的 +libstdcpp6 换成 +libstdcpp：新版 OpenWrt 已经把 C++ 标准库
#包改名（package/libs/toolchain 里只有 define Package/libstdcpp）。保留旧名会打出
#	WARNING: ... luci-app-uugamebooster/Makefile has a dependency on
#	'libstdcpp6', which does not exist
#依赖不满足时 defconfig 会把这个包降成 is not set，固件里就没有 UU 页面了。
UUGAME_MAKEFILE=$(find "$PACKAGE_PATH" -maxdepth 3 -type f \
	-path "*luci-app-uugamebooster*/Makefile" 2>/dev/null | head -1)

if [ -n "$UUGAME_MAKEFILE" ]; then
	echo " "
	if python3 - "$UUGAME_MAKEFILE" <<'PY'
import io
import re
import sys

path = sys.argv[1]
src = io.open(path, encoding="utf-8").read()

src = src.replace("+libstdcpp6", "+libstdcpp")

pat = re.compile(r"(^define Package/[^\n]*/postinst\n)(.*?)(^endef$)", re.M | re.S)
m = pat.search(src)
if not m:
    sys.exit("uugamebooster postinst block not found")

body = m.group(2)
if "IPKG_INSTROOT" not in body:
    if "#!/bin/sh\n" not in body:
        sys.exit("uugamebooster postinst shebang not found")
    body = body.replace("#!/bin/sh\n", "#!/bin/sh\n[ -n \"$$IPKG_INSTROOT\" ] && exit 0\n", 1)

lines = []
for line in body.splitlines():
    if line.startswith("chmod +x ") and "2>/dev/null" not in line:
        line = line + " 2>/dev/null"
    lines.append(line)
if not lines or lines[-1].strip() != "exit 0":
    lines.append("exit 0")
new_body = "\n".join(lines) + "\n"

src = src[:m.start(2)] + new_body + src[m.end(2):]
io.open(path, "w", encoding="utf-8", newline="\n").write(src)
PY
	then
		echo "uugamebooster has been fixed!"
	else
		echo "uugamebooster fix failed; continuing!"
	fi
fi

#sing-box 用官方 feeds 版，但要去掉 naive_outbound 依赖
#
#feeds 的 sing-box full 变体把 with_naive_outbound 写成定值（def_bool y），
#并且 DEPENDS 到 libcronet —— 那是 Chromium 的 net 栈，构建要下载一份
#700 MB 的 clang、PGO 剖面和 gn/ninja，还要几十 GB 磁盘，GitHub Runner 直接
#撑不下去。我们根本不需要它：passwall 只用 sing-box 跑 hysteria2/tuic 这类
#出站，NaiveProxy 自己有独立客户端（INCLUDE_NaiveProxy 也是关的）。
#
#两处必须一起改：
#  · DEPENDS 里的 +SING_BOX_BUILD_NAIVE_OUTBOUND:libcronet
#  · Kconfig 里的 config SING_BOX_BUILD_NAIVE_OUTBOUND / def_bool y
#    （无 prompt 的符号在 .config 里改不动，只能从 Kconfig 删除）
#删完之后 GO_PKG_TAGS 里 $(if $(CONFIG_SING_BOX_BUILD_NAIVE_OUTBOUND),...) 自然
#变空，sing-box 回到纯 Go 编译。改完用 grep 兜底：上游哪天换了写法就直接失败，
#而不是悄悄把 Chromium 拖回构建。
#
#顺手把 full 变体里四个路由器上用不到的 tag 也摘掉：cloudflared（Cloudflare
#隧道客户端）、openconnect、openvpn、usbip —— 它们在官方版里是硬编码常开的，
#光 cloudflared 就是十几 MiB 的 Go 代码。viking 那份本来就没带这些，体积才对得上。
SINGBOX_MK="$FEEDS_PATH/packages/net/sing-box/Makefile"
if [ -f "$SINGBOX_MK" ]; then
	echo " "
	sed -i \
		-e 's/ +SING_BOX_BUILD_NAIVE_OUTBOUND:libcronet//' \
		-e '/^[[:space:]]*config SING_BOX_BUILD_NAIVE_OUTBOUND$/,/^[[:space:]]*depends on /d' \
		-e '/^[[:space:]]*with_cloudflared[[:space:]]*\\$/d' \
		-e '/^[[:space:]]*with_openconnect[[:space:]]*\\$/d' \
		-e '/^[[:space:]]*with_openvpn[[:space:]]*\\$/d' \
		-e '/^[[:space:]]*with_usbip[[:space:]]*\\$/d' \
		"$SINGBOX_MK"
	if grep -q 'SING_BOX_BUILD_NAIVE_OUTBOUND:libcronet' "$SINGBOX_MK" ||
		grep -qE '^[[:space:]]*config SING_BOX_BUILD_NAIVE_OUTBOUND$' "$SINGBOX_MK"; then
		echo "::error::feeds sing-box still pulls libcronet; the Makefile layout changed" >&2
		exit 1
	fi
	echo "sing-box: naive_outbound (libcronet) + cloudflared/openconnect/openvpn/usbip tags removed"
fi

#从设备默认包列表里去掉 luci-i18n-athena-led-zh-cn
#
#上游 target/linux/qualcommax/image/ipq60xx.mk 里 jdcloud_re-cs-02 的
#DEVICE_PACKAGES 写死了 luci-app-athena-led 和 luci-i18n-athena-led-zh-cn。
#后者是上游 1.0 界面包用 luci.mk 拆出来的 i18n 包；我们把界面换成
#577090447 的 2.5.0 版（用 package.mk 打包，中文 lmo 由 install 段直接装，
#不拆独立 i18n 包），这个包就不存在了。DEVICE_PACKAGES 会经 defconfig 写进
#.config，于是在打 target-dir 时 apk 报：
#	ERROR: unable to select packages:
#	  luci-i18n-athena-led-zh-cn (no such package)
#只能从设备定义这一层去掉，光改 Config 是没用的。
ATHENA_IMAGE_MK="$TARGET_PATH/linux/qualcommax/image/ipq60xx.mk"
if [ -f "$ATHENA_IMAGE_MK" ]; then
	echo " "
	if sed -i 's/ *luci-i18n-athena-led-zh-cn//g' "$ATHENA_IMAGE_MK"; then
		echo "athena-led i18n package dropped from DEVICE_PACKAGES"
	fi
fi


#放行 git 源的 PKG_MIRROR_HASH（目前只有 firewall4）
#
#firewall4 是 git 源：tarball 由 `git clone --filter=blob:none` + `git archive`
#+ 把 .git 塞进 tar 现场生成，而 .git 的内容（pack 布局、refs）随 git 版本而变。
#上游每次 bump 版本时会顺手写一个在该环境算出来的 PKG_MIRROR_HASH，我们这种
#"手上没有现成 tarball、只能现场重打包"的构建机算出来必然对不上：
#
#	Hash of the local file firewall4-2026.11.08~3722eadc.tar.zst does not match
#	  (file: a95c6cfe..., requested: 70cbaec5...)
#	    ERROR: package/network/config/firewall4 failed to build.
#
#上游自己的构建机 dl/ 里早有那个文件，永远走不到重打包这条路径，所以这个问题
#他们通常不会遇到。sources.openwrt.org 上也没有对应文件（404），download.pl
#拿不到镜像版，只能 clone。
#
#PKG_SOURCE_VERSION 是完整 SHA，checkout 出来的源码仍然是确定的，所以这里放行
#（download.mk 生成的脚本本身就认 "skip"）。第一次构建会把生成好的 tarball 落进
#dl/，被 dl 缓存收走，之后就不用再重打包了。
ALLOW_MIRROR_HASH() {
	local NAME=$1 MK=""
	# firewall4 在 package/network/config/ 下面，不在 package/ 顶层，
	# 所以先按「相对 package/ 的路径」试，再退回按包名在 feeds 里找。
	if [ -f "$PACKAGE_PATH/$NAME/Makefile" ]; then
		MK="$PACKAGE_PATH/$NAME/Makefile"
	else
		MK="$(PKG_DIR "$NAME")/Makefile"
	fi
	if [ ! -f "$MK" ]; then
		echo "mirror-hash: $NAME 未找到，跳过"
		return 0
	fi
	if ! grep -q '^PKG_MIRROR_HASH:=' "$MK"; then
		echo "mirror-hash: $NAME 没有 PKG_MIRROR_HASH，跳过"
		return 0
	fi
	if grep -q '^PKG_MIRROR_HASH:=skip$' "$MK"; then
		echo "mirror-hash: $NAME 已是 skip"
		return 0
	fi
	sed -i 's/^PKG_MIRROR_HASH:=.*/PKG_MIRROR_HASH:=skip/' "$MK"
	echo "mirror-hash: $NAME -> skip（源码仍由 PKG_SOURCE_VERSION 的完整 SHA 固定）"
}

ALLOW_MIRROR_HASH "network/config/firewall4"

#diskman 磁盘列表：分区条把整张表撑爆
#上游 luasrc/view/diskman/disk_info.htm 里，分区条那行写死 colspan="15"，而磁盘表
#只有 8 列（路径/型号/序列号/容量/温度/分区表/SATA/健康），浏览器会给表格补出 7 个
#空列；再加上每一段用 inline-block，标签文字会算进表格最小宽度。结果是整张表比
#窗口还宽：表头只占前 8 列、右边空一大片，容量/温度/分区表/健康几列直接被挤到屏幕
#外，分区条自己也被切断。
#改法：colspan 取实际列数、td 加 overflow:hidden（自成 BFC，包住 float 也算高度）、
#分段改 float + 省略号。改动分散在 4 处，整份替换比 sed 可靠。
DISKMAN_DIR="$(PKG_DIR "luci-app-diskman")"
DISKMAN_VIEW="$DISKMAN_DIR/luasrc/view/diskman/disk_info.htm"
if [ -f "$DISKMAN_VIEW" ] && [ -f "$SCRIPTS_DIR/patches/diskman/disk_info.htm" ]; then
	FIX "diskman" "$DISKMAN_DIR" cp -f "$SCRIPTS_DIR/patches/diskman/disk_info.htm" "$DISKMAN_VIEW"
fi

# Xbox 下载助手：上游 Makefile 写了 +dnsmasq 与 +nftables，会与 GENERAL.txt 的 dnsmasq-full
# 冲突或触发虚拟包依赖校验告警；改为按 Kconfig 条件依赖真实包，保持上游运行期逻辑原样。
XBOX_DIR="$PACKAGE_PATH/luci-app-xboxdownload-openwrt"
XBOX_MK="$XBOX_DIR/feed/luci-app-xboxdownload-openwrt/Makefile"
if [ -d "$XBOX_DIR" ]; then
	if [ ! -f "$XBOX_MK" ]; then
		echo "::error::luci-app-xboxdownload-openwrt Makefile missing at $XBOX_MK" >&2
		exit 1
	fi
	if ! grep -q 'PACKAGE_dnsmasq-full:dnsmasq-full' "$XBOX_MK"; then
		sed -i 's/ +dnsmasq / +PACKAGE_dnsmasq-full:dnsmasq-full +!PACKAGE_dnsmasq-full:dnsmasq /' "$XBOX_MK"
	fi
	if ! grep -q 'PACKAGE_nftables-json:nftables-json' "$XBOX_MK"; then
		sed -i 's/ +nftables / +PACKAGE_nftables-json:nftables-json +!PACKAGE_nftables-json:nftables-nojson /' "$XBOX_MK"
	fi
	if ! grep -q 'PACKAGE_dnsmasq-full:dnsmasq-full' "$XBOX_MK" || \
	   ! grep -q 'PACKAGE_nftables-json:nftables-json' "$XBOX_MK"; then
		echo "::error::xboxdownload dnsmasq-full/nftables-json dependency patch failed" >&2
		exit 1
	fi
	echo "xboxdownload: adapted DEPENDS for dnsmasq-full and nftables-json"
fi


