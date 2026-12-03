#!/bin/sh
# 阻断公网入站经 Docker NAT 绕过 fw4 直连宿主机 Docker 映射端口（如数据库/缓存）
command -v iptables >/dev/null 2>&1 || exit 0
iptables -L DOCKER-USER -n >/dev/null 2>&1 || exit 0

WAN_DEV="$(uci -q get network.wan.device 2>/dev/null)"
for DEV in pppoe-wan "$WAN_DEV"; do
	[ -n "$DEV" ] || continue
	if ! iptables -C DOCKER-USER -i "$DEV" -m conntrack ! --ctstate RELATED,ESTABLISHED -j DROP 2>/dev/null; then
		iptables -I DOCKER-USER 1 -i "$DEV" -m conntrack ! --ctstate RELATED,ESTABLISHED -j DROP 2>/dev/null || true
	fi
done
exit 0
