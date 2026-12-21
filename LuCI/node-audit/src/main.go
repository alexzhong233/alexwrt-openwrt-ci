package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type TelegramConfig struct {
	Enabled      bool   `json:"enabled"`
	BotToken     string `json:"bot_token"`
	ChatID       string `json:"chat_id"`
	Proxy        string `json:"proxy"`
	DashboardURL string `json:"dashboard_url"`
	SendMarkdown bool   `json:"send_markdown"`
}

type Config struct {
	Backend          string         `json:"backend"` // auto | nikki | openclash | custom
	CustomConfigPath string         `json:"custom_config_path"`
	CustomSubURLs    []string       `json:"custom_sub_urls"`
	FetchProxy       string         `json:"fetch_proxy"`
	NikkiProfile     string         `json:"nikki_profile"`
	NikkiRunDir      string         `json:"nikki_run_dir"`
	NikkiAPI         string         `json:"nikki_api"`
	NikkiSecret      string         `json:"nikki_secret"`
	MihomoBin        string         `json:"mihomo_bin"`
	CgroupProcs      string         `json:"cgroup_procs"`
	OutDir           string         `json:"out_dir"`
	HistoryFile      string         `json:"history_file"`
	BackupDir        string         `json:"backup_dir"`
	Workers          int            `json:"workers"`
	TimeoutSec       int            `json:"timeout_sec"`
	CtrlPort         int            `json:"ctrl_port"`
	BasePort         int            `json:"base_port"`
	UpdatePureGroup  bool           `json:"update_pure_group"`
	PureGroupName    string         `json:"pure_group_name"`
	PureMinNodes     int            `json:"pure_min_nodes"`
	SkipProviders    []string       `json:"skip_providers"`
	CronAudit        string         `json:"cron_audit"`
	CronPure         string         `json:"cron_pure"`
	Telegram         TelegramConfig `json:"telegram"`
}

type ServiceCheck struct {
	Status string `json:"status"`
	Loc    string `json:"loc,omitempty"`
	HTTP   int    `json:"http,omitempty"`
	Detail string `json:"detail"`
}

type IPIntel struct {
	Country           string `json:"country"`
	City              string `json:"city"`
	ASN               string `json:"asn"`
	AS                string `json:"as"`
	Org               string `json:"org"`
	ISP               string `json:"isp"`
	Reverse           string `json:"reverse"`
	IPType            string `json:"ipType"`
	IsDatacenter      bool   `json:"isDatacenter"`
	IsProxy           bool   `json:"isProxy"`
	IsMobile          bool   `json:"isMobile"`
	IsTrueResidential bool   `json:"isTrueResidential"`
	IsResidential     bool   `json:"isResidential"`
	FraudScore        *int   `json:"fraudScore"`
	FraudRisk         string `json:"fraudRisk"`
	ScamServer        bool   `json:"scamServer"`
	ScamVPN           bool   `json:"scamVpn"`
	ScamProxy         bool   `json:"scamProxy"`
	ScamTor           bool   `json:"scamTor"`
	AnyProxyFlag      bool   `json:"anyProxyFlag"`
	RDAPCountry       string `json:"rdapCountry"`
	NativeStatus      string `json:"nativeStatus"`
}

type IPChange struct {
	Status  string `json:"status"`
	Changed bool   `json:"changed"`
	Streak  int    `json:"streak"`
	PrevIP  string `json:"prevIp"`
}

type ClaudeSafety struct {
	Grade  string `json:"grade"`
	Reason string `json:"reason"`
}

type NodeResult struct {
	Provider     string        `json:"provider"`
	Name         string        `json:"name"`
	Type         string        `json:"type"`
	Alive        bool          `json:"alive"`
	Delay        int           `json:"delay"`
	LossPct      int           `json:"lossPct"`
	ExitIP       string        `json:"exitIp"`
	IPv4         string        `json:"ipv4"`
	IPv6         string        `json:"ipv6"`
	StackType    string        `json:"stackType"`
	CFLoc        string        `json:"cfLoc"`
	CFDrift      bool          `json:"cfDrift"`
	IPCollision  int           `json:"ipCollision"`
	IPInfo       *IPIntel      `json:"ipInfo"`
	IPChange     *IPChange     `json:"ipChange"`
	Claude       *ServiceCheck `json:"claude"`
	OpenAI       *ServiceCheck `json:"openai"`
	Netflix      string        `json:"netflix"`
	YouTube      string        `json:"youtube"`
	Disney       string        `json:"disney"`
	TikTok       string        `json:"tiktok"`
	ClaudeSafety ClaudeSafety  `json:"claudeSafety"`
}

type AuditOutput struct {
	GeneratedAt    string         `json:"generatedAt"`
	Backend        string         `json:"backend,omitempty"`
	ProviderOrder  []string       `json:"providerOrder"`
	ProviderStats  map[string]int `json:"providerStats"`
	TotalNodes     int            `json:"totalNodes"`
	AliveCount     int            `json:"aliveCount"`
	UniqueExitIPs  int            `json:"uniqueExitIps"`
	IPCounts       map[string]int `json:"ipCounts"`
	PureUpdateNote string         `json:"pureUpdateNote,omitempty"`
	Results        []NodeResult   `json:"results"`
}

type HistoryEntry struct {
	TS     string `json:"ts"`
	ExitIP string `json:"exitIp"`
	IPv4   string `json:"ipv4"`
	IPv6   string `json:"ipv6"`
}

var (
	claudeUnsupported = map[string]bool{
		"CN": true, "HK": true, "MO": true, "RU": true, "BY": true, "KP": true, "IR": true, "SY": true,
		"CU": true, "VE": true, "AF": true, "CF": true, "CD": true, "ER": true, "ET": true, "LY": true,
		"ML": true, "MM": true, "NI": true, "SO": true, "SS": true, "SD": true, "YE": true,
	}
	hostingRe = regexp.MustCompile(`(?i)\b(cloud|hosting|server|servers|datacenter|data center|vps|idc|colocation|colo|acck|black mesa|nis us|icast|psychz|gsl|ovh|oracle|amazon|aws|google|microsoft|azure|digitalocean|linode|akamai|vultr|hetzner|fdcservers|1gservers|panstar|choopa|leaseweb|quadranet|zenlayer|cogent|hurricane|cloudflare|fastly|cdn|packet|equinix|rackspace|softlayer|alibaba|tencent|huawei|ucloud|dmit|bandwagon|it7|racknerd|buyvm|frantech|contabo|kamatera|scaleway|upcloud|g-core|m247|datacamp|netpilot|peg tech|melbikomas|hostpapa|interserver)\b`)
	resISPRe  = regexp.MustCompile(`(?i)\b(chunghwa|hinet|hkt|hong kong telecommunications|pccw|hkbn|comcast|xfinity|spectrum|charter|at&t|verizon|cox|frontier|ntt|kddi|softbank|rakuten|j:com|sonet|ocn|kt corporation|sk broadband|lg uplus|singtel|starhub|m1 limited|myrepublic|vodafone|deutsche telekom|telefonica|virgin media|british telecommunications|bt group|sky uk|orange|free sas|sfr|bouygues|rogers|bell canada|shaw|optus|telstra|tpg|spark nz|twm|fareastone|seednet|so-net|kbro)\b`)
	resRDNSRe = regexp.MustCompile(`(?i)(dynamic|dsl|adsl|vdsl|cable|fiber|ftth|broadband|hinet\.net|res\.|home\.|pool\.|ppp|cpe\.|dhcp|client\.|cust\.)`)
	ytGLRe    = regexp.MustCompile(`(?i)"(?:countryCode|GL)"\s*:\s*"([A-Z]{2})"`)
	ttRegRe   = regexp.MustCompile(`(?i)"region"\s*:\s*"([A-Z]{2})"`)
	scamScRe  = regexp.MustCompile(`"score"\s*:\s*"(\d+)"`)
	scamRkRe  = regexp.MustCompile(`"risk"\s*:\s*"([^"]+)"`)
	browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

func uciGet(key string) string {
	out, err := exec.Command("uci", "-q", "get", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func fileExists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func defaultConfig() Config {
	return Config{
		Backend:         "auto",
		FetchProxy:      "http://127.0.0.1:7890",
		NikkiProfile:    "",
		NikkiRunDir:     "/etc/nikki/run",
		NikkiAPI:        "http://127.0.0.1:9090",
		MihomoBin:       "",
		CgroupProcs:     "/sys/fs/cgroup/services/nikki/nikki/cgroup.procs",
		OutDir:          "/www/node-audit",
		HistoryFile:     "/etc/node-audit/ip-history.json",
		BackupDir:       "/etc/node-audit/backups",
		Workers:         12,
		TimeoutSec:      7,
		CtrlPort:        19091,
		BasePort:        18100,
		UpdatePureGroup: false,
		PureGroupName:   "🧼 纯净IP",
		PureMinNodes:    2,
		CronAudit:       "0 4 * * 1",
		CronPure:        "",
		Telegram: TelegramConfig{
			Enabled:      false,
			Proxy:        "http://127.0.0.1:7890",
			DashboardURL: "",
			SendMarkdown: false,
		},
	}
}

func loadConfig(cfgPath string) Config {
	cfg := defaultConfig()
	if data, err := os.ReadFile(cfgPath); err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	if cfg.Backend == "" {
		cfg.Backend = "auto"
	}
	if cfg.Workers < 1 {
		cfg.Workers = 12
	}
	if cfg.TimeoutSec < 3 {
		cfg.TimeoutSec = 7
	}
	if cfg.CtrlPort == 0 {
		cfg.CtrlPort = 19091
	}
	if cfg.BasePort == 0 {
		cfg.BasePort = 18100
	}
	return cfg
}

type ResolvedBackend struct {
	Mode            string // nikki | openclash | custom
	MihomoBin       string
	ConfigYAMLPath  string
	ProviderSrcDir  string
	CgroupProcs     string
	ControlAPI      string
	ControlSecret   string
	RestartCmd      []string
	ProfileEditPath string
}

func findMihomoBin(preferred string) string {
	candidates := []string{
		preferred,
		"/usr/bin/mihomo",
		"/etc/openclash/core/clash_meta",
		"/etc/openclash/core/clash",
		"/usr/bin/clash-meta",
		"/usr/bin/clash",
	}
	for _, c := range candidates {
		if fileExists(c) {
			return c
		}
	}
	if p, err := exec.LookPath("mihomo"); err == nil {
		return p
	}
	return "/usr/bin/mihomo"
}

func resolveBackend(cfg Config) ResolvedBackend {
	mode := strings.ToLower(cfg.Backend)
	if mode == "auto" || mode == "" {
		if len(cfg.CustomSubURLs) > 0 || cfg.CustomConfigPath != "" {
			mode = "custom"
		} else if fileExists("/etc/nikki/run/config.yaml") {
			mode = "nikki"
		} else if fileExists("/etc/openclash") {
			mode = "openclash"
		} else {
			mode = "custom"
		}
	}

	rb := ResolvedBackend{
		Mode:        mode,
		MihomoBin:   findMihomoBin(cfg.MihomoBin),
		ControlAPI:  cfg.NikkiAPI,
		CgroupProcs: cfg.CgroupProcs,
	}

	switch mode {
	case "nikki":
		rb.ConfigYAMLPath = filepath.Join(cfg.NikkiRunDir, "config.yaml")
		rb.ProviderSrcDir = filepath.Join(cfg.NikkiRunDir, "proxy_provider")
		rb.ProfileEditPath = cfg.NikkiProfile
		if rb.ProfileEditPath == "" {
			prof := strings.TrimSpace(uciGet("nikki.config.profile"))
			if strings.HasPrefix(prof, "file:") {
				rb.ProfileEditPath = filepath.Join("/etc/nikki/profiles", strings.TrimPrefix(prof, "file:"))
			} else if matches, _ := filepath.Glob("/etc/nikki/profiles/*.yaml"); len(matches) > 0 {
				rb.ProfileEditPath = matches[0]
			}
		}
		rb.ControlSecret = cfg.NikkiSecret
		if rb.ControlSecret == "" {
			rb.ControlSecret = uciGet("nikki.mixin.api_secret")
		}
		rb.RestartCmd = []string{"/etc/init.d/nikki", "restart"}

	case "openclash":
		ocCfg := uciGet("openclash.config.config_path")
		if ocCfg == "" {
			if matches, _ := filepath.Glob("/etc/openclash/config/*.yaml"); len(matches) > 0 {
				ocCfg = matches[0]
			}
		}
		rb.ConfigYAMLPath = ocCfg
		rb.ProviderSrcDir = "/etc/openclash/proxy_provider"
		rb.ProfileEditPath = ocCfg
		rb.CgroupProcs = "" // OpenClash uses its own firewall mark/user bypass
		port := uciGet("openclash.config.cn_port")
		if port == "" {
			port = "9090"
		}
		rb.ControlAPI = "http://127.0.0.1:" + port
		rb.ControlSecret = uciGet("openclash.config.dashboard_password")
		rb.RestartCmd = []string{"/etc/init.d/openclash", "restart"}

	case "custom":
		rb.ConfigYAMLPath = cfg.CustomConfigPath
		if rb.ConfigYAMLPath != "" {
			rb.ProviderSrcDir = filepath.Join(filepath.Dir(rb.ConfigYAMLPath), "proxy_provider")
		}
		if !fileExists(rb.CgroupProcs) {
			rb.CgroupProcs = ""
		}
	}
	return rb
}

func isIPv4(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	return ip != nil && ip.To4() != nil
}
func isIPv6(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	return ip != nil && ip.To4() == nil
}

func extractTopLevelBlock(yamlText, key string) string {
	lines := strings.Split(strings.ReplaceAll(yamlText, "\r\n", "\n"), "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == key+":" && !strings.HasPrefix(l, " ") {
			start = i
			break
		}
	}
	if start == -1 {
		return ""
	}
	end := len(lines)
	topKeyRe := regexp.MustCompile(`^[a-zA-Z0-9_-]+:\s*`)
	for i := start + 1; i < len(lines); i++ {
		if topKeyRe.MatchString(lines[i]) {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n")
}

func extractProvidersBlock(yamlText string) (string, []string) {
	block := extractTopLevelBlock(yamlText, "proxy-providers")
	if block == "" {
		return "", nil
	}
	var out []string
	var names []string
	provNameRe := regexp.MustCompile(`^  ([a-zA-Z0-9_-]+):\s*$`)
	skipHC := false
	for _, l := range strings.Split(block, "\n") {
		if m := provNameRe.FindStringSubmatch(l); m != nil {
			names = append(names, m[1])
		}
		if strings.TrimSpace(l) == "health-check:" {
			skipHC = true
			continue
		}
		if skipHC {
			if l != "" && !strings.HasPrefix(l, "      ") {
				skipHC = false
			} else {
				continue
			}
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n"), names
}

func makeProxyClient(proxyPort int, timeoutSec int, followRedirects bool) *http.Client {
	pURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", proxyPort))
	tr := &http.Transport{
		Proxy:               http.ProxyURL(pURL),
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: time.Duration(timeoutSec) * time.Second,
	}
	c := &http.Client{
		Transport: tr,
		Timeout:   time.Duration(timeoutSec) * time.Second,
	}
	if !followRedirects {
		c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return c
}

func makeDirectClient(proxyAddr string, timeoutSec int) *http.Client {
	tr := &http.Transport{
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
		DisableKeepAlives: true,
	}
	if proxyAddr != "" {
		if u, err := url.Parse(proxyAddr); err == nil {
			tr.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{Transport: tr, Timeout: time.Duration(timeoutSec) * time.Second}
}

func doGetBody(c *http.Client, targetURL string, headers map[string]string) (int, http.Header, string, string, error) {
	req, err := http.NewRequest("GET", targetURL, nil)
	if err != nil {
		return 0, nil, "", "", err
	}
	req.Header.Set("User-Agent", browserUA)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, "", "", err
	}
	defer resp.Body.Close()
	var r io.Reader = resp.Body
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		if gr, err := gzip.NewReader(resp.Body); err == nil {
			defer gr.Close()
			r = gr
		}
	}
	b, _ := io.ReadAll(io.LimitReader(r, 2*1024*1024))
	return resp.StatusCode, resp.Header, string(b), resp.Request.URL.String(), nil
}

func parseTrace(s string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		if idx := strings.IndexByte(line, '='); idx > 0 {
			m[strings.TrimSpace(line[:idx])] = strings.TrimSpace(line[idx+1:])
		}
	}
	return m
}

func apiReq(ctrlPort int, method, pathStr string, body []byte) (int, []byte, error) {
	c := &http.Client{Timeout: 8 * time.Second}
	var br io.Reader
	if body != nil {
		br = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", ctrlPort, pathStr), br)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, nil
}

func waitForMihomo(ctrlPort int, maxWait time.Duration) error {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		if code, _, err := apiReq(ctrlPort, "GET", "/version", nil); err == nil && code == 200 {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for temp mihomo API on port %d", ctrlPort)
}

func testDelayOnce(ctrlPort int, provider, name string, isTopLevel bool) (int, bool) {
	var p string
	if isTopLevel {
		p = fmt.Sprintf("/proxies/%s/delay?timeout=4000&url=%s",
			url.PathEscape(name), url.QueryEscape("https://www.gstatic.com/generate_204"))
	} else {
		p = fmt.Sprintf("/providers/proxies/%s/%s/healthcheck?timeout=4000&url=%s",
			url.PathEscape(provider), url.PathEscape(name), url.QueryEscape("https://www.gstatic.com/generate_204"))
	}
	code, b, err := apiReq(ctrlPort, "GET", p, nil)
	if err != nil || code != 200 {
		return 0, false
	}
	var resp struct {
		Delay int `json:"delay"`
	}
	if json.Unmarshal(b, &resp) == nil && resp.Delay > 0 {
		return resp.Delay, true
	}
	return 0, false
}

func testDelayAndLoss(ctrlPort int, provider, name string, isTopLevel bool) (bool, int, int) {
	d1, ok1 := testDelayOnce(ctrlPort, provider, name, isTopLevel)
	if !ok1 {
		return false, 0, 100
	}
	time.Sleep(180 * time.Millisecond)
	d2, ok2 := testDelayOnce(ctrlPort, provider, name, isTopLevel)
	time.Sleep(180 * time.Millisecond)
	d3, ok3 := testDelayOnce(ctrlPort, provider, name, isTopLevel)
	sum, cnt := d1, 1
	if ok2 {
		sum += d2
		cnt++
	}
	if ok3 {
		sum += d3
		cnt++
	}
	return true, sum / cnt, ((3 - cnt) * 100) / 3
}

func probeNode(cfg Config, workerIdx int, node NodeResult) NodeResult {
	port := cfg.BasePort + workerIdx
	payload, _ := json.Marshal(map[string]string{"name": node.Name})
	if code, _, err := apiReq(cfg.CtrlPort, "PUT", fmt.Sprintf("/proxies/WORKER_%d", workerIdx), payload); err != nil || code != 204 {
		node.Alive = false
		node.Claude = &ServiceCheck{Status: "unreachable", Detail: "切换失败"}
		return node
	}

	cFollow := makeProxyClient(port, cfg.TimeoutSec, true)
	cNoRedir := makeProxyClient(port, cfg.TimeoutSec, false)

	// 1. Dual-stack IPv4 + IPv6 + CF trace
	var ipv4, ipv6 string
	var trace map[string]string
	var wg1 sync.WaitGroup
	wg1.Add(3)
	go func() {
		defer wg1.Done()
		if _, _, body, _, err := doGetBody(cFollow, "https://api4.ipify.org", nil); err == nil && isIPv4(body) {
			ipv4 = strings.TrimSpace(body)
		}
	}()
	go func() {
		defer wg1.Done()
		c6 := makeProxyClient(port, 5, true)
		if _, _, body, _, err := doGetBody(c6, "https://api6.ipify.org", nil); err == nil && isIPv6(body) {
			ipv6 = strings.TrimSpace(body)
		}
	}()
	go func() {
		defer wg1.Done()
		if _, _, body, _, err := doGetBody(cFollow, "https://claude.ai/cdn-cgi/trace", nil); err == nil && strings.Contains(body, "ip=") {
			trace = parseTrace(body)
		} else if _, _, body2, _, err2 := doGetBody(cFollow, "https://1.1.1.1/cdn-cgi/trace", nil); err2 == nil && strings.Contains(body2, "ip=") {
			trace = parseTrace(body2)
		}
	}()
	wg1.Wait()

	if trace != nil && trace["ip"] != "" {
		if ipv4 == "" && isIPv4(trace["ip"]) {
			ipv4 = trace["ip"]
		}
		if ipv6 == "" && isIPv6(trace["ip"]) {
			ipv6 = trace["ip"]
		}
	}

	primaryIP := ipv4
	if primaryIP == "" {
		primaryIP = ipv6
	}
	if ipv4 != "" && ipv6 != "" {
		node.StackType = "双栈(v4+v6)"
	} else if ipv4 != "" {
		node.StackType = "仅IPv4"
	} else if ipv6 != "" {
		node.StackType = "仅IPv6"
	} else {
		node.StackType = "无外网"
	}

	if primaryIP == "" {
		node.Alive = false
		node.Claude = &ServiceCheck{Status: "unreachable", Detail: "无法连通外网"}
		node.OpenAI = &ServiceCheck{Status: "unreachable", Detail: "-"}
		node.Netflix, node.YouTube, node.Disney, node.TikTok = "-", "-", "-", "-"
		return node
	}

	node.Alive = true
	node.ExitIP = primaryIP
	node.IPv4 = ipv4
	node.IPv6 = ipv6
	cfLoc := strings.ToUpper(trace["loc"])
	if cfLoc == "" {
		cfLoc = "?"
	}
	node.CFLoc = cfLoc

	// 2. Parallel AI + Streaming probes
	var wg2 sync.WaitGroup
	wg2.Add(6)

	go func() {
		defer wg2.Done()
		if claudeUnsupported[cfLoc] {
			node.Claude = &ServiceCheck{Status: "unsupported_region", Loc: cfLoc, Detail: fmt.Sprintf("不支持地区(%s)", cfLoc)}
			return
		}
		req, _ := http.NewRequest("POST", "https://api.anthropic.com/v1/messages", strings.NewReader("{}"))
		req.Header.Set("User-Agent", browserUA)
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("content-type", "application/json")
		resp, err := cFollow.Do(req)
		if err != nil {
			node.Claude = &ServiceCheck{Status: "error", Loc: cfLoc, Detail: "API超时"}
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == 401 || resp.StatusCode == 400 {
			node.Claude = &ServiceCheck{Status: "ok", Loc: cfLoc, HTTP: resp.StatusCode, Detail: fmt.Sprintf("直通(%s)", cfLoc)}
		} else if resp.StatusCode == 403 {
			if strings.Contains(strings.ToLower(string(b)), "region") || strings.Contains(strings.ToLower(string(b)), "country") {
				node.Claude = &ServiceCheck{Status: "unsupported_region", Loc: cfLoc, HTTP: 403, Detail: fmt.Sprintf("地区受限(%s)", cfLoc)}
			} else {
				node.Claude = &ServiceCheck{Status: "blocked", Loc: cfLoc, HTTP: 403, Detail: "被拒绝(403)"}
			}
		} else {
			node.Claude = &ServiceCheck{Status: "unknown", Loc: cfLoc, HTTP: resp.StatusCode, Detail: fmt.Sprintf("HTTP %d", resp.StatusCode)}
		}
	}()

	go func() {
		defer wg2.Done()
		code, _, body, _, err := doGetBody(cFollow, "https://api.openai.com/v1/models", nil)
		if err != nil {
			node.OpenAI = &ServiceCheck{Status: "error", Detail: "超时"}
			return
		}
		if code == 401 {
			node.OpenAI = &ServiceCheck{Status: "ok", HTTP: 401, Detail: "直通"}
		} else if code == 403 {
			if strings.Contains(strings.ToLower(body), "country") {
				node.OpenAI = &ServiceCheck{Status: "unsupported_region", HTTP: 403, Detail: "地区受限"}
			} else {
				node.OpenAI = &ServiceCheck{Status: "blocked", HTTP: 403, Detail: "403拦截"}
			}
		} else {
			node.OpenAI = &ServiceCheck{Status: "unknown", HTTP: code, Detail: fmt.Sprintf("HTTP %d", code)}
		}
	}()

	go func() {
		defer wg2.Done()
		c1, _, _, _, e1 := doGetBody(cNoRedir, "https://www.netflix.com/title/81280792", nil)
		if e1 == nil && (c1 == 200 || c1 == 301 || c1 == 302) {
			node.Netflix = "全解锁"
			return
		}
		c2, _, _, _, e2 := doGetBody(cNoRedir, "https://www.netflix.com/title/80018499", nil)
		if e2 == nil && (c2 == 200 || c2 == 301 || c2 == 302) {
			node.Netflix = "仅自制剧"
			return
		}
		if e1 != nil && e2 != nil {
			node.Netflix = "超时"
			return
		}
		node.Netflix = "不支持"
	}()

	go func() {
		defer wg2.Done()
		_, _, body, _, err := doGetBody(cFollow, "https://www.youtube.com/premium", map[string]string{
			"Accept-Language": "en-US,en;q=0.9",
			"Accept-Encoding": "gzip",
		})
		if err != nil {
			node.YouTube = "超时"
			return
		}
		reg := "?"
		if m := ytGLRe.FindStringSubmatch(body); m != nil {
			reg = strings.ToUpper(m[1])
		}
		if strings.Contains(body, "YouTube Premium is not available in your country") {
			node.YouTube = fmt.Sprintf("不支持(%s)", reg)
		} else if reg == "CN" {
			node.YouTube = "送中(CN)"
		} else if reg != "?" {
			node.YouTube = fmt.Sprintf("解锁(%s)", reg)
		} else {
			node.YouTube = "可访问"
		}
	}()

	go func() {
		defer wg2.Done()
		code, _, _, finalURL, err := doGetBody(cFollow, "https://www.disneyplus.com/", nil)
		if err != nil {
			node.Disney = "超时"
		} else if strings.Contains(finalURL, "unavailable") || code == 403 || code == 451 {
			node.Disney = "不支持"
		} else if code == 200 {
			node.Disney = "解锁"
		} else {
			node.Disney = fmt.Sprintf("HTTP %d", code)
		}
	}()

	go func() {
		defer wg2.Done()
		code, hdr, body, _, err := doGetBody(cFollow, "https://www.tiktok.com/", map[string]string{
			"Accept-Language": "en-US,en;q=0.9",
			"Accept-Encoding": "gzip",
		})
		if err != nil {
			node.TikTok = "超时"
			return
		}
		reg := ""
		if m := ttRegRe.FindStringSubmatch(body); m != nil {
			reg = strings.ToUpper(m[1])
		} else if sc := hdr.Get("store-country-code"); len(sc) == 2 {
			reg = strings.ToUpper(sc)
		}
		if reg != "" {
			if reg == "CN" || reg == "HK" {
				node.TikTok = fmt.Sprintf("不支持(%s)", reg)
			} else {
				node.TikTok = fmt.Sprintf("解锁(%s)", reg)
			}
			return
		}
		if code == 403 || code == 451 || strings.Contains(strings.ToLower(body), "not available in your") {
			node.TikTok = "不支持"
			return
		}
		if code == 200 && (hdr.Get("x-tt-logid") != "" || strings.Contains(strings.Join(hdr.Values("Set-Cookie"), ";"), "ttwid=") || strings.Contains(body, "TikTok")) {
			node.TikTok = "可访问(无地区标)"
			return
		}
		node.TikTok = fmt.Sprintf("受限(HTTP %d)", code)
	}()

	wg2.Wait()
	return node
}

func parseScamFlag(html, label string) bool {
	re := regexp.MustCompile(`(?i)<th>` + regexp.QuoteMeta(label) + `</th>\s*<td><div class="risk (yes|no|unknown|na)">`)
	if m := re.FindStringSubmatch(html); m != nil {
		return strings.EqualFold(m[1], "yes")
	}
	return false
}

func classifyIP(ip string, info *IPIntel) {
	orgText := info.ISP + " " + info.Org + " " + info.AS
	if info.IsDatacenter || info.ScamServer {
		info.IPType = "机房/IDC"
		info.IsTrueResidential = false
	} else if hostingRe.MatchString(orgText) {
		info.IPType = "小机房/托管商"
		info.IsTrueResidential = false
	} else if info.IsMobile {
		info.IPType = "移动宽带"
		info.IsTrueResidential = true
	} else if (resISPRe.MatchString(orgText) || resRDNSRe.MatchString(info.Reverse)) && !info.ScamVPN && !info.ScamProxy && !info.IsProxy {
		info.IPType = "真家宽/ISP"
		info.IsTrueResidential = true
	} else if isIPv6(ip) {
		info.IPType = "小机房/IPv6(待核验)"
		info.IsTrueResidential = false
	} else if info.ScamVPN || info.ScamProxy || info.IsProxy {
		info.IPType = "商业/代理段"
		info.IsTrueResidential = false
	} else {
		info.IPType = "小运营商/商业(非真家宽)"
		info.IsTrueResidential = false
	}
	info.IsResidential = info.IsTrueResidential
	info.AnyProxyFlag = info.IsProxy || info.ScamVPN || info.ScamProxy || info.ScamTor
}

func queryAllIPIntel(ips []string, proxyAddr string) map[string]*IPIntel {
	intel := make(map[string]*IPIntel, len(ips))
	for _, ip := range ips {
		intel[ip] = &IPIntel{Country: "?", NativeStatus: "未知", IPType: "未知"}
	}
	client := makeDirectClient(proxyAddr, 10)
	directClient := makeDirectClient("", 12)

	for i := 0; i < len(ips); i += 90 {
		end := i + 90
		if end > len(ips) {
			end = len(ips)
		}
		chunk := ips[i:end]
		body, _ := json.Marshal(chunk)
		resp, err := directClient.Post("http://ip-api.com/batch?fields=status,query,countryCode,city,isp,org,as,reverse,hosting,proxy,mobile", "application/json", bytes.NewReader(body))
		if err != nil {
			resp, err = client.Post("http://ip-api.com/batch?fields=status,query,countryCode,city,isp,org,as,reverse,hosting,proxy,mobile", "application/json", bytes.NewReader(body))
		}
		if err == nil {
			var arr []struct {
				Status      string `json:"status"`
				Query       string `json:"query"`
				CountryCode string `json:"countryCode"`
				City        string `json:"city"`
				ISP         string `json:"isp"`
				Org         string `json:"org"`
				AS          string `json:"as"`
				Reverse     string `json:"reverse"`
				Hosting     bool   `json:"hosting"`
				Proxy       bool   `json:"proxy"`
				Mobile      bool   `json:"mobile"`
			}
			if json.NewDecoder(resp.Body).Decode(&arr) == nil {
				for _, d := range arr {
					if d.Status == "success" && d.Query != "" {
						asn := ""
						if sp := strings.Fields(d.AS); len(sp) > 0 {
							asn = sp[0]
						}
						org := d.Org
						if org == "" {
							org = d.ISP
						}
						intel[d.Query] = &IPIntel{
							Country:      strings.ToUpper(d.CountryCode),
							City:         d.City,
							ASN:          asn,
							AS:           d.AS,
							Org:          org,
							ISP:          d.ISP,
							Reverse:      d.Reverse,
							IsDatacenter: d.Hosting,
							IsProxy:      d.Proxy,
							IsMobile:     d.Mobile,
							NativeStatus: "未知",
						}
					}
				}
			}
			resp.Body.Close()
		}
	}

	ch := make(chan string, len(ips))
	for _, ip := range ips {
		ch <- ip
	}
	close(ch)
	var wg sync.WaitGroup
	for w := 0; w < 6; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ip := range ch {
				info := intel[ip]
				if _, _, html, _, err := doGetBody(client, "https://scamalytics.com/ip/"+url.PathEscape(ip), nil); err == nil && html != "" {
					if m := scamScRe.FindStringSubmatch(html); m != nil {
						if sc, err := strconv.Atoi(m[1]); err == nil {
							info.FraudScore = &sc
						}
					}
					if m := scamRkRe.FindStringSubmatch(html); m != nil {
						info.FraudRisk = m[1]
					}
					info.ScamServer = parseScamFlag(html, "Server")
					info.ScamVPN = parseScamFlag(html, "Anonymizing VPN")
					info.ScamProxy = parseScamFlag(html, "Public Proxy") || parseScamFlag(html, "Web Proxy")
					info.ScamTor = parseScamFlag(html, "Tor Exit Node")
				}
				if _, _, rbody, _, err := doGetBody(client, "https://rdap.org/ip/"+url.PathEscape(ip), nil); err == nil && rbody != "" {
					var rd struct {
						Country string `json:"country"`
					}
					if json.Unmarshal([]byte(rbody), &rd) == nil && len(rd.Country) == 2 {
						rc := strings.ToUpper(rd.Country)
						info.RDAPCountry = rc
						if info.Country != "" && info.Country != "?" {
							if rc == info.Country {
								info.NativeStatus = "原生"
							} else {
								info.NativeStatus = fmt.Sprintf("广播(%s→%s)", rc, info.Country)
							}
						}
					}
				}
				classifyIP(ip, info)
			}
		}()
	}
	wg.Wait()
	return intel
}

func rateClaude(r *NodeResult) ClaudeSafety {
	if !r.Alive {
		return ClaudeSafety{Grade: "离线", Reason: "节点超时"}
	}
	if r.Claude == nil || r.Claude.Status != "ok" {
		detail := "不可用"
		if r.Claude != nil {
			detail = r.Claude.Detail
		}
		return ClaudeSafety{Grade: "不可用", Reason: detail}
	}
	p := strings.ToLower(r.Provider)
	isFree := p == "free" || p == "subapi" || strings.Contains(p, "free")
	isSelf := p == "my" || p == "self"
	isPrivate := p == "zanzhz" || strings.Contains(p, "private")
	isAirport := !isFree && !isSelf && !isPrivate

	info := r.IPInfo
	score := -1
	if info != nil && info.FraudScore != nil {
		score = *info.FraudScore
	}
	anyProxy := info != nil && info.AnyProxyFlag
	isTrueRes := info != nil && info.IsTrueResidential
	v6Only := r.IPv4 == "" && r.IPv6 != ""
	jumped := r.IPChange != nil && r.IPChange.Changed

	var tags []string
	if isSelf {
		tags = append(tags, "自建独享")
	} else if isPrivate {
		tags = append(tags, "小众/自用")
	} else if isAirport {
		tags = append(tags, "机场共享")
	} else {
		tags = append(tags, "公开免费")
	}
	if isTrueRes {
		tags = append(tags, "真家宽")
	}
	if v6Only {
		tags = append(tags, "仅IPv6")
	}
	if jumped {
		tags = append(tags, "跳IP")
	}
	if r.IPCollision >= 2 {
		tags = append(tags, fmt.Sprintf("同IP×%d", r.IPCollision))
	}
	if anyProxy {
		tags = append(tags, "代理库标记")
	}
	if score >= 0 {
		tags = append(tags, fmt.Sprintf("欺诈分:%d", score))
	}
	reason := strings.Join(tags, " / ")

	if isFree || score >= 65 {
		return ClaudeSafety{Grade: "C (高危)", Reason: reason}
	}
	if isSelf && !anyProxy && !v6Only && (score < 0 || score < 25) && r.IPCollision <= 1 && !jumped {
		return ClaudeSafety{Grade: "S (推荐)", Reason: reason}
	}
	if (isSelf || isPrivate) && !anyProxy && (score < 0 || score < 30) && r.IPCollision <= 1 {
		if v6Only {
			return ClaudeSafety{Grade: "A (较安全/仅v6)", Reason: reason}
		}
		return ClaudeSafety{Grade: "S (推荐)", Reason: reason}
	}
	if isTrueRes && !anyProxy && (score < 0 || score < 25) && r.IPCollision <= 2 {
		return ClaudeSafety{Grade: "A (较安全)", Reason: reason}
	}
	if (isSelf || isPrivate) && (score < 0 || score < 50) {
		return ClaudeSafety{Grade: "A (较安全)", Reason: reason}
	}
	if isAirport && !anyProxy && (score < 0 || score < 35) && r.IPCollision <= 2 && !jumped {
		return ClaudeSafety{Grade: "B (可用/慎登主号)", Reason: reason}
	}
	if score >= 50 {
		return ClaudeSafety{Grade: "C (高危)", Reason: reason}
	}
	return ClaudeSafety{Grade: "B (谨慎)", Reason: reason}
}

func updateHistory(histPath string, results []NodeResult, ts string) map[string]*IPChange {
	hist := map[string][]HistoryEntry{}
	if b, err := os.ReadFile(histPath); err == nil {
		_ = json.Unmarshal(b, &hist)
	}
	out := map[string]*IPChange{}
	for _, r := range results {
		if !r.Alive || r.ExitIP == "" {
			continue
		}
		k := r.Provider + "::" + r.Name
		prev := hist[k]
		if len(prev) == 0 {
			out[k] = &IPChange{Status: "首次记录", Streak: 1}
		} else {
			last := prev[len(prev)-1]
			if last.ExitIP == r.ExitIP {
				streak := 1
				for i := len(prev) - 1; i >= 0; i-- {
					if prev[i].ExitIP == r.ExitIP {
						streak++
					} else {
						break
					}
				}
				out[k] = &IPChange{Status: fmt.Sprintf("稳定(×%d)", streak), Streak: streak, PrevIP: last.ExitIP}
			} else {
				out[k] = &IPChange{Status: "跳IP!", Changed: true, Streak: 1, PrevIP: last.ExitIP}
			}
		}
		prev = append(prev, HistoryEntry{TS: ts, ExitIP: r.ExitIP, IPv4: r.IPv4, IPv6: r.IPv6})
		if len(prev) > 20 {
			prev = prev[len(prev)-20:]
		}
		hist[k] = prev
	}
	_ = os.MkdirAll(filepath.Dir(histPath), 0755)
	if b, err := json.MarshalIndent(hist, "", "  "); err == nil {
		_ = os.WriteFile(histPath, b, 0644)
	}
	return out
}

func updatePureGroup(cfg Config, rb ResolvedBackend, results []NodeResult) string {
	if !cfg.UpdatePureGroup || rb.ProfileEditPath == "" || len(rb.RestartCmd) == 0 {
		return ""
	}
	type cand struct {
		name  string
		delay int
		res   bool
	}
	seenIP := map[string]bool{}
	var cands []cand
	for _, r := range results {
		if !r.Alive || r.IPInfo == nil || r.IPv4 == "" {
			continue
		}
		if r.Provider == "my" || r.Provider == "zanzhz" {
			continue
		}
		if strings.Contains(r.Name, "'") {
			continue
		}
		ip := r.IPInfo
		if ip.AnyProxyFlag || ip.IsDatacenter || ip.ScamServer {
			continue
		}
		if ip.FraudScore != nil && *ip.FraudScore >= 35 {
			continue
		}
		if !ip.IsTrueResidential && hostingRe.MatchString(ip.ISP+" "+ip.Org+" "+ip.AS) {
			continue
		}
		if seenIP[r.IPv4] {
			continue
		}
		seenIP[r.IPv4] = true
		cands = append(cands, cand{name: r.Name, delay: r.Delay, res: ip.IsTrueResidential})
	}
	if len(cands) < cfg.PureMinNodes {
		return fmt.Sprintf("纯净组未更新(仅筛出%d个<%d)", len(cands), cfg.PureMinNodes)
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].res != cands[j].res {
			return cands[i].res
		}
		return cands[i].delay < cands[j].delay
	})

	var parts []string
	for _, c := range cands {
		parts = append(parts, regexp.QuoteMeta(c.name))
	}
	filterExpr := strings.Join(parts, "|")

	origBytes, err := os.ReadFile(rb.ProfileEditPath)
	if err != nil {
		return "纯净组更新失败(读取配置失败)"
	}
	lines := strings.Split(string(origBytes), "\n")
	inPure, replaced := false, false
	pureInsertIdx := -1
	pureIndent := "    "
	matchName := strings.TrimSpace(cfg.PureGroupName)
	if matchName == "" {
		matchName = "纯净IP"
	}
	for i, l := range lines {
		trimmed := strings.TrimSpace(l)
		if strings.HasPrefix(trimmed, "- name:") {
			if inPure && !replaced {
				pureInsertIdx = i
			}
			inPure = strings.Contains(trimmed, matchName) || strings.Contains(trimmed, "纯净IP")
			if inPure {
				lead := len(l) - len(strings.TrimLeft(l, " "))
				pureIndent = strings.Repeat(" ", lead+2)
			}
			continue
		}
		if inPure && !replaced && strings.HasPrefix(trimmed, "filter:") {
			lead := len(l) - len(strings.TrimLeft(l, " "))
			lines[i] = strings.Repeat(" ", lead) + "filter: '" + filterExpr + "'"
			replaced = true
		}
		if inPure && !replaced && len(l) > 0 && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "#") {
			pureInsertIdx = i
			inPure = false
		}
	}
	if inPure && !replaced {
		pureInsertIdx = len(lines)
	}
	if !replaced {
		if pureInsertIdx < 0 {
			return "纯净组未更新(未找到纯净IP策略组)"
		}
		filterLine := pureIndent + "filter: '" + filterExpr + "'"
		lines = append(lines[:pureInsertIdx], append([]string{filterLine}, lines[pureInsertIdx:]...)...)
	}

	tmpProf := filepath.Join(os.TempDir(), "node-audit-profile-new.yaml")
	_ = os.WriteFile(tmpProf, []byte(strings.Join(lines, "\n")), 0644)
	defer os.Remove(tmpProf)

	runDir := filepath.Dir(rb.ConfigYAMLPath)
	if err := exec.Command(rb.MihomoBin, "-t", "-d", runDir, "-f", tmpProf).Run(); err != nil {
		return "纯净组未更新(语法校验失败)"
	}

	_ = os.MkdirAll(cfg.BackupDir, 0755)
	stamp := time.Now().Format("200601021504")
	bakPath := filepath.Join(cfg.BackupDir, filepath.Base(rb.ProfileEditPath)+".bak-pureauto-"+stamp)
	_ = os.WriteFile(bakPath, origBytes, 0644)
	_ = os.WriteFile(rb.ProfileEditPath, []byte(strings.Join(lines, "\n")), 0644)

	_ = exec.Command(rb.RestartCmd[0], rb.RestartCmd[1:]...).Run()

	ok := false
	for i := 0; i < 12; i++ {
		time.Sleep(2 * time.Second)
		req, _ := http.NewRequest("GET", rb.ControlAPI+"/version", nil)
		if rb.ControlSecret != "" {
			req.Header.Set("Authorization", "Bearer "+rb.ControlSecret)
		}
		if resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				ok = true
				break
			}
		}
	}
	if !ok {
		_ = os.WriteFile(rb.ProfileEditPath, origBytes, 0644)
		_ = exec.Command(rb.RestartCmd[0], rb.RestartCmd[1:]...).Run()
		return "纯净组重启异常，已自动回滚"
	}

	best := cands[0].name
	body, _ := json.Marshal(map[string]string{"name": best})
	for i := 0; i < 6; i++ {
		req, _ := http.NewRequest("PUT", rb.ControlAPI+"/proxies/"+url.PathEscape(cfg.PureGroupName), bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if rb.ControlSecret != "" {
			req.Header.Set("Authorization", "Bearer "+rb.ControlSecret)
		}
		if resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 204 {
				break
			}
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Sprintf("纯净IP组已更新(%d节点，首选:%s)", len(cands), best)
}

func postTelegramText(tg TelegramConfig, htmlText string) error {
	if tg.BotToken == "" || tg.ChatID == "" {
		return fmt.Errorf("未配置 bot_token 或 chat_id")
	}
	payload, _ := json.Marshal(map[string]any{
		"chat_id":                  tg.ChatID,
		"text":                     htmlText,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	})
	apiURL := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", tg.BotToken)
	client := makeDirectClient(tg.Proxy, 15)
	resp, err := client.Post(apiURL, "application/json", bytes.NewReader(payload))
	if err != nil && tg.Proxy != "" {
		resp, err = makeDirectClient("", 15).Post(apiURL, "application/json", bytes.NewReader(payload))
	}
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		rb, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(rb))
	}
	return nil
}

func sendTelegramReport(cfg Config, data *AuditOutput) error {
	if !cfg.Telegram.Enabled {
		return nil
	}
	var saLines, resLines, warnLines []string
	for _, r := range data.Results {
		if !r.Alive {
			continue
		}
		g := r.ClaudeSafety.Grade
		if strings.HasPrefix(g, "S") || strings.HasPrefix(g, "A") {
			sc := "-"
			if r.IPInfo != nil && r.IPInfo.FraudScore != nil {
				sc = strconv.Itoa(*r.IPInfo.FraudScore)
			}
			saLines = append(saLines, fmt.Sprintf("• <code>[%s]</code> %s (%dms | 分:%s | %s)", r.Provider, htmlEsc(r.Name), r.Delay, sc, g))
		}
		if r.IPInfo != nil && r.IPInfo.IsTrueResidential {
			resLines = append(resLines, fmt.Sprintf("• <code>[%s]</code> %s (%s | %dms)", r.Provider, htmlEsc(r.Name), r.IPInfo.Country, r.Delay))
		}
		if r.IPChange != nil && r.IPChange.Changed {
			warnLines = append(warnLines, fmt.Sprintf("• 跳IP: %s (<code>%s</code>→<code>%s</code>)", htmlEsc(r.Name), r.IPChange.PrevIP, r.ExitIP))
		}
		if r.LossPct >= 30 {
			warnLines = append(warnLines, fmt.Sprintf("• 高丢包(%d%%): %s", r.LossPct, htmlEsc(r.Name)))
		}
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("<b>📡 路由器节点体检报告</b> (<code>%s</code>)\n", data.Backend))
	b.WriteString(fmt.Sprintf("存活：<b>%d / %d</b> | 独立IP：<b>%d</b>\n", data.AliveCount, data.TotalNodes, data.UniqueExitIPs))
	if data.PureUpdateNote != "" {
		b.WriteString(fmt.Sprintf("纯净组：%s\n", htmlEsc(data.PureUpdateNote)))
	}
	b.WriteString("\n<b>🤖 Claude S/A 安全推荐</b>\n")
	if len(saLines) == 0 {
		b.WriteString("• 无\n")
	} else {
		for i, l := range saLines {
			if i >= 8 {
				b.WriteString(fmt.Sprintf("• ...共 %d 个\n", len(saLines)))
				break
			}
			b.WriteString(l + "\n")
		}
	}
	if len(resLines) > 0 {
		b.WriteString("\n<b>🏠 真家宽 / ISP 节点</b>\n")
		for i, l := range resLines {
			if i >= 6 {
				break
			}
			b.WriteString(l + "\n")
		}
	}
	if len(warnLines) > 0 {
		b.WriteString("\n<b>⚠️ 异常告警</b>\n")
		for i, l := range warnLines {
			if i >= 6 {
				b.WriteString(fmt.Sprintf("• ...共 %d 条告警\n", len(warnLines)))
				break
			}
			b.WriteString(l + "\n")
		}
	}
	if cfg.Telegram.DashboardURL != "" {
		b.WriteString(fmt.Sprintf("\n🔗 <a href=\"%s\">打开完整交互式看板</a>", cfg.Telegram.DashboardURL))
	}
	return postTelegramText(cfg.Telegram, b.String())
}

func htmlEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func copyProviderYamls(srcDir, dstDir string) {
	if srcDir == "" {
		return
	}
	_ = os.MkdirAll(dstDir, 0755)
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".yaml") {
			if b, err := os.ReadFile(filepath.Join(srcDir, e.Name())); err == nil {
				_ = os.WriteFile(filepath.Join(dstDir, e.Name()), b, 0644)
			}
		}
	}
}

func fetchCustomSubs(cfg Config, dstProviderDir string) (string, []string) {
	if len(cfg.CustomSubURLs) == 0 {
		return "", nil
	}
	_ = os.MkdirAll(dstProviderDir, 0755)
	client := makeDirectClient(cfg.FetchProxy, 20)
	directClient := makeDirectClient("", 20)

	var sb strings.Builder
	var names []string
	for idx, rawURL := range cfg.CustomSubURLs {
		u := strings.TrimSpace(rawURL)
		if u == "" {
			continue
		}
		name := fmt.Sprintf("sub_%d", idx+1)
		code, _, body, _, err := doGetBody(client, u, map[string]string{"User-Agent": "clash.meta"})
		if err != nil || code != 200 || len(body) < 20 {
			code, _, body, _, err = doGetBody(directClient, u, map[string]string{"User-Agent": "clash.meta"})
		}
		if err != nil || code != 200 || len(body) < 20 {
			fmt.Printf("[WARN] failed to fetch custom sub %s: err=%v code=%d\n", u, err, code)
			continue
		}
		// Extract proxies: block cleanly so full clash configs also load as a provider
		if pBlock := extractTopLevelBlock(body, "proxies"); pBlock != "" {
			body = pBlock + "\n"
		}
		fileName := name + ".yaml"
		_ = os.WriteFile(filepath.Join(dstProviderDir, fileName), []byte(body), 0644)
		sb.WriteString(fmt.Sprintf("  %s:\n    type: file\n    path: ./proxy_provider/%s\n", name, fileName))
		names = append(names, name)
	}
	return sb.String(), names
}

func main() {
	cfgPath := flag.String("config", "/etc/node-audit/config.json", "path to config.json")
	noPure := flag.Bool("no-pure-update", false, "skip updating pure IP group")
	noTG := flag.Bool("no-telegram", false, "skip sending telegram notification")
	testTG := flag.Bool("test-telegram", false, "send a test telegram message and exit")
	flag.Parse()

	cfg := loadConfig(*cfgPath)
	if *testTG {
		msg := fmt.Sprintf("<b>✅ Node Audit 推送测试成功</b>\n时间：%s\n看板：<a href=\"%s\">点击打开</a>",
			time.Now().Format("2006-01-02 15:04:05"), cfg.Telegram.DashboardURL)
		if err := postTelegramText(cfg.Telegram, msg); err != nil {
			fmt.Fprintf(os.Stderr, "Telegram 测试失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Telegram 测试消息发送成功！")
		return
	}

	if *noPure {
		cfg.UpdatePureGroup = false
	}
	if *noTG {
		cfg.Telegram.Enabled = false
	}

	rb := resolveBackend(cfg)
	fmt.Printf("[node-audit] start %s | backend=%s | mihomo=%s\n",
		time.Now().Format("2006-01-02 15:04:05"), rb.Mode, rb.MihomoBin)

	workDir := filepath.Join(os.TempDir(), "node-audit-run")
	_ = os.RemoveAll(workDir)
	provDstDir := filepath.Join(workDir, "proxy_provider")
	copyProviderYamls(rb.ProviderSrcDir, provDstDir)

	var providersBlock, proxiesBlock string
	var allProvNames []string

	if rb.ConfigYAMLPath != "" && fileExists(rb.ConfigYAMLPath) {
		if rawBytes, err := os.ReadFile(rb.ConfigYAMLPath); err == nil {
			rawText := string(rawBytes)
			providersBlock, allProvNames = extractProvidersBlock(rawText)
			proxiesBlock = extractTopLevelBlock(rawText, "proxies")
		}
	}

	// Merge custom remote subscription URLs if configured
	if customProvYAML, customNames := fetchCustomSubs(cfg, provDstDir); len(customNames) > 0 {
		if providersBlock == "" {
			providersBlock = "proxy-providers:\n" + customProvYAML
		} else {
			providersBlock = providersBlock + "\n" + customProvYAML
		}
		allProvNames = append(allProvNames, customNames...)
	}

	skipMap := map[string]bool{}
	for _, s := range cfg.SkipProviders {
		skipMap[s] = true
	}
	var activeProvs []string
	for _, n := range allProvNames {
		if !skipMap[n] {
			activeProvs = append(activeProvs, n)
		}
	}

	isTopLevelMode := len(activeProvs) == 0
	if isTopLevelMode && proxiesBlock == "" {
		fmt.Fprintln(os.Stderr, "[FATAL] no proxy-providers or proxies found; check backend/config settings")
		os.Exit(1)
	}

	var listeners, groups, useBlock strings.Builder
	for _, p := range activeProvs {
		useBlock.WriteString("      - " + p + "\n")
	}
	for i := 0; i < cfg.Workers; i++ {
		listeners.WriteString(fmt.Sprintf("  - name: w%d\n    type: mixed\n    port: %d\n    listen: 127.0.0.1\n    proxy: WORKER_%d\n", i, cfg.BasePort+i, i))
		if isTopLevelMode {
			groups.WriteString(fmt.Sprintf("  - name: WORKER_%d\n    type: select\n    include-all-proxies: true\n", i))
		} else if proxiesBlock != "" {
			groups.WriteString(fmt.Sprintf("  - name: WORKER_%d\n    type: select\n    include-all-proxies: true\n    use:\n%s", i, useBlock.String()))
		} else {
			groups.WriteString(fmt.Sprintf("  - name: WORKER_%d\n    type: select\n    use:\n%s", i, useBlock.String()))
		}
	}

	tempYAML := fmt.Sprintf(`mixed-port: %d
allow-lan: false
bind-address: 127.0.0.1
mode: rule
log-level: error
external-controller: 127.0.0.1:%d
unified-delay: true
ipv6: true
dns:
  enable: false

%s

listeners:
%s
%s

proxy-groups:
%s
rules:
  - MATCH,DIRECT
`, cfg.CtrlPort-1200, cfg.CtrlPort, proxiesBlock, listeners.String(), providersBlock, groups.String())

	tempCfgPath := filepath.Join(workDir, "config.yaml")
	_ = os.WriteFile(tempCfgPath, []byte(tempYAML), 0644)

	if out, err := exec.Command(rb.MihomoBin, "-t", "-d", workDir, "-f", tempCfgPath).CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "[FATAL] temp config invalid: %v\n%s\n", err, string(out))
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, rb.MihomoBin, "-d", workDir, "-f", tempCfgPath)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "[FATAL] start temp mihomo: %v\n", err)
		os.Exit(1)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		_ = os.RemoveAll(workDir)
	}()

	if rb.CgroupProcs != "" {
		if err := os.WriteFile(rb.CgroupProcs, []byte(strconv.Itoa(cmd.Process.Pid)), 0644); err == nil {
			fmt.Printf("[Init] temp mihomo pid=%d joined cgroup\n", cmd.Process.Pid)
		}
	}

	if err := waitForMihomo(cfg.CtrlPort, 30*time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "[FATAL] %v\n", err)
		os.Exit(1)
	}
	time.Sleep(1500 * time.Millisecond)

	provStats := map[string]int{}
	var allNodes []NodeResult

	if !isTopLevelMode {
		_, provBody, err := apiReq(cfg.CtrlPort, "GET", "/providers/proxies", nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[FATAL] get providers: %v\n", err)
			os.Exit(1)
		}
		var provResp struct {
			Providers map[string]struct {
				Proxies []struct {
					Name string `json:"name"`
					Type string `json:"type"`
				} `json:"proxies"`
			} `json:"providers"`
		}
		_ = json.Unmarshal(provBody, &provResp)
		seenNames := map[string]bool{}
		for _, p := range activeProvs {
			list := provResp.Providers[p].Proxies
			provStats[p] = len(list)
			for _, item := range list {
				seenNames[item.Name] = true
				allNodes = append(allNodes, NodeResult{Provider: p, Name: item.Name, Type: item.Type})
			}
		}
		if proxiesBlock != "" {
			if _, pBody, err := apiReq(cfg.CtrlPort, "GET", "/proxies", nil); err == nil {
				var pResp struct {
					Proxies map[string]struct {
						Type string `json:"type"`
					} `json:"proxies"`
				}
				_ = json.Unmarshal(pBody, &pResp)
				skipTypes := map[string]bool{"Direct": true, "Reject": true, "RejectDrop": true, "Compatible": true, "Pass": true, "Selector": true, "URLTest": true, "Fallback": true, "LoadBalance": true}
				skipNames := map[string]bool{"mac-wg": true, "mac-netbird": true, "DIRECT-V4": true}
				var topNodes []NodeResult
				for name, info := range pResp.Proxies {
					if !skipTypes[info.Type] && !skipNames[name] && !seenNames[name] {
						topNodes = append(topNodes, NodeResult{Provider: "my", Name: name, Type: info.Type})
					}
				}
				if len(topNodes) > 0 {
					sort.Slice(topNodes, func(i, j int) bool { return topNodes[i].Name < topNodes[j].Name })
					allNodes = append(topNodes, allNodes...)
					activeProvs = append([]string{"my"}, activeProvs...)
					provStats["my"] = len(topNodes)
				}
			}
		}
	} else {
		_, pBody, err := apiReq(cfg.CtrlPort, "GET", "/proxies", nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[FATAL] get proxies: %v\n", err)
			os.Exit(1)
		}
		var pResp struct {
			Proxies map[string]struct {
				Type string `json:"type"`
			} `json:"proxies"`
		}
		_ = json.Unmarshal(pBody, &pResp)
		skipTypes := map[string]bool{"Direct": true, "Reject": true, "RejectDrop": true, "Compatible": true, "Pass": true, "Selector": true, "URLTest": true, "Fallback": true, "LoadBalance": true}
		for name, info := range pResp.Proxies {
			if !skipTypes[info.Type] {
				allNodes = append(allNodes, NodeResult{Provider: "default", Name: name, Type: info.Type})
			}
		}
		activeProvs = []string{"default"}
		provStats["default"] = len(allNodes)
	}

	fmt.Printf("[1/4] loaded %d nodes across %v\n", len(allNodes), provStats)

	dCh := make(chan int, len(allNodes))
	for i := range allNodes {
		dCh <- i
	}
	close(dCh)
	var dWg sync.WaitGroup
	for w := 0; w < 24; w++ {
		dWg.Add(1)
		go func() {
			defer dWg.Done()
			for idx := range dCh {
				alive, avg, loss := testDelayAndLoss(cfg.CtrlPort, allNodes[idx].Provider, allNodes[idx].Name, isTopLevelMode)
				allNodes[idx].Alive = alive
				allNodes[idx].Delay = avg
				allNodes[idx].LossPct = loss
			}
		}()
	}
	dWg.Wait()

	var aliveIdx []int
	for i := range allNodes {
		if allNodes[i].Alive {
			aliveIdx = append(aliveIdx, i)
		} else {
			allNodes[i].StackType = "-"
			allNodes[i].Claude = &ServiceCheck{Status: "offline", Detail: "延迟超时"}
			allNodes[i].OpenAI = &ServiceCheck{Status: "offline", Detail: "-"}
			allNodes[i].Netflix, allNodes[i].YouTube, allNodes[i].Disney, allNodes[i].TikTok = "-", "-", "-", "-"
		}
	}
	fmt.Printf("[2/4] alive=%d / %d, probing across %d workers...\n", len(aliveIdx), len(allNodes), cfg.Workers)

	pCh := make(chan int, len(aliveIdx))
	for _, i := range aliveIdx {
		pCh <- i
	}
	close(pCh)
	var pWg sync.WaitGroup
	for w := 0; w < cfg.Workers; w++ {
		pWg.Add(1)
		go func(wIdx int) {
			defer pWg.Done()
			for idx := range pCh {
				allNodes[idx] = probeNode(cfg, wIdx, allNodes[idx])
			}
		}(w)
	}
	pWg.Wait()

	_ = cmd.Process.Kill()
	_, _ = cmd.Process.Wait()

	ipCounts := map[string]int{}
	ipSet := map[string]bool{}
	for _, r := range allNodes {
		if r.ExitIP != "" {
			ipCounts[r.ExitIP]++
			ipSet[r.ExitIP] = true
		}
		if r.IPv4 != "" {
			ipSet[r.IPv4] = true
		}
		if r.IPv6 != "" {
			ipSet[r.IPv6] = true
		}
	}
	var uniqueIPs []string
	for ip := range ipSet {
		uniqueIPs = append(uniqueIPs, ip)
	}
	fmt.Printf("[3/4] querying %d unique IPs...\n", len(uniqueIPs))
	intelProxy := cfg.FetchProxy
	if intelProxy == "" {
		intelProxy = cfg.Telegram.Proxy
	}
	intelMap := queryAllIPIntel(uniqueIPs, intelProxy)

	genAt := time.Now().Format(time.RFC3339)
	changeMap := updateHistory(cfg.HistoryFile, allNodes, genAt)

	aliveFinal := 0
	for i := range allNodes {
		r := &allNodes[i]
		if r.Alive {
			aliveFinal++
		}
		if r.ExitIP != "" {
			r.IPInfo = intelMap[r.ExitIP]
			r.IPCollision = ipCounts[r.ExitIP]
		}
		if r.Alive && r.CFLoc != "" && r.CFLoc != "?" && r.IPInfo != nil && r.IPInfo.Country != "" && r.IPInfo.Country != "?" && r.CFLoc != r.IPInfo.Country {
			r.CFDrift = true
		}
		r.IPChange = changeMap[r.Provider+"::"+r.Name]
		r.ClaudeSafety = rateClaude(r)
	}

	provRank := map[string]int{}
	for i, p := range activeProvs {
		provRank[p] = i
	}
	sort.Slice(allNodes, func(i, j int) bool {
		if provRank[allNodes[i].Provider] != provRank[allNodes[j].Provider] {
			return provRank[allNodes[i].Provider] < provRank[allNodes[j].Provider]
		}
		if allNodes[i].Alive != allNodes[j].Alive {
			return allNodes[i].Alive
		}
		return allNodes[i].Delay < allNodes[j].Delay
	})

	pureNote := updatePureGroup(cfg, rb, allNodes)
	if pureNote != "" {
		fmt.Printf("[Pure] %s\n", pureNote)
	}

	out := &AuditOutput{
		GeneratedAt:    genAt,
		Backend:        rb.Mode,
		ProviderOrder:  activeProvs,
		ProviderStats:  provStats,
		TotalNodes:     len(allNodes),
		AliveCount:     aliveFinal,
		UniqueExitIPs:  len(ipCounts),
		IPCounts:       ipCounts,
		PureUpdateNote: pureNote,
		Results:        allNodes,
	}

	_ = os.MkdirAll(cfg.OutDir, 0755)
	jb, _ := json.MarshalIndent(out, "", "  ")
	_ = os.WriteFile(filepath.Join(cfg.OutDir, "results.json"), jb, 0644)
	_ = os.WriteFile(filepath.Join(cfg.OutDir, "report.md"), []byte(renderMarkdown(out)), 0644)
	_ = os.WriteFile(filepath.Join(cfg.OutDir, "report.html"), []byte(renderHTML(out)), 0644)
	fmt.Printf("[4/4] reports written to %s\n", cfg.OutDir)

	if err := sendTelegramReport(cfg, out); err != nil {
		fmt.Printf("[WARN] telegram push failed: %v\n", err)
	} else if cfg.Telegram.Enabled {
		fmt.Println("[Telegram] pushed successfully")
	}
}
