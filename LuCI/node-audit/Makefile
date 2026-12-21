# SPDX-License-Identifier: MIT

include $(TOPDIR)/rules.mk

PKG_NAME:=node-audit
PKG_VERSION:=1.0.0
PKG_RELEASE:=1
PKG_LICENSE:=MIT
PKG_MAINTAINER:=Alex Zhong <alexzhong233@users.noreply.github.com>

PKG_BUILD_DEPENDS:=golang/host
PKG_BUILD_PARALLEL:=1
PKG_BUILD_FLAGS:=no-mips16

GO_PKG:=node-audit
GO_PKG_LDFLAGS:=-s -w

include $(INCLUDE_DIR)/package.mk
include $(TOPDIR)/feeds/packages/lang/golang/golang-package.mk

define Package/node-audit
  SECTION:=net
  CATEGORY:=Network
  TITLE:=Clash/Mihomo node quality auditor & pure-IP selector
  DEPENDS:=$(GO_ARCH_DEPENDS) +ca-bundle
endef

define Package/node-audit/description
  Isolated Clash/Mihomo node liveness, latency, IP intelligence, streaming
  unlock, and Claude safety auditor with HTML/Markdown/JSON report generation.
endef

define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)
	$(CP) ./src/* $(PKG_BUILD_DIR)/
endef

$(eval $(call GoBinPackage,node-audit))
$(eval $(call BuildPackage,node-audit))
