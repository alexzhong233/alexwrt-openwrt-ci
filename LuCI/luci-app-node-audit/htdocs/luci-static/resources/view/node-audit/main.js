'use strict';
'require view';
'require form';
'require uci';
'require fs';
'require poll';

/*
 * 节点与流量监控 —— 双页签控制台
 *
 * 数据与操作全部通过 /usr/libexec/node-audit-ctl（rpcd ACL 授权 exec）完成，
 * 配置读写走 UCI node_audit。样式使用 rgba 中性色，兼容 Argon / Aurora 主题。
 */

var CTL = '/usr/libexec/node-audit-ctl';
var REFRESH_SEC = 15;

var state = {
	body: null,
	status: null,
	data: null,
	activeTab: 0,
	auditKpis: null,
	monitorKpis: null,
	auditOp: null,
	monitorOp: null,
	logNode: null,
	topNode: null,
	topCat: 'proxy'
};

var CSS = [
	'.na-dashboard { font-family: inherit; }',
	'.na-header { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; margin-bottom: 10px; }',
	'.na-status { font-size: 12px; opacity: .75; }',
	'.na-tabs { display: flex; gap: 4px; flex-wrap: wrap; border-bottom: 1px solid rgba(128,128,128,0.3); margin-bottom: 14px; }',
	'.na-tab { border: 1px solid transparent; border-bottom: none; background: transparent; color: inherit; padding: 8px 16px; cursor: pointer; font-size: 14px; opacity: .7; border-radius: 4px 4px 0 0; }',
	'.na-tab-active { background: rgba(128,128,128,0.12); border-color: rgba(128,128,128,0.3); opacity: 1; font-weight: 600; }',
	'.na-section { border: 1px solid rgba(128,128,128,0.3); border-radius: 6px; padding: 12px 14px; margin: 0 0 14px; background: rgba(128,128,128,0.05); }',
	'.na-section h3 { margin: 0 0 10px; font-size: 15px; }',
	'.na-kpi-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); gap: 12px; margin-bottom: 14px; }',
	'.na-kpi { border: 1px solid rgba(128,128,128,0.35); border-radius: 6px; padding: 12px 14px; background: rgba(128,128,128,0.08); min-height: 88px; }',
	'.na-kpi-title { font-size: 12px; opacity: .75; }',
	'.na-kpi-value { font-size: 18px; font-weight: 600; margin: 6px 0 4px; word-break: break-word; }',
	'.na-kpi-sub { font-size: 12px; opacity: .8; line-height: 1.5; }',
	'.na-ok { color: #43a047; }',
	'.na-warn { color: #fb8c00; }',
	'.na-bad { color: #e53935; }',
	'.na-muted { color: rgba(128,128,128,1); }',
	'.na-actions { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; margin-bottom: 10px; }',
	'.na-op-status { font-size: 12px; opacity: .8; margin-left: 4px; }',
	'.na-pre { max-height: 300px; overflow: auto; padding: 10px; border-radius: 4px; background: rgba(128,128,128,0.12); font-size: 12px; line-height: 1.5; white-space: pre-wrap; word-break: break-word; margin: 0; }',
	'.na-top { margin-top: 12px; }',
	'.na-table { width: 100%; border-collapse: collapse; }',
	'.na-table th, .na-table td { padding: 5px 8px; border-bottom: 1px solid rgba(128,128,128,0.25); text-align: left; }',
	'.na-table th { font-size: 12px; opacity: .8; }',
	'.na-table td:last-child { white-space: nowrap; }'
].join('\n');

/* fs.exec_direct 在不同 LuCI 版本返回 stdout 字符串或 { code, stdout, stderr } */
function execStdout(res) {
	if (res == null)
		return '';
	if (typeof res === 'string')
		return res;
	return res.stdout || '';
}

function callCtl(args) {
	return fs.exec_direct(CTL, args || []).then(function(res) {
		if (res && typeof res === 'object' && res.code && Number(res.code) !== 0)
			throw new Error(res.stderr || ('命令退出码 ' + res.code));
		return execStdout(res);
	});
}

function callJson(args) {
	return callCtl(args).then(function(out) {
		var data;
		try {
			data = JSON.parse(out || '{}');
		}
		catch (e) {
			throw new Error('无法解析控制脚本输出：' + e.message);
		}
		if (!data || typeof data !== 'object')
			throw new Error('控制脚本返回了非对象数据');
		return data;
	});
}

function val(v) {
	return (v === undefined || v === null || v === '') ? '—' : String(v);
}

function onOff(v) {
	return Number(v) === 1 ? '已启用' : '已停用';
}

function fmtTime(epoch) {
	var n = Number(epoch);
	if (!isFinite(n) || n <= 0)
		return '—';
	try {
		return new Date(n * 1000).toLocaleString();
	}
	catch (e) {
		return String(epoch);
	}
}

function fmtBytes(bytes) {
	var b = Number(bytes);
	if (!isFinite(b) || b < 0)
		return '—';
	if (b >= 1024 * 1024)
		return (b / (1024 * 1024)).toFixed(1) + ' MiB';
	if (b >= 1024)
		return (b / 1024).toFixed(1) + ' KiB';
	return b.toFixed(0) + ' B';
}

function kpi(title, value, sub, cls) {
	return E('div', { 'class': 'na-kpi' }, [
		E('div', { 'class': 'na-kpi-title' }, [ title ]),
		E('div', { 'class': 'na-kpi-value ' + (cls || '') }, [ value ]),
		E('div', { 'class': 'na-kpi-sub' }, [ sub ])
	]);
}

function replaceChildren(node, children) {
	if (!node)
		return;
	while (node.firstChild)
		node.removeChild(node.firstChild);
	children.forEach(function(child) {
		if (child)
			node.appendChild(child);
	});
}

function renderStatus(data) {
	state.data = data || {};

	replaceChildren(state.auditKpis, [
		E('div', { 'class': 'na-kpi-grid' }, [
			kpi('体检计划', onOff(data.audit_enabled),
				'周期 ' + val(data.audit_schedule) + (data.audit_cron ? ' · ' + data.audit_cron : ''),
				Number(data.audit_enabled) === 1 ? 'na-ok' : 'na-muted'),
			kpi('运行状态', Number(data.audit_running) === 1 ? '运行中' : '空闲',
				Number(data.audit_running) === 1 ? '体检进程正在执行' : '当前无体检任务',
				Number(data.audit_running) === 1 ? 'na-ok' : 'na-muted'),
			kpi('上次体检', fmtTime(data.audit_last_run),
				'退出码 ' + val(data.audit_last_status)),
			kpi('最近摘要', data.audit_summary ? String(data.audit_summary).slice(0, 160) : '—',
				'来自最近一次体检日志')
		])
	]);

	replaceChildren(state.monitorKpis, [
		E('div', { 'class': 'na-kpi-grid' }, [
			kpi('监控服务', onOff(data.monitor_enabled) + ' · ' + (Number(data.monitor_running) === 1 ? '运行中' : '未运行'),
				'nikki-monitor ' + (Number(data.monitor_running) === 1 ? '已启动' : '未启动'),
				Number(data.monitor_running) === 1 ? 'na-ok' : 'na-warn'),
			kpi('采集条目', String(Number(data.monitor_entries) || 0), 'hits + dns + errs'),
			kpi('数据体积', fmtBytes(data.monitor_bytes), '/tmp/nikki_agg'),
			kpi('上次刷盘', fmtTime(data.monitor_last_flush), '持久化同步时间')
		])
	]);
}

function refreshStatus() {
	return callJson(['status']).then(function(data) {
		renderStatus(data);
		if (state.status)
			state.status.textContent = '最近更新：' + new Date().toLocaleTimeString();
	}).catch(function(e) {
		if (state.status)
			state.status.textContent = '状态刷新失败：' + ((e && e.message) ? e.message : String(e));
	});
}

function setOp(node, text) {
	if (node)
		node.textContent = text;
}

function runAudit(pure) {
	setOp(state.auditOp, '正在启动…');
	return callJson(pure ? ['run-audit', 'pure'] : ['run-audit']).then(function(res) {
		if (Number(res.ok) === 1)
			setOp(state.auditOp, '体检已启动' + (pure ? '（含更新纯净组）' : '') + '，PID ' + res.pid);
		else
			setOp(state.auditOp, '启动失败：' + val(res.error));
		return refreshStatus();
	}).catch(function(e) {
		setOp(state.auditOp, '启动失败：' + e.message);
	});
}

function showLog() {
	setOp(state.auditOp, '正在读取日志…');
	return callCtl(['audit-log', '200']).then(function(txt) {
		setOp(state.auditOp, '');
		replaceChildren(state.logNode, [
			E('pre', { 'class': 'na-pre' }, [ txt || '（空）' ])
		]);
	}).catch(function(e) {
		setOp(state.auditOp, '读取日志失败：' + e.message);
	});
}

function toggleMonitor() {
	setOp(state.monitorOp, '正在切换…');
	var cur = Number(state.data && state.data.monitor_enabled) === 1;
	var next = cur ? '0' : '1';

	return uci.load('node_audit').then(function() {
		var secs = uci.sections('node_audit', 'monitor');
		if (!secs.length)
			throw new Error('未找到 monitor 配置段');
		var name = secs[0]['.name'] || 'monitor';
		uci.set('node_audit', name, 'enabled', next);
		return uci.save();
	}).then(function() {
		return uci.apply();
	}).then(function() {
		return callJson(['apply']);
	}).then(function() {
		setOp(state.monitorOp, next === '1' ? '监控已启用' : '监控已停用');
		return refreshStatus();
	}).catch(function(e) {
		setOp(state.monitorOp, '操作失败：' + e.message);
	});
}

function monitorFlush() {
	setOp(state.monitorOp, '正在刷盘…');
	return callJson(['monitor-flush']).then(function(d) {
		setOp(state.monitorOp, Number(d.ok) === 1 ? '已刷盘' : val(d.error));
		return refreshStatus();
	}).catch(function(e) {
		setOp(state.monitorOp, '刷盘失败：' + e.message);
	});
}

function monitorClear() {
	setOp(state.monitorOp, '正在清空…');
	return callJson(['monitor-clear']).then(function() {
		setOp(state.monitorOp, '已清空');
		replaceChildren(state.topNode, []);
		return refreshStatus();
	}).catch(function(e) {
		setOp(state.monitorOp, '清空失败：' + e.message);
	});
}

function showTop(cat) {
	state.topCat = cat;
	setOp(state.monitorOp, '正在读取 ' + cat + ' Top…');
	return callJson(['monitor-top', cat, '20']).then(function(d) {
		setOp(state.monitorOp, '');
		var items = d.items || [];
		if (!items.length) {
			replaceChildren(state.topNode, [ E('div', { 'class': 'na-muted' }, [ '（暂无数据）' ]) ]);
			return;
		}
		var table = E('table', { 'class': 'table na-table' }, [
			E('tr', {}, [ E('th', {}, [ '名称' ]), E('th', {}, [ '次数' ]) ])
		]);
		items.forEach(function(it) {
			table.appendChild(E('tr', {}, [
				E('td', {}, [ val(it.name) ]),
				E('td', {}, [ String(Number(it.count) || 0) ])
			]));
		});
		replaceChildren(state.topNode, [ table ]);
	}).catch(function(e) {
		setOp(state.monitorOp, '读取 Top 失败：' + e.message);
	});
}

function btn(label, cls, onClick) {
	return E('button', {
		'class': 'btn cbi-button ' + (cls || ''),
		'click': onClick
	}, [ label ]);
}

function buildTabs(panelAudit, panelMonitor) {
	var buttons = [
		E('button', { 'class': 'na-tab na-tab-active', 'click': function() { activate(0); } }, [ '节点体检与纯净 IP' ]),
		E('button', { 'class': 'na-tab', 'click': function() { activate(1); } }, [ 'Nikki 流量与报错监控' ])
	];
	var tabs = E('div', { 'class': 'na-tabs' }, buttons);

	function activate(index) {
		state.activeTab = index;
		for (var i = 0; i < buttons.length; i++)
			buttons[i].className = (i === index) ? 'na-tab na-tab-active' : 'na-tab';
		panelAudit.style.display = (index === 0) ? '' : 'none';
		panelMonitor.style.display = (index === 1) ? '' : 'none';
	}

	activate(state.activeTab);
	return E('div', {}, [ tabs, panelAudit, panelMonitor ]);
}

function addNum(section, key, title, description) {
	var o = section.option(form.Value, key, title, description);
	o.datatype = 'uinteger';
	return o;
}

function buildAuditForm() {
	var m = new form.Map('node_audit', _('节点体检与纯净 IP'), _('体检计划、路径与 Telegram 通知配置。'));
	var s = m.section(form.NamedSection, 'audit', 'audit', _('节点体检'));

	s.option(form.Flag, 'enabled', _('启用定时体检'));

	var schedule = s.option(form.ListValue, 'schedule', _('计划周期'));
	schedule.value('weekly', _('每周'));
	schedule.value('daily', _('每天'));
	schedule.value('monthly', _('每月'));
	schedule.value('custom', _('自定义 cron'));

	var weekday = s.option(form.ListValue, 'weekday', _('星期'), _('schedule=weekly 时生效，0 与 7 均为周日'));
	weekday.value('1', _('周一'));
	weekday.value('2', _('周二'));
	weekday.value('3', _('周三'));
	weekday.value('4', _('周四'));
	weekday.value('5', _('周五'));
	weekday.value('6', _('周六'));
	weekday.value('0', _('周日'));

	addNum(s, 'hour', _('小时'), _('0-23'));
	addNum(s, 'minute', _('分钟'), _('0-59'));
	s.option(form.Value, 'custom_cron', _('自定义 cron 表达式'), _('schedule=custom 时作为 5 段 crontab 表达式'));

	s.option(form.Value, 'bin_path', _('体检程序路径'), _('默认 /usr/bin/node-audit'));
	s.option(form.Value, 'config_path', _('config.json 路径'), _('默认 /etc/node-audit/config.json'));
	s.option(form.Value, 'profile_path', _('配置文件路径'), _('留空自动识别 Nikki / OpenClash 当前生效配置'));
	s.option(form.Value, 'out_dir', _('报告输出目录'));
	addNum(s, 'workers', _('并发数'));
	addNum(s, 'timeout_sec', _('单节点超时（秒）'));
	s.option(form.Value, 'skip_providers', _('跳过的 provider'), _('空格分隔'));

	s.option(form.Flag, 'update_pure_group', _('更新纯净组'));
	s.option(form.Value, 'pure_group_name', _('纯净组名称'));
	addNum(s, 'pure_min_nodes', _('纯净组最少节点数'));

	s.option(form.Flag, 'tg_enabled', _('启用 Telegram 通知'));
	var token = s.option(form.Value, 'tg_bot_token', _('Bot Token'));
	token.password = true;
	s.option(form.Value, 'tg_chat_id', _('Chat ID'));
	s.option(form.Value, 'tg_proxy', _('代理地址'), _('留空则直连'));
	s.option(form.Value, 'tg_dashboard_url', _('面板地址'), _('留空自动使用本机 LAN 地址'));

	return m;
}

function buildMonitorForm() {
	var m = new form.Map('node_audit', _('Nikki 流量与报错监控'), _('日志采集与持久化配置。'));
	var s = m.section(form.NamedSection, 'monitor', 'monitor', _('流量与报错监控'));

	s.option(form.Flag, 'enabled', _('启用监控'));
	s.option(form.Flag, 'autostart', _('开机自启'));
	var level = s.option(form.ListValue, 'log_level', _('日志级别'));
	level.value('debug', _('debug'));
	level.value('info', _('info'));
	s.option(form.Flag, 'persist', _('持久化到磁盘'), _('关闭后仅在 /tmp 内存中运行'));
	addNum(s, 'flush_interval', _('刷盘间隔（秒）'));
	s.option(form.Value, 'persist_dir', _('持久化目录'), _('留空时若已挂载 /mnt/sda1 则自动使用，建议填外挂盘路径'));
	s.option(form.Value, 'api_url', _('Nikki API 地址'));

	return m;
}

return view.extend({
	load: function() {
		return uci.load('node_audit').then(function() {
			return callJson(['status']).catch(function(e) {
				return { error: e.message };
			});
		});
	},

	render: function(data) {
		var self = this;
		state.data = data || {};
		self.auditMap = buildAuditForm();
		self.monitorMap = buildMonitorForm();

		return Promise.all([ self.auditMap.render(), self.monitorMap.render() ]).then(function(forms) {
			state.status = E('span', { 'class': 'na-status' }, [ '最近更新：' + new Date().toLocaleTimeString() ]);

			var panelAudit = E('div', { 'class': 'na-panel' }, [
				E('div', { 'class': 'na-section' }, [
					E('h3', {}, [ '状态概览' ]),
					state.auditKpis = E('div', {}),
					E('div', { 'class': 'na-actions' }, [
						btn('立即体检', 'cbi-button-action', function() { runAudit(false); }),
						btn('含更新纯净组', 'cbi-button-action', function() { runAudit(true); }),
						btn('打开报告', '', function() { window.open('/node-audit/report.html', '_blank'); }),
						btn('日志', '', function() { showLog(); }),
						state.auditOp = E('span', { 'class': 'na-op-status' })
					]),
					state.logNode = E('div', {})
				]),
				forms[0]
			]);

			var topCats = [
				[ 'proxy', '代理' ],
				[ 'direct', '直连' ],
				[ 'reject', '拦截' ],
				[ 'errs', '报错' ],
				[ 'dns', 'DNS' ]
			];
			var topButtons = topCats.map(function(pair) {
				return btn(pair[1], '', (function(cat) {
					return function() { showTop(cat); };
				})(pair[0]));
			});

			var panelMonitor = E('div', { 'class': 'na-panel' }, [
				E('div', { 'class': 'na-section' }, [
					E('h3', {}, [ '状态概览' ]),
					state.monitorKpis = E('div', {}),
					E('div', { 'class': 'na-actions' }, [
						btn('监控启停', 'cbi-button-action', function() { toggleMonitor(); }),
						btn('立即刷盘', '', function() { monitorFlush(); }),
						btn('清空', '', function() { monitorClear(); }),
						state.monitorOp = E('span', { 'class': 'na-op-status' })
					])
				]),
				E('div', { 'class': 'na-section' }, [
					E('h3', {}, [ 'Top 分类预览' ]),
					E('div', { 'class': 'na-actions' }, topButtons),
					state.topNode = E('div', { 'class': 'na-top' })
				]),
				forms[1]
			]);

			var root = E('div', { 'class': 'cbi-map na-dashboard' }, [
				E('style', { 'type': 'text/css' }, [ CSS ]),
				E('div', { 'class': 'na-header' }, [
					E('h2', {}, [ '节点与流量监控' ]),
					state.status
				]),
				buildTabs(panelAudit, panelMonitor)
			]);

			renderStatus(state.data);

			poll.remove(refreshStatus);
			poll.add(refreshStatus, REFRESH_SEC);

			return root;
		});
	},

	handleSave: function() {
		var self = this;
		return Promise.all([
			self.auditMap ? self.auditMap.save() : Promise.resolve(),
			self.monitorMap ? self.monitorMap.save() : Promise.resolve()
		]);
	},

	handleSaveApply: function() {
		var self = this;
		return self.handleSave().then(function() {
			return uci.apply();
		}).then(function() {
			return callJson(['apply']);
		}).then(function() {
			return refreshStatus();
		});
	},

	handleReset: function() {
		return uci.rollback();
	}
});
