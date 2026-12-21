# alexwrt 雅典娜 RE-CS-02 固件

京东云雅典娜 `jdcloud_re-cs-02` 的 OpenWrt 双线构建仓库：每日自动编译，也可在 Actions 手动触发。固件信息里的时间是编译开始时间，用于核对上游提交。

## 一、双线构建

| 构建线 | 工作流 | 上游 / 分支 | 内核 | 设备配置 | 定时（北京时间） |
|---|---|---|---|---|---|
| OWRT 主线 | `ALEXWRT.yml` | `VIKINGYFY/immortalwrt` / `owrt` | 6.18 | `Config/IPQ60XX-OWRT-WIFI-YES.txt` | 每天 06:17 |
| LIBWRT 线 | `LIBWRT.yml` | `LiBwrt/LibWrt` / `25.12-nss` | 6.12 | `Config/IPQ60XX-LIBWRT-WIFI-YES.txt` | 每天 08:47 |

配置均在 `GENERAL.txt` 之后写入，同名项以板级为准；配置名 `-WIFI-YES` 后缀不能省，决定固件文件名里的 WIFI 标记。

| 通用项 | 说明 |
|---|---|
| 后台地址 | `192.168.88.1` |
| root 密码 | 不预设。**LibWrt 基线默认空密码**（LuCI 直接进入、SSH 空密码），刷完立即 `passwd` 或到「系统 → 管理权」设密 |

手动触发两个入参：`PACKAGE`（每行一个额外 `CONFIG_PACKAGE_*`）、`TEST`（只生成配置、不编译固件）。

构建入口：

| 项 | 位置 |
|---|---|
| 调度 | `ALEXWRT.yml`、`LIBWRT.yml` |
| 实际编译 | `WRT-CORE.yml`（被调用） |
| 设备配置 | `Config/IPQ60XX-{OWRT,LIBWRT}-WIFI-YES.txt` |
| 软件包处理 | `Scripts/Packages.sh` |
| 构建期设置 | `Scripts/Settings.sh`（后台、主机名）、`Scripts/Handles.sh`（主题、插件与 Wi-Fi 补丁） |
| 固件文件注入 | `Files/RE-CS-02/` |

每次编译产出 `...-squashfs-factory.bin`（首刷/救砖）与 `...-squashfs-sysupgrade.bin`（系统内升级），内容一致、仅封装不同；软件源保留上游默认 distfeeds，iStore 源由 `luci-app-store` 自带 `compat.list` 提供。

## 二、Wi-Fi 出厂预设

`Scripts/Handles.sh` 构建期打补丁，首启由 `/sbin/wifi config` 按硬件生成三个 radio：

| 频段 | 硬件 | SSID | 信道 | HT 模式 |
|---|---|---|---|---|
| 2.4 GHz | SoC 内置 ath11k | `alexwrt-jdcloud-2.4g` | 6 | HE20 |
| 5.2 GHz | PCIe ath11k 4x4 | `alexwrt-jdcloud-5.2g` | 36 | HE160 |
| 5.8 GHz | SoC 内置 ath11k 2x2 | `alexwrt-jdcloud-5.8g` | 161 | HE80 |

密码 `12345678`、国家码 `US`、加密 `psk2+ccmp`（WPA2-PSK）。**仅全新刷机 / 不保留配置生效**：保留配置升级会跳过已存在的 radio，不覆盖你改过的 SSID。

## 三、固件内置内容

| 类别 | 内容 |
|---|---|
| 代理 / 管理 | PassWall、Nikki（「VPN → Nikki」，含 `mihomo-meta`）、官方 AdGuardHome（`adguardhome` + `luci-app-adguardhome`）、节点体检与流量监控（`node-audit` + `luci-app-node-audit`，「VPN → 节点与流量监控」，自动识别 Nikki/OpenClash 配置 + Nikki 流量/报错采集）、NetBird（「VPN → NetBird」，含「兼容工具」页签；原生 CLI，`netbird up` 不包装）、原生 WireGuard（`kmod-wireguard` / `wireguard-tools` / `luci-proto-wireguard` / `rpcd-mod-wireguard`）、`luci-app-wg-topo`（「VPN → WireGuard 拓扑」，原生 WireGuard + Tailscale 实时星型拓扑、节点管理与二维码模板导出）、Dockerman |
| 主题 / 面板 | Aurora（默认，不装其余主题；含登录页头像去绿圈适配，并通过 `keep.d/luci-app-aurora-config` 刷机保留上传的壁纸、头像与字体）、`luci-app-vantage` 仪表盘与防火墙概览页（含 `luci-app-vantage-traffic` 单设备流量扩展及 Aurora 毛玻璃样式适配） |
| 存储 / 媒体 | `openlist2`（含 `luci-app-openlist2`，「NAS → OpenList2」）、原生 `Lucky`（DDNS / ACME / 反代）、Harbor File、KMS |
| 应用过滤 | OpenAppFilter（`appfilter` / `kmod-oaf` / `luci-app-oaf`，「服务 → 应用过滤」）、athena-led |
| 游戏 / 影音 | UU（fork 版，共存引擎，「VPN → UU 加速器」）、Xbox 下载助手（`luci-app-xboxdownload-openwrt`，「服务 → Xbox 下载助手」）、RTP2HTTPD（「NAS → RTP2HTTPD」） |
| Docker | Docker、Docker Compose、`luci-app-hub`（5 页签：qBittorrent / OpenList / 1Panel / WorkBuddy2API / Magpie；数据目录优先 `/mnt/sda1`） |
| 系统 / 网络工具 | `luci-app-systools`（speedtestcli 改走 Ookla 官方源）、`luci-app-storage-health`（「状态 → 存储健康检测」，支持 eMMC 与 USB/SATA/NVMe SMART）、UPnP（「网络 → UPnP」）、NATMap（「网络 → NATMap」） |

双线差异（均含 `luci-app-nss-status` 状态页）：

| 线 | FullCone / NSS | 软件源 |
|---|---|---|
| OWRT | `fullconenat-sonic`、`nss-firmware` + `kmod-nss-wifi-drv` + `ATH11K_NSS_WIFI` | 南京大学 ImmortalWrt 镜像（`customfeeds.list.owrt`） |
| LIBWRT | `kmod-nft-fullcone`、`qca-nss-drv` / `qca-nss-ecm` / `qca-nss-drv-pppoe` / `kmod-qca-mcs`、`sqm-scripts-nss`（`luci-app-sqm`） + `luci-app-nssecm` | 空模板，避免混源导致 `UNTRUSTED signature` / `kmod` ABI 冲突 |

不预装（`=n`）：OpenClash、`luci-app-subgen`、HomeProxy、PassWall2、`luci-app-partexp`、ZeroTier、易有云文件管理器、qBittorrent 本体、`luci-app-netwizard`、旧 `luci-app-1panel` / `luci-app-workbuddy2api`。

## 四、刷机速查

1. **PassWall Geo**：保留配置升级后 `/usr/share/v2ray/geosite.dat` 随 overlay 清空 → 规则管理选 `MetaCubeX/geosite (CDN)` 更新，再 `/etc/init.d/passwall restart`（仅 `geosite.dat` 必需）。
2. **NetBird 兼容守护**：在「VPN → NetBird → 兼容工具」页签管理，或命令行 `netbird-compat-ctl status` / `mode watch` / `mode off` / `watchdog 60`（默认 `off`，事件守护用 `nft monitor` 补回 PassWall mark 豁免）。
3. **CI 保护**：包/依赖断言（自建包缺失即失败、依赖/平台缺失仅告警，忽略表 `Config/verify-ignore.txt`）；`make download` 失败后 `-j1 V=s` 重试并阻断；缓存保存前清同前缀旧缓存。

## 五、仓库与上游

| 目录 | 内容 |
|---|---|
| `.github/workflows/` | 编译入口、复用工作流、缓存清理 |
| `Scripts/` | 构建期脚本（软件包下载、设置注入、上游修补） |
| `Config/` | 设备与软件包配置 |
| `Files/RE-CS-02/` | 直接注入 rootfs 的文件 |
| `backup/` | 归档的历史文档、旧版 LuCI/NetBird、辅助工具 |

上游与刷机链接：

- 自建 LuCI 插件合集：<https://github.com/alexzhong233/alexwrt-packages.git>（含 `luci-app-storage-health` / `luci-app-nss-status` / `luci-app-hub` / `luci-app-wg-topo` / `node-audit` / `luci-app-node-audit` 等）
- OWRT 主线：<https://github.com/VIKINGYFY/immortalwrt.git>（`owrt`）
- LIBWRT 线：<https://github.com/LiBwrt/LibWrt.git>（`25.12-nss`）
- 高通 U-Boot（沉心）：<https://github.com/chenxin527/uboot-qsdk12.5-build.git>
- 高通 U-Boot（小猪）：<https://github.com/1980490718/u-boot-2016.git>

历史逐包审计、基线对照与旧版脚本均已归档在 [`backup/`](backup/)（审计见 [`SOFTWARE-AUDIT.md`](backup/docs/SOFTWARE-AUDIT.md)）。
