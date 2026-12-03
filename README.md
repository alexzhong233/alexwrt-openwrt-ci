# alexwrt 雅典娜 RE-CS-02 固件

京东云雅典娜 `jdcloud_re-cs-02` 的 OpenWrt 双线构建仓库，每日自动编译，也可以在 Actions 页面手动触发：

| 构建线 | 工作流 | 上游源码与分支 | 设备配置 | 定时（北京时间） |
|---|---|---|---|---|
| OWRT 主线 | `.github/workflows/ALEXWRT.yml` | `VIKINGYFY/immortalwrt`（`owrt`） | `Config/IPQ60XX-OWRT-WIFI-YES.txt` | 每天 06:17 |
| LIBWRT 线 | `.github/workflows/LIBWRT.yml` | `LiBwrt/LibWrt`（`25.12-nss`） | `Config/IPQ60XX-LIBWRT-WIFI-YES.txt` | 每天 08:47 |

- 后台地址：`192.168.88.1`
- root 密码：不预设（**注意**：LibWrt 基线无默认密码，LuCI 打开直接进入、SSH 为空密码，刷完请立即执行 `passwd` 或到「系统 → 管理权」设密）
- 固件信息里的时间是编译开始时间，方便核对上游源码提交时间

## 构建入口

| 项目 | 位置 |
|---|---|
| 工作流 | `.github/workflows/ALEXWRT.yml`、`LIBWRT.yml`（调度入口）、`WRT-CORE.yml`（实际编译，被调用） |
| 设备配置 | `Config/IPQ60XX-OWRT-WIFI-YES.txt` / `Config/IPQ60XX-LIBWRT-WIFI-YES.txt`（均在 `GENERAL.txt` 之后写入，同名项以板级为准） |
| 软件包处理 | `Scripts/Packages.sh` |
| 构建期设置 | `Scripts/Settings.sh`（后台地址、主机名）、`Scripts/Handles.sh`（主题与插件修补） |
| 固件文件注入 | `Files/RE-CS-02/` |

手动运行有两个入参：`PACKAGE`（每行一个额外 `CONFIG_PACKAGE_*`）和 `TEST`（只生成配置、不编译固件）。

配置名结尾的 `-WIFI-YES` 不能省。`WRT-CORE` 从配置名末尾取 WIFI 标记写进固件文件名，不带后缀会变成 `...-none-<日期>.bin`。

### 编译期断言

`Scripts/Packages.sh` 里每次 `git clone` 都走统一的 `clone_repo`，任何一个仓库拉不到就直接中断构建，不再带着缺失的包往下编。`UPDATE_PACKAGE` 的 `pkg` 提取模式还会检查提取结果是否为空。

`WRT-CORE` 在 `make defconfig` 之后有一步 `Verify Package Selection`，把配置里要求 `=y` 的包和最终 `.config` 逐条比对：

- **自建包整行消失**（`Scripts/Packages.sh` 里 clone 的那些）→ 直接失败，因为这说明克隆或目录提取没成功。
- **依赖不满足 / 被降级成 `=m` / 平台本来就没有**（例如 `kmod-*`）→ 只打 `::warning::`，不阻断构建，日志里能看到完整清单。

确属正常、不想每次告警的包，写进 `Config/verify-ignore.txt`（一行一个包名，文件不存在也没关系）。

## Wi-Fi 默认值

无线仍然走上游机制：首次启动时由 `/sbin/wifi config`（内部执行 `ucode /lib/wifi/mac80211.uc`）按硬件生成 `/etc/config/wireless`，三个 radio 各自一套。定制项是 SSID、国家码、信道和 HT 模式的兜底值，由 `Scripts/Handles.sh` 在构建期打补丁：

| 频段 | 硬件 | 默认 SSID | 信道 | HT 模式 |
|---|---|---|---|---|
| 2.4 GHz | SoC 内置 ath11k | `alexwrt-jdcloud-2.4g` | 6 | HE20 |
| 5.2 GHz | PCIe ath11k 4x4（DTS 里 `pci17cb,1104`） | `alexwrt-jdcloud-5.2g` | 36 | HE160 |
| 5.8 GHz | SoC 内置 ath11k 2x2 | `alexwrt-jdcloud-5.8g` | 161 | HE80 |

国家码 `US`，加密 `psk2+ccmp`（WPA2-PSK），密码 `12345678`（两条线均由 `Scripts/Handles.sh` 在构建期强制写入兜底值，包括兼容新版 `set_section()` 布局与覆盖 LibWrt 默认的无密码开放热点头）：

```ucode
set ${si}.ssid='${defaults?.ssid || "alexwrt-jdcloud-" + band_suffix}'
set ${si}.encryption='${defaults?.encryption || 'psk2+ccmp'}'
set ${si}.key='${defaults?.key || (band_name == '6g' ? "" : "12345678")}'
set ${s}.country='${country || "US"}'
```

信道和 HT 模式是显式覆盖的：2.4G 固定为标准非重叠信道 6 与 HE20（更抗干扰），而上游对 5G 把 `max_width` 截到 80，所以 PCIe 卡的 5.2G（信道 36）在补丁里显式指定为 HE160。频段后缀跟信道走——36 属 U-NII-1（5.2G），161 属 U-NII-3（5.8G）；PCIe 那块由 `match(phy.path, /pci/)` 识别，SoC 内置 phy 一个设备同时供 2.4G 和 5.8G 两个 band。

**这个改动只影响“生成配置文件”那一刻。** `radio_exists()` 会跳过已经存在的 radio，所以保留配置升级时不会覆盖你改过的 SSID；只有全新刷机（或不保留配置）才会看到新默认值。当前值可以在路由器上 `uci show wireless | grep -E 'ssid|key'` 查。

早期有一个首启脚本 `99-alexwrt-wireless` 会改 SSID 和密码，已删除：它在「无线还没就绪」时返回 1，而 `uci_apply_defaults` 只删除返回 0 的脚本，于是脚本被留下来每次启动重试；重试一旦成功，就会把用户改过的无线设置覆盖回默认值。改默认值请继续用构建期补丁这条路，不要退回运行时脚本。

## 固件内置内容

- OpenAppFilter：`appfilter`、`kmod-oaf`、`luci-app-oaf` 和中文翻译，页面在「服务 -> 应用过滤」。
- 雅典娜 LED、Harbor File、UU 游戏加速（菜单在「VPN -> UU 加速器」）、KMS、`openlist2`（`openlist2` + `luci-app-openlist2` 预装进固件）、原生 `Lucky`（`lucky` + `luci-app-lucky` + 中文翻译，提供 DDNS、ACME 证书与 HTTPS 反向代理）。qBittorrent **不在固件里**，由下面的「服务合集」页面按需安装。
- Docker、Docker Compose、服务合集页 [`luci-app-hub`](https://github.com/alexzhong233/luci-app-hub)：
  收进 5 个服务页签——qBittorrent / OpenList / 1Panel / WorkBuddy2API / Magpie。
  qBittorrent 可选原生官方版、原生增强版（EE）、容器官方版、容器增强版；OpenList 可选
  feeds 版、openlist2、容器版；1Panel 和 WorkBuddy2API 各有本地/容器两套；Magpie 仅提供页签并在页面点击安装时拉取 Docker 镜像（`ghcr.io/yetone/magpie`）。数据目录优先挂 `/mnt/sda1`，切换运行方式不丢配置。
  另内置 NetBird LuCI、原生 WireGuard 协议与状态页（`kmod-wireguard`、`wireguard-tools`、`luci-proto-wireguard`、`rpcd-mod-wireguard`）、FullConeNAT（OWRT 线带 `fullconenat-sonic`，LibWrt 线带 `kmod-nft-fullcone`）、RTP2HTTPD、软件包管理器、SysTools，以及自建 eMMC 寿命监控 `luci-app-emmc-health`（「状态 → 概览」卡片与「状态 → eMMC 寿命」详情页）；同时通过 `Files/RE-CS-02/etc/firewall.d/99-docker-wan-block.sh` 默认阻止公网经 Docker NAT 绕过 `fw4` 访问容器映射端口（由 `98-alexwrt-tuning` 首次启动自动注册）。
- NSS：
  - **OWRT 线**：`nss-firmware`、`kmod-nss-wifi-drv`、`ATH11K_NSS_WIFI` 来自上游；自建状态页 `luci-app-nss-status` 在「状态 -> NSS 卸载」，读 `nss-wifi-drv` 的 debugfs。
  - **LIBWRT 线**：`nss-firmware`、`kmod-qca-nss-drv`、`kmod-qca-nss-ecm` 与 `ATH11K_NSS_SUPPORT` 来自上游与 `nss_packages` feed；同样使用双后端自建状态页 `luci-app-nss-status` 查看核心负载与 ECM 加速流数，并配合 `luci-app-nssecm` 调整 ECM 加速引擎。
- 默认进 rootfs 的代理与管理组件：NetBird、PassWall、Nikki（含 `mihomo-meta`）、Dockerman。
- 暂不编译也不进固件（`=n`）：OpenClash、`luci-app-subgen`、HomeProxy、PassWall2、`luci-app-partexp`、ZeroTier、易有云文件管理器、qBittorrent 本体、`luci-app-netwizard`（不兼容 IPQ6018 DSA 接口，已移除），以及旧的 `luci-app-1panel` / `luci-app-workbuddy2api` 独立页面（功能已并入 `luci-app-hub`）。
- NetBird 使用原生 CLI，`netbird up` 不做任何参数包装，行为由 LuCI 的 NetBird 页面决定。

软件包在 CI 里由 `Scripts/Packages.sh` 下载进编译树，仓库不保存编译好的 `.apk`。历史逐包审计与对照文档已归档在 [backup/docs/SOFTWARE-AUDIT.md](backup/docs/SOFTWARE-AUDIT.md)。

## 刷机后：PassWall 的 Geo 规则（必做一次）

保留配置升级后，PassWall 的分流节点会失效，日志里是这一句：

```
* 缺少Geo规则文件，TCP Sing-Box分流节点无法正常使用！
```

原因是 Geo 数据文件不在 `/etc/config/` 里，而在 `/usr/share/v2ray/`（`geoip.dat`、`geosite.dat`），属于 overlay 层。`sysupgrade` 会清空整个 overlay，所以每次刷机都会丢；`keep.d` 也覆盖不到这个路径。分流节点（如 `Doyo 专用分流`）强依赖 `geosite.dat`，缺了它 sing-box 的域名分流规则直接不可用。

处理方式：LuCI → 服务 → PassWall → **规则管理** → 手动更新。`Geosite 更新URL` 选 **`MetaCubeX/geosite (CDN)`**（`LoyalSolder` 的 CDN 源实测会失败）。更新完核对：

```sh
ls -lh /usr/share/v2ray/geo*.dat
# geoip.dat   约 15.7 MB
# geosite.dat 约 4.2 MB
```

两个文件都在就说明好了；`/tmp/etc/passwall_tmp/geodata/` 里那两个只是指向它们的符号链接，不用管。

规则管理点不动时手动下载（目录就是 `/usr/share/v2ray/`）：

```sh
curl -L --connect-timeout 10 -o /usr/share/v2ray/geosite.dat \
  https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geosite.dat
# jsdelivr 不通时换镜像
curl -L -o /usr/share/v2ray/geosite.dat \
  https://ghfast.top/https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/release/geosite.dat
/etc/init.d/passwall restart
```

几点补充：

- **只有 `geosite.dat` 是必需的**（4.2 MB）。`geoip.dat` 有 15.7 MB，而 IP 层分流的国内网段已由 `chnroute`（约 137 KB）覆盖，不下也能用。
- 目前没有把这些文件打进固件，因为会让镜像涨 20 MB；如果以后想彻底免掉这一步，把 `geosite.dat` 放进 `Files/RE-CS-02/usr/share/v2ray/` 即可。
- 开关 PassWall 统一用 `/etc/init.d/passwall restart`。`start` 会撞上「Upgrade or overload residue is detected」而跳过完整初始化，表现是 `ip rule` 里没有 `999: from all fwmark 0x50535731 lookup 999`、`ip route show table 999` 报 `FIB table does not exist`，看起来像代理坏了其实只是没起来。
- 排查透明代理是否真的生效，别只看 `nft list ruleset | grep psw`（那 100 多条大多是 set 定义）。看 `chain PSW_MANGLE` 里的计数器是否在涨，再看 `ip route show table 999` 有没有 `local default dev lo scope host`——这条 local 路由是 tproxy 把包交回本地进程的唯一通路，缺了就是「规则全对、代理全废」。

## 软件源与固件文件

- 软件源保留上游默认：`/etc/apk/repositories.d/distfeeds.list` 由 base-files 在编译时按 `feeds.conf.default` 自动生成，仓库不覆盖它。
- 自定义源按线二选一：仓库的 `Files/RE-CS-02/etc/apk/repositories.d/` 下放着 `customfeeds.list.owrt`（南京大学 ImmortalWrt 镜像）与 `customfeeds.list.libwrt`（仅含注释的空模板，避免混用 ImmortalWrt 源导致 `UNTRUSTED signature` 或 `kmod-*` ABI 冲突），构建时由 `WRT-CORE.yml` 按配置选定一份重命名为 `customfeeds.list` 并删除另一份。iStore 的源由 `luci-app-store` 自带的 `compat.list` 提供。
- 每次编译产出两个镜像：`...-squashfs-factory.bin`（首次刷机/救砖，走 U-Boot 或原厂 web 后台）和 `...-squashfs-sysupgrade.bin`（系统内升级）。两者内容一致，只是封装不同。

## 脚本

NetBird 兼容守护来自独立仓库 [`luci-app-netbird-tools`](https://github.com/alexzhong233/luci-app-netbird-tools)（页面 + 三个脚本打包在一起，不再由固件 files 覆盖层提供），由 `/etc/config/netbird-passwall-compat` 的 `mode` 显式开关（默认 `off`）；其他脚本只在明确执行命令后才检查或修改配置。

### NetBird 兼容守护

`netbird-passwall-compat-watch` 是固件里唯一的常驻守护：用 `nft monitor` 订阅 nftables 规则变更，NetBird 重建 prerouting 链后立即补回 PassWall 的 mark 豁免；另有 60 秒兜底检查，因为 netlink 缓冲溢出（ENOBUFS）会静默丢事件。

改规则的实现放在 `/usr/bin/netbird-passwall-compat.sh`，由守护以 `--once` 调用，也可以手动单次执行；它不再单独注册 procd 服务——早先的轮询服务与事件守护共用同一把补丁锁，同时开等于互相抵消，已移除。

```sh
/usr/bin/netbird-compat-ctl status        # 当前模式、进程数、wt0 规则数
/usr/bin/netbird-compat-ctl mode watch    # 启用事件守护
/usr/bin/netbird-compat-ctl mode off      # 关闭（默认）
/usr/bin/netbird-compat-ctl watchdog 60   # 兜底间隔，0 关闭
```

LuCI 里是「VPN → NetBird 工具」，能看状态、切模式、立即补一次规则、重建 wt0 转发、查日志。

`wt0` 的两条转发规则由 NetBird 运行时插进 `inet fw4`，执行 `/etc/init.d/firewall restart` 会被冲掉，之后 `/etc/init.d/netbird restart` 即可恢复。

### UU 游戏加速器的「正在注册」

`luci-app-uugamebooster` 的状态页要三个条件同时成立才显示 Ready：进程存在、与网易控制服务器有 ESTABLISHED 连接、注册记录 `/tmp/uu/activate_status` 非空。前两个重启后能自行恢复，第三个不能——文件在 tmpfs，重启即清空；而注册事实存在网易云端，服务端认为设备已注册就不会让插件重写它。

结果是：**重启后 LuCI 一直显示「正在注册」，但加速本身是正常的**。别用页面判断，看这两条：

```sh
/usr/libexec/uuplugin/uu-detect          # boosted= 后面有设备 IP 就是在加速
cat /proc/net/dev | grep tun             # 隔 10 秒看两次，tun163 的 RX/TX 在涨就是流量真的走了隧道
```

这个问题在 OEM 构建上已经处理（`8693454`）：厂商版本来就不依赖那个文件，现在只要进程在、与网易的长连接已建立就显示就绪，绑定状态以 App 为准。通用版（`arch=auto`）仍按三条件判定，重启后会一直显示「正在注册」——`activate_status` 只在首次绑定时写一次，之后永不更新。

它只影响展示：`ip rule` 的 `from <设备IP> lookup <表>`、`table 179` 里的 `dev tun163` 路由、`/proc/net/dev` 的字节增长全都不依赖那个文件，手机 App 侧也能正常绑定。

两个容易误判的地方：`nft list tables | grep XU_ACC` 为空是正常的（OEM 构建只建策略路由，不建这些表）；两次 `uu-detect` 的 `cloud=` 地址不同也正常（有多个控制节点，取第一条 ESTABLISHED）。

### UU 加速器与 PassWall 的 DNS 冲突

UU 加速某台设备时，会动两类规则来抢 DNS：

| 层 | UU 插入的规则 | 后果 |
|---|---|---|
| IPv4 | `nat PREROUTING` 最前面 `-p udp --dport 53 -j DNAT --to-destination 8.8.8.8` | 设备发往路由器 `192.168.88.1` 的 DNS 被改到 8.8.8.8，而 8.8.8.8 又被 UU 的 `table 179` 指进 `tun163` 游戏隧道 → 查询被丢或拿到 GFW 投毒结果 |
| IPv6 | `ip6tables filter` 的 INPUT / FORWARD 各一条 `-p udp --dport 53 -m mac --mac-source <MAC> -j DROP` | UU 不支持 IPv6，就把被加速设备的 IPv6 DNS 直接封死 |

**关键差别：UU 停止加速会清掉 `ip rule`、`tun163` 和 nat 规则，但不会清 ip6tables 里那两条 DROP。** 所以「用 UU 加速过一次」之后，这台设备的 IPv6 解析会一直失败到下次重启，而且没有任何提示——浏览器走 DoH 照常能开网页，只有系统解析和命令行工具受影响。

这两件事现在由插件自己做。本仓库拉的是 [fork 版 `luci-app-uugamebooster`](https://github.com/alexzhong233/luci-app-uugamebooster)（见 `Scripts/Packages.sh` 的 `UPDATE_PACKAGE`），菜单已移至「**VPN → UU 加速器**」，内置共存引擎（2.4.1 起已将各代理共存逻辑统一收进 `uu-sync.d/*.sh`，涵盖 PassWall / OpenClash / Nikki / HomeProxy / UA3F，原独立脚本 `uu-passwall-sync` 已删除）：`/etc/init.d/uuplugin` 在 `passwall_mode=cooperative`（默认）且 `/etc/config/passwall` 存在时启动它，每 `passwall_interval`（默认 5 秒）把「发往路由器自己的 UDP/53」的 `RETURN` 顶回 `nat PREROUTING` 第 1 位，并删掉 `ip6tables filter` 里那两条 DROP。

几个与旧脚本不同的地方：

- 按设备逐一处理（`-s <ip>` / `--mac-source <MAC>`），不是一律放行 53 端口；
- 判据是「同一台设备的第一条 dport 53 规则是不是 RETURN」——UU 每次开始加速都会把自己的 DNAT `-I` 到第 1 位，只查「RETURN 存在」会误判成已生效；
- 关掉集成或停服务时会把插进去的规则收干净，不留残余。

开关在 LuCI 的「VPN → UU 加速器 → PassWall」，状态页会显示当前豁免了几台被加速设备。

早先独立的 `uu-dns-guard`（`/usr/bin/uu-dns-guard.sh` + `/etc/init.d/uu-dns-guard`）已从固件删除：它一直是默认不启用，功能与插件重复，而且只做全局放行、不区分设备。如果某个旧固件曾 `enable` 过它，升级后 `/etc/rc.d` 里可能留下一个指向已删文件的符号链接，`rm -f /etc/rc.d/S99uu-dns-guard` 即可。

不开这个集成也有办法绕开：把设备的 DNS 收敛到 IPv4 的 `192.168.88.1`（或直接关掉网卡的 IPv6），IPv6 DNS 那条路本来就已经通过 `uci set dhcp.lan.ra_dns='0'` 停止下发了。

### 升级辅助（归档工具）

以下辅助脚本已归档在 [backup/tools/](backup/tools/)，不预装进固件：

| 脚本 | 作用 |
|---|---|
| `export-router-state.sh` | 升级前导出软件包清单、UCI 配置、服务状态和脚本；默认按键名和值特征启发式脱敏，`INCLUDE_SECRETS=1` 才原样导出 |
| `restore-package-list.sh` | 按清单重装软件包，不恢复配置、Docker 卷、证书和令牌 |

早期版本提供的 `netbird up --disable-dns` 包装器、`netbird-dns-guard.sh`、`netbird-dnsmasq-wt0-fix.sh`、`netbird-passwall-diagnose.sh` 和 `netbird-passwall-lan-fix.sh` 已移出固件，源码保留在 [backup/netbird-legacy/](backup/netbird-legacy/)。


## 目录

| 目录 | 内容 |
|---|---|
| `.github/workflows/` | 编译入口、复用工作流、旧 Release 与缓存清理 |
| `Scripts/` | 构建期脚本（软件包下载、设置注入、上游修补） |
| `Config/` | 设备与软件包配置 |
| `Files/RE-CS-02/` | 直接注入固件 rootfs 的文件 |
| `backup/` | 已归档的基线对比、历史文档、旧版 LuCI/NetBird 与辅助工具脚本 |

## 上游与刷机

- OWRT 主线源码：<https://github.com/VIKINGYFY/immortalwrt.git>（`owrt` 分支）
- LIBWRT 线源码：<https://github.com/LiBwrt/LibWrt.git>（`25.12-nss` 分支）
- 高通 U-Boot（沉心）：<https://github.com/chenxin527/uboot-qsdk12.5-build.git>
- 高通 U-Boot（小猪）：<https://github.com/1980490718/u-boot-2016.git>
