#!/bin/sh
# SPDX-License-Identifier: MIT
#
# luci-app-node-audit 热部署：把本包的 root/ 与 htdocs/ 内容投到运行中的
# OpenWrt（本机或 shellrs 保存的目标路由），并清理 LuCI 缓存。
#
# 用法：
#   sh deploy.sh                                  # 部署到本机（在路由器上执行，目标 /）
#   ROOT=/tmp/rootfs sh deploy.sh                 # 部署到指定本地目录（打包/验证用）
#   NODE_AUDIT_HOST=<shellrs ID> sh deploy.sh     # 部署到 shellrs 保存的路由
#
# 主机 ID 由 `shellrs hosts list` 查；脚本不保存任何凭据。

set -e

PKG_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
ROOT_DIR=${ROOT:-/}
HOST=${NODE_AUDIT_HOST:-}

# 源（相对 PKG_DIR） 目标（路由器绝对路径） 是否保留已存在的目标文件
FILES="
htdocs/luci-static/resources/view/node-audit/main.js|/www/luci-static/resources/view/node-audit/main.js|0
root/etc/config/node_audit|/etc/config/node_audit|1
root/etc/init.d/nikki-monitor|/etc/init.d/nikki-monitor|0
root/lib/upgrade/keep.d/luci-app-node-audit|/lib/upgrade/keep.d/luci-app-node-audit|0
root/usr/libexec/nikki-monitor-worker|/usr/libexec/nikki-monitor-worker|0
root/usr/libexec/node-audit-ctl|/usr/libexec/node-audit-ctl|0
root/usr/share/luci/menu.d/luci-app-node-audit.json|/usr/share/luci/menu.d/luci-app-node-audit.json|0
root/usr/share/rpcd/acl.d/luci-app-node-audit.json|/usr/share/rpcd/acl.d/luci-app-node-audit.json|0
"

# 远端一次性建目录
if [ -n "$HOST" ]; then
	shellrs exec --stdin "$HOST" <<'EOF'
mkdir -p /www/luci-static/resources/view/node-audit /etc/config /etc/init.d \
	/lib/upgrade/keep.d /usr/libexec /usr/share/luci/menu.d /usr/share/rpcd/acl.d
EOF
fi

printf '%s\n' "$FILES" | while IFS='|' read -r src dest keep; do
	[ -n "$src" ] || continue
	src_path="$PKG_DIR/$src"
	if [ ! -f "$src_path" ]; then
		echo "缺少源文件：$src_path" >&2
		exit 1
	fi

	if [ -n "$HOST" ]; then
		if [ "$keep" = "1" ]; then
			exists=$(shellrs exec --stdin "$HOST" <<EOF
[ -e "$dest" ] && echo yes || echo no
EOF
			)
			if [ "$exists" = "yes" ]; then
				echo "保留远端已有配置：$dest"
				continue
			fi
		fi
		shellrs upload "$HOST" "$src_path" "$dest"
	else
		mkdir -p "$ROOT_DIR$(dirname "$dest")"
		if [ "$keep" = "1" ] && [ -e "$ROOT_DIR$dest" ]; then
			echo "保留本地已有配置：$ROOT_DIR$dest"
			continue
		fi
		cp -f "$src_path" "$ROOT_DIR$dest"
	fi
	echo "已部署：$dest"
done

# 可执行位
if [ -n "$HOST" ]; then
	shellrs exec --stdin "$HOST" <<'EOF'
chmod +x /etc/init.d/nikki-monitor /usr/libexec/nikki-monitor-worker /usr/libexec/node-audit-ctl
EOF
else
	chmod +x "$ROOT_DIR/etc/init.d/nikki-monitor" \
		"$ROOT_DIR/usr/libexec/nikki-monitor-worker" \
		"$ROOT_DIR/usr/libexec/node-audit-ctl" 2>/dev/null || :
fi

# 清 LuCI 缓存并重载 rpcd（让新的 ACL/menu 立即生效）
if [ -n "$HOST" ]; then
	shellrs exec --stdin "$HOST" <<'EOF'
rm -rf /tmp/luci-modulecache /tmp/luci-indexcache /tmp/luci-indexcache.* 2>/dev/null
/etc/init.d/rpcd restart >/dev/null 2>&1 || true
EOF
elif [ "$ROOT_DIR" = "/" ]; then
	rm -rf /tmp/luci-modulecache /tmp/luci-indexcache /tmp/luci-indexcache.* 2>/dev/null || :
	/etc/init.d/rpcd restart >/dev/null 2>&1 || :
else
	echo "（本地前缀部署，跳过缓存清理）"
fi

echo "部署完成：$PKG_DIR -> ${HOST:-$ROOT_DIR}"
