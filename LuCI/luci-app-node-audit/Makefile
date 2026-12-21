# SPDX-License-Identifier: MIT

include $(TOPDIR)/rules.mk

PKG_NAME:=luci-app-node-audit
PKG_VERSION:=1.0.0
PKG_RELEASE:=1
PKG_LICENSE:=MIT
PKG_MAINTAINER:=Alex Zhong <alexzhong233@users.noreply.github.com>

LUCI_TITLE:=节点与流量监控
LUCI_DESCRIPTION:=节点体检、纯净 IP 自动更新与 Nikki 流量/报错监控
LUCI_PKGARCH:=all
LUCI_DEPENDS:=+luci-base +curl +node-audit

include $(TOPDIR)/feeds/luci/luci.mk

# call BuildPackage - OpenWrt buildroot signature
