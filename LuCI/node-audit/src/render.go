package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

func renderMarkdown(data *AuditOutput) string {
	var b strings.Builder
	esc := func(s string) string {
		s = strings.ReplaceAll(s, "|", "\\|")
		s = strings.ReplaceAll(s, "\n", " ")
		return s
	}
	fmtScore := func(ip *IPIntel) string {
		if ip == nil || ip.FraudScore == nil {
			return "N/A"
		}
		if ip.FraudRisk != "" {
			return fmt.Sprintf("%d (%s)", *ip.FraudScore, ip.FraudRisk)
		}
		return fmt.Sprintf("%d", *ip.FraudScore)
	}

	b.WriteString("# Clash 订阅逐节点质量体检报告 (路由器 v2)\n\n")
	b.WriteString(fmt.Sprintf("> 检测时间：`%s` | 存活：**%d / %d** | 唯一主出口 IP：**%d**\n\n",
		data.GeneratedAt, data.AliveCount, data.TotalNodes, data.UniqueExitIPs))

	b.WriteString("## 一、订阅源概览\n\n| 订阅源 | 总节点数 | 存活 | 离线 |\n| :--- | :---: | :---: | :---: |\n")
	for _, p := range data.ProviderOrder {
		cnt := data.ProviderStats[p]
		alive := 0
		for _, r := range data.Results {
			if r.Provider == p && r.Alive {
				alive++
			}
		}
		b.WriteString(fmt.Sprintf("| `%s` | %d | %d | %d |\n", p, cnt, alive, cnt-alive))
	}

	b.WriteString("\n## 二、存活节点逐一明细\n\n")
	b.WriteString("| # | 订阅源 | 节点名 | 延迟/丢包 | 双栈 | IPv4 / IPv6 出口 | 地区/CF | 原生/广播 | IP类型 | 欺诈分/代理标 | IP稳定性 | 流媒体 (NF/YT/DP/TT) | OpenAI | Claude 安全度 |\n")
	b.WriteString("| :---: | :--- | :--- | :---: | :---: | :--- | :---: | :---: | :---: | :---: | :---: | :--- | :---: | :--- |\n")

	idx := 0
	for _, r := range data.Results {
		if !r.Alive {
			continue
		}
		idx++
		ip := r.IPInfo
		if ip == nil {
			ip = &IPIntel{}
		}
		var ips []string
		if r.IPv4 != "" {
			ips = append(ips, "v4:"+r.IPv4)
		}
		if r.IPv6 != "" {
			ips = append(ips, "v6:"+r.IPv6)
		}
		ipStr := strings.Join(ips, " / ")
		if ipStr == "" {
			ipStr = r.ExitIP
		}
		cfStr := ip.Country + " (一致)"
		if r.CFDrift {
			cfStr = fmt.Sprintf("⚠️CF:%s≠%s", r.CFLoc, ip.Country)
		}
		flags := []string{fmtScore(ip)}
		if ip.ScamVPN {
			flags = append(flags, "VPN")
		}
		if ip.ScamProxy || ip.IsProxy {
			flags = append(flags, "Proxy")
		}
		if ip.ScamServer {
			flags = append(flags, "Server")
		}
		chg := "-"
		if r.IPChange != nil {
			chg = r.IPChange.Status
		}
		oa := "-"
		if r.OpenAI != nil {
			oa = r.OpenAI.Detail
		}
		b.WriteString(fmt.Sprintf("| %d | `%s` | %s | %dms / %d%% | %s | `%s` | %s | %s | %s | %s | %s | %s / %s / %s / %s | %s | **%s** (%s) |\n",
			idx, r.Provider, esc(r.Name), r.Delay, r.LossPct, r.StackType, ipStr, cfStr,
			ip.NativeStatus, ip.IPType, strings.Join(flags, " "), chg,
			r.Netflix, r.YouTube, r.Disney, r.TikTok, oa, r.ClaudeSafety.Grade, r.Claude.Detail))
	}

	var deadByProv = map[string][]string{}
	deadTotal := 0
	for _, r := range data.Results {
		if !r.Alive {
			deadByProv[r.Provider] = append(deadByProv[r.Provider], "`"+r.Name+"`")
			deadTotal++
		}
	}
	if deadTotal > 0 {
		b.WriteString(fmt.Sprintf("\n## 三、离线 / 超时节点（%d 个）\n\n", deadTotal))
		for _, p := range data.ProviderOrder {
			if list := deadByProv[p]; len(list) > 0 {
				b.WriteString(fmt.Sprintf("- **`%s`（%d 个）**：%s\n", p, len(list), strings.Join(list, "、")))
			}
		}
	}
	return b.String()
}

func renderHTML(data *AuditOutput) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(data)
	safeJSON := strings.TrimSpace(buf.String())

	return `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8" />
<meta name="viewport" content="width=device-width, initial-scale=1.0" />
<title>Clash 节点质量体检看板</title>
<style>
  :root {
    --bg: #0f1117; --card: #171a23; --border: #262b38; --text: #e6e9f2;
    --muted: #8b93a7; --accent: #6c8cff; --green: #2ecc71; --amber: #f39c12;
    --red: #e74c3c; --purple: #a78bfa; --cyan: #38bdf8;
  }
  * { box-sizing: border-box; }
  body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI", Roboto, sans-serif; background: var(--bg); color: var(--text); font-size: 13px; }
  header { padding: 16px 20px 12px; border-bottom: 1px solid var(--border); display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: 10px; }
  header h1 { margin: 0; font-size: 18px; font-weight: 600; }
  header .meta { color: var(--muted); font-size: 12px; }
  main { padding: 14px 20px 32px; max-width: 1860px; margin: 0 auto; }
  .stats { display: grid; grid-template-columns: repeat(auto-fit, minmax(145px, 1fr)); gap: 10px; margin-bottom: 14px; }
  .stat { background: var(--card); border: 1px solid var(--border); border-radius: 10px; padding: 11px 14px; }
  .stat .label { color: var(--muted); font-size: 12px; margin-bottom: 4px; }
  .stat .value { font-size: 20px; font-weight: 700; }
  .stat.s-green .value { color: var(--green); }
  .stat.s-cyan .value { color: var(--cyan); }
  .stat.s-amber .value { color: var(--amber); }
  .stat.s-purple .value { color: var(--purple); }
  .stat.s-red .value { color: var(--red); }
  .toolbar { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-bottom: 12px; background: var(--card); border: 1px solid var(--border); border-radius: 10px; padding: 10px 12px; }
  .toolbar input { background: #0d1017; border: 1px solid var(--border); color: var(--text); border-radius: 7px; padding: 6px 10px; width: 250px; outline: none; }
  .toolbar input:focus { border-color: var(--accent); }
  .pills { display: flex; flex-wrap: wrap; gap: 6px; }
  .pill { background: #1e2330; border: 1px solid var(--border); color: var(--text); border-radius: 999px; padding: 4px 10px; cursor: pointer; font-size: 12px; transition: .15s; }
  .pill:hover { border-color: var(--accent); }
  .pill.active { background: var(--accent); border-color: var(--accent); color: #fff; font-weight: 600; }
  .table-wrap { background: var(--card); border: 1px solid var(--border); border-radius: 10px; overflow: auto; max-height: 74vh; }
  table { width: 100%; border-collapse: collapse; min-width: 1420px; }
  thead th { position: sticky; top: 0; background: #1c202c; color: var(--muted); font-weight: 600; text-align: left; padding: 9px 8px; border-bottom: 1px solid var(--border); cursor: pointer; user-select: none; white-space: nowrap; }
  thead th:hover { color: var(--text); }
  tbody td { padding: 8px 8px; border-bottom: 1px solid #1f2431; vertical-align: middle; }
  tbody tr:hover { background: #1c2130; }
  tbody tr.offline { opacity: 0.45; }
  .badge { display: inline-block; padding: 2px 6px; border-radius: 6px; font-size: 11px; font-weight: 600; white-space: nowrap; }
  .b-s { background: rgba(46,204,113,.16); color: #4ade80; border: 1px solid rgba(46,204,113,.35); }
  .b-a { background: rgba(56,189,248,.15); color: #38bdf8; border: 1px solid rgba(56,189,248,.35); }
  .b-b { background: rgba(243,156,18,.15); color: #fbbf24; border: 1px solid rgba(243,156,18,.35); }
  .b-c { background: rgba(231,76,60,.16); color: #f87171; border: 1px solid rgba(231,76,60,.35); }
  .b-off { background: rgba(139,147,167,.14); color: #9ca3af; }
  .b-isp { background: rgba(167,139,250,.18); color: #c4b5fd; border: 1px solid rgba(167,139,250,.45); }
  .b-fake { background: rgba(243,156,18,.13); color: #fcd34d; border: 1px solid rgba(243,156,18,.3); }
  .b-idc { background: rgba(139,147,167,.12); color: #cbd5e1; }
  .ip-btn { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; color: #93c5fd; cursor: pointer; background: none; border: none; padding: 0; text-align: left; display: block; }
  .ip-btn:hover { text-decoration: underline; }
  .sub { color: var(--muted); font-size: 11px; margin-top: 2px; }
  .ok { color: #4ade80; } .warn { color: #fbbf24; } .bad { color: #f87171; } .dim { color: var(--muted); }
  .collisions { margin-top: 14px; background: var(--card); border: 1px solid var(--border); border-radius: 10px; padding: 12px 16px; }
  .collisions h3 { margin: 0 0 8px; font-size: 14px; }
  .toast { position: fixed; bottom: 20px; right: 20px; background: #22c55e; color: #052e16; font-weight: 600; padding: 8px 14px; border-radius: 8px; opacity: 0; transition: .2s; pointer-events: none; }
  .toast.show { opacity: 1; }
</style>
</head>
<body>
<header>
  <h1>Clash 节点质量体检看板 <span style="font-size:12px;color:var(--cyan);font-weight:500">v2 多源交叉版</span></h1>
  <div class="meta" id="meta"></div>
</header>
<main>
  <div class="stats" id="stats"></div>
  <div class="toolbar">
    <input id="search" placeholder="搜索节点名 / IPv4 / IPv6 / ASN / 运营商 / rDNS..." />
    <div class="pills" id="provPills"></div>
    <div class="pills" id="filterPills"></div>
  </div>
  <div class="table-wrap">
    <table>
      <thead>
        <tr>
          <th data-sort="provider">源</th>
          <th data-sort="name">节点名</th>
          <th data-sort="delay">延迟 / 丢包</th>
          <th data-sort="country">地区 / CF一致性</th>
          <th data-sort="exitIp">双栈出口 IP</th>
          <th data-sort="nativeStatus">原生/广播</th>
          <th data-sort="ipType">多源 IP 类型</th>
          <th data-sort="fraudScore">欺诈分 / 代理标</th>
          <th data-sort="ipCollision">共享 / 跳IP</th>
          <th>ASN / 运营商 / rDNS</th>
          <th>流媒体 (NF/YT/DP/TT)</th>
          <th>OpenAI</th>
          <th data-sort="claudeRank">Claude 安全度</th>
        </tr>
      </thead>
      <tbody id="tbody"></tbody>
    </table>
  </div>
  <div class="collisions" id="collisions"></div>
</main>
<div class="toast" id="toast">已复制 IP</div>
<script>
const DATA = ` + safeJSON + `;
const state = { q: '', provider: 'ALL', filter: 'ALIVE', sortKey: 'claudeRank', sortAsc: true };

const gradeRank = g => !g ? 9 : g.startsWith('S') ? 1 : g.startsWith('A') ? 2 : g.startsWith('B') ? 3 : g.startsWith('C') ? 4 : g === '不可用' ? 5 : 6;
const badgeCls = g => !g ? 'b-off' : g.startsWith('S') ? 'b-s' : g.startsWith('A') ? 'b-a' : g.startsWith('B') ? 'b-b' : g.startsWith('C') ? 'b-c' : 'b-off';
const isSA = g => Boolean(g && (g.startsWith('S') || g.startsWith('A')));
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));

function copyIp(ip) {
  navigator.clipboard?.writeText(ip);
  const t = document.getElementById('toast');
  t.textContent = '已复制: ' + ip;
  t.classList.add('show');
  setTimeout(() => t.classList.remove('show'), 1400);
}

function fmtStream(val) {
  if (!val || val === '-') return '<span class="dim">-</span>';
  if (val.includes('全解锁') || val.startsWith('解锁')) return '<span class="ok">' + esc(val) + '</span>';
  if (val.includes('自制剧') || val.startsWith('可访问')) return '<span class="warn">' + esc(val) + '</span>';
  return '<span class="dim">' + esc(val) + '</span>';
}

function init() {
  document.getElementById('meta').textContent = '检测时间: ' + new Date(DATA.generatedAt).toLocaleString() + (DATA.pureUpdateNote ? ' · ' + DATA.pureUpdateNote : '');
  const alive = DATA.results.filter(r => r.alive);
  const sa = alive.filter(r => isSA(r.claudeSafety?.grade));
  const trueRes = alive.filter(r => r.ipInfo?.isTrueResidential);
  const nativeCnt = alive.filter(r => r.ipInfo?.nativeStatus === '原生');
  const jumpCnt = alive.filter(r => r.ipChange?.changed);
  const colIps = Object.entries(DATA.ipCounts || {}).filter(([, c]) => c > 1);

  document.getElementById('stats').innerHTML = [
    ['存活 / 总节点', alive.length + ' / ' + DATA.totalNodes, 's-green'],
    ['唯一主出口 IP', DATA.uniqueExitIps, 's-cyan'],
    ['Claude S/A 推荐', sa.length, 's-green'],
    ['真家宽 / 移动宽带', trueRes.length, 's-purple'],
    ['原生 IP 节点', nativeCnt.length, 's-cyan'],
    ['出口碰撞 / 跳IP', colIps.length + ' / ' + jumpCnt.length, jumpCnt.length ? 's-red' : 's-amber'],
  ].map(([l, v, c]) => '<div class="stat ' + c + '"><div class="label">' + l + '</div><div class="value">' + v + '</div></div>').join('');

  const provs = ['ALL', ...(DATA.providerOrder || Object.keys(DATA.providerStats || {}))];
  document.getElementById('provPills').innerHTML = provs.map(p =>
    '<button class="pill ' + (p === 'ALL' ? 'active' : '') + '" data-prov="' + esc(p) + '">' + (p === 'ALL' ? '全部源' : esc(p) + ' (' + (DATA.providerStats[p] ?? 0) + ')') + '</button>'
  ).join('');

  const filters = [
    ['ALIVE', '仅存活'],
    ['ALL', '含离线'],
    ['CLAUDE_SA', 'Claude S/A 级'],
    ['TRUE_ISP', '仅真家宽/ISP'],
    ['NATIVE', '仅原生IP'],
    ['NF_FULL', 'NF 全解锁'],
    ['COLLISION', '碰撞/跳IP'],
  ];
  document.getElementById('filterPills').innerHTML = filters.map(([k, label]) =>
    '<button class="pill ' + (k === 'ALIVE' ? 'active' : '') + '" data-flt="' + k + '">' + label + '</button>'
  ).join('');

  document.getElementById('search').addEventListener('input', e => { state.q = e.target.value.trim().toLowerCase(); render(); });
  document.getElementById('provPills').addEventListener('click', e => {
    const b = e.target.closest('[data-prov]'); if (!b) return;
    state.provider = b.dataset.prov;
    document.querySelectorAll('[data-prov]').forEach(x => x.classList.toggle('active', x === b));
    render();
  });
  document.getElementById('filterPills').addEventListener('click', e => {
    const b = e.target.closest('[data-flt]'); if (!b) return;
    state.filter = b.dataset.flt;
    document.querySelectorAll('[data-flt]').forEach(x => x.classList.toggle('active', x === b));
    render();
  });
  document.querySelectorAll('thead th[data-sort]').forEach(th => {
    th.addEventListener('click', () => {
      const k = th.dataset.sort;
      if (state.sortKey === k) state.sortAsc = !state.sortAsc;
      else { state.sortKey = k; state.sortAsc = true; }
      render();
    });
  });

  if (colIps.length) {
    document.getElementById('collisions').innerHTML = '<h3>出口 IP 碰撞明细（多节点共用同一落地 IP）</h3>' +
      colIps.sort((a, b) => b[1] - a[1]).map(([ip, cnt]) => {
        const ns = DATA.results.filter(r => r.exitIp === ip).map(r => esc(r.name)).join('、');
        return '<div style="margin:5px 0"><code style="color:#fbbf24">' + esc(ip) + '</code> <strong>(×' + cnt + ')</strong>：' + ns + '</div>';
      }).join('');
  } else {
    document.getElementById('collisions').style.display = 'none';
  }
  render();
}

function getSortVal(r, k) {
  if (k === 'delay') return r.alive ? (r.delay ?? 99999) : 999999;
  if (k === 'fraudScore') return (r.ipInfo && r.ipInfo.fraudScore !== null && r.ipInfo.fraudScore !== undefined) ? r.ipInfo.fraudScore : 999;
  if (k === 'ipCollision') return -(r.ipCollision || 0);
  if (k === 'claudeRank') return gradeRank(r.claudeSafety?.grade) * 10000 + (r.delay ?? 9999);
  if (k === 'country') return r.ipInfo?.country || r.cfLoc || 'ZZ';
  if (k === 'ipType') return r.ipInfo?.ipType || 'ZZ';
  if (k === 'nativeStatus') return r.ipInfo?.nativeStatus || 'ZZ';
  return String(r[k] || '');
}

function render() {
  let rows = DATA.results.slice();
  if (state.provider !== 'ALL') rows = rows.filter(r => r.provider === state.provider);
  if (state.filter === 'ALIVE') rows = rows.filter(r => r.alive);
  else if (state.filter === 'CLAUDE_SA') rows = rows.filter(r => r.alive && isSA(r.claudeSafety?.grade));
  else if (state.filter === 'TRUE_ISP') rows = rows.filter(r => r.alive && r.ipInfo?.isTrueResidential);
  else if (state.filter === 'NATIVE') rows = rows.filter(r => r.alive && r.ipInfo?.nativeStatus === '原生');
  else if (state.filter === 'NF_FULL') rows = rows.filter(r => r.alive && r.netflix === '全解锁');
  else if (state.filter === 'COLLISION') rows = rows.filter(r => r.alive && (r.ipCollision > 1 || r.ipChange?.changed));

  if (state.q) {
    rows = rows.filter(r => {
      const hay = [r.provider, r.name, r.ipv4, r.ipv6, r.exitIp, r.ipInfo?.country, r.cfLoc, r.ipInfo?.asn, r.ipInfo?.org, r.ipInfo?.reverse, r.ipInfo?.ipType, r.claudeSafety?.grade].join(' ').toLowerCase();
      return hay.includes(state.q);
    });
  }

  rows.sort((a, b) => {
    const va = getSortVal(a, state.sortKey), vb = getSortVal(b, state.sortKey);
    const cmp = typeof va === 'number' && typeof vb === 'number' ? va - vb : String(va).localeCompare(String(vb));
    return state.sortAsc ? cmp : -cmp;
  });

  document.getElementById('tbody').innerHTML = rows.map(r => {
    const ip = r.ipInfo || {};
    const score = ip.fraudScore;
    const scoreHtml = (score === null || score === undefined)
      ? '<span class="dim">-</span>'
      : '<span class="' + (score < 25 ? 'ok' : score < 50 ? 'warn' : 'bad') + '">' + score + (ip.fraudRisk ? ' (' + esc(ip.fraudRisk) + ')' : '') + '</span>';
    const scamTags = [];
    if (ip.scamVpn) scamTags.push('<span class="bad">VPN</span>');
    if (ip.scamProxy || ip.isProxy) scamTags.push('<span class="bad">Proxy</span>');
    if (ip.scamServer) scamTags.push('<span class="dim">Server</span>');

    const typeCls = ip.isTrueResidential ? 'b-isp' : String(ip.ipType || '').includes('小机房') || String(ip.ipType || '').includes('小运营商') ? 'b-fake' : 'b-idc';
    const typeHtml = !r.alive ? '-' : '<span class="badge ' + typeCls + '">' + esc(ip.ipType || '未知') + '</span>';

    const nativeHtml = !r.alive ? '-' : ip.nativeStatus === '原生'
      ? '<span class="ok">原生</span>'
      : String(ip.nativeStatus || '').startsWith('广播')
        ? '<span class="warn">' + esc(ip.nativeStatus) + '</span>'
        : '<span class="dim">' + esc(ip.nativeStatus || '未知') + '</span>';

    const cfHtml = !r.alive ? '-' : r.cfDrift
      ? '<span class="warn">⚠ ' + esc(ip.country) + ' / CF:' + esc(r.cfLoc) + '</span>'
      : '<span>' + esc(ip.country || r.cfLoc) + '</span><div class="sub">CF一致</div>';

    const ipLines = [];
    if (r.ipv4) ipLines.push('<button class="ip-btn" onclick="copyIp(\'' + esc(r.ipv4) + '\')">v4: ' + esc(r.ipv4) + '</button>');
    if (r.ipv6) ipLines.push('<button class="ip-btn" style="color:#c4b5fd" onclick="copyIp(\'' + esc(r.ipv6) + '\')">v6: ' + esc(r.ipv6) + '</button>');
    if (!ipLines.length && r.exitIp) ipLines.push('<button class="ip-btn" onclick="copyIp(\'' + esc(r.exitIp) + '\')">' + esc(r.exitIp) + '</button>');
    if (r.alive) ipLines.push('<div class="sub">' + esc(r.stackType || '') + '</div>');

    const shareParts = [];
    if (r.ipCollision > 1) shareParts.push('<span class="warn">同IP×' + r.ipCollision + '</span>');
    if (r.ipChange?.changed) shareParts.push('<span class="bad" title="上次: ' + esc(r.ipChange.prevIp) + '">跳IP!</span>');
    else if (r.ipChange?.status) shareParts.push('<span class="dim">' + esc(r.ipChange.status) + '</span>');

    const lossCls = (r.lossPct || 0) === 0 ? 'ok' : r.lossPct <= 35 ? 'warn' : 'bad';
    const oaHtml = !r.alive ? '-' : r.openai?.status === 'ok' ? '<span class="ok">直通</span>' : '<span class="warn">' + esc(r.openai?.detail || '-') + '</span>';

    return '<tr class="' + (r.alive ? '' : 'offline') + '">' +
      '<td><code>' + esc(r.provider) + '</code></td>' +
      '<td><div>' + esc(r.name) + '</div><div class="sub">' + esc(r.type) + '</div></td>' +
      '<td>' + (r.alive ? '<div>' + r.delay + 'ms</div><div class="sub ' + lossCls + '">丢包 ' + (r.lossPct ?? 0) + '%</div>' : '<span class="dim">离线</span>') + '</td>' +
      '<td>' + cfHtml + '</td>' +
      '<td>' + (ipLines.join('') || '-') + '</td>' +
      '<td>' + nativeHtml + '</td>' +
      '<td>' + typeHtml + '</td>' +
      '<td><div>' + scoreHtml + '</div><div class="sub">' + (scamTags.join(' ') || (r.alive ? '无代理标' : '')) + '</div></td>' +
      '<td>' + (shareParts.join('<br/>') || '-') + '</td>' +
      '<td><div>' + esc(ip.asn || '-') + ' ' + esc(ip.org || '') + '</div><div class="sub">' + esc(ip.reverse || '') + '</div></td>' +
      '<td>NF:' + fmtStream(r.netflix) + ' · YT:' + fmtStream(r.youtube) + '<div class="sub">DP:' + fmtStream(r.disney) + ' · TT:' + fmtStream(r.tiktok) + '</div></td>' +
      '<td>' + oaHtml + '</td>' +
      '<td><span class="badge ' + badgeCls(r.claudeSafety?.grade) + '">' + esc(r.claudeSafety?.grade || '-') + '</span><div class="sub">' + esc(r.claude?.detail || '') + '</div></td>' +
    '</tr>';
  }).join('');
}
init();
</script>
</body>
</html>`
}
