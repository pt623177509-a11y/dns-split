// aone-dns-split：把系统 DNS 固定为 114.114.114.114 和 8.8.8.8。
//
// 背景：aOne 连接时会把系统 DNS 改成它自己的 127.0.0.1:53，并在转发 DNS 时把
// 「当前系统 DNS」当作上游。如果再在本地另起一个 DNS 兜底代理并让系统指向它，
// aOne 与本程序会互相把对方当上游形成死循环（实测 aOne 日志
// "resolverGet upstream dns: [127.0.0.2]" 后全部 i/o timeout）。
//
// 因此本程序只做一件事：每秒检查所有已启用的网络服务，DNS 不是 114 + 8.8.8.8 就改回去。
// aOne 拦截 53 端口的代理会自动以系统 DNS（即这两个公共 DNS）作为外网上游，
// 内网域名仍由 aOne 自己处理。
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	defaultPin      = "223.5.5.5,119.29.29.29,114.114.114.114,8.8.8.8"
	defaultLogPath  = "/var/log/aone-dns-split.log"
	maxLogSize      = 5 * 1024 * 1024
	defaultInterval = 1 // 秒
	maxInterval     = 300
)

// ---------- 日志（只记启动与改回事件，>5MB 截断） ----------

var (
	logMu   sync.Mutex
	logPath string
)

func logf(format string, args ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	if logPath == "" {
		return
	}
	msg := fmt.Sprintf("%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		fmt.Fprint(os.Stderr, msg)
		return
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > maxLogSize {
		_ = f.Truncate(0)
	}
	_, _ = f.WriteString(msg)
}

// logfRate 相同 key 10 分钟内只记一次，避免重复错误刷屏
var (
	logRateMu   sync.Mutex
	logRateSeen = map[string]time.Time{}
)

func logfRate(key, format string, args ...any) {
	logRateMu.Lock()
	now := time.Now()
	if t, ok := logRateSeen[key]; ok && now.Sub(t) < 10*time.Minute {
		logRateMu.Unlock()
		return
	}
	if len(logRateSeen) > 500 {
		logRateSeen = map[string]time.Time{}
	}
	logRateSeen[key] = now
	logRateMu.Unlock()
	logf(format, args...)
}

// ---------- networksetup 封装 ----------

func runOut(cmd string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, cmd, args...).Output()
	if ctx.Err() == context.DeadlineExceeded {
		return string(out), fmt.Errorf("%s: 超时", cmd)
	}
	return string(out), err
}

func enabledServices() []string {
	out, err := runOut("networksetup", "-listallnetworkservices")
	if err != nil {
		return nil
	}
	lines := strings.Split(out, "\n")
	var svcs []string
	for i, l := range lines {
		if i == 0 { // 第一行是说明文字
			continue
		}
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "*") { // * 开头是已禁用的服务
			continue
		}
		svcs = append(svcs, l)
	}
	return svcs
}

func getDNSServers(svc string) []string {
	out, err := runOut("networksetup", "-getdnsservers", svc)
	if err != nil {
		return nil
	}
	var ips []string
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if net.ParseIP(l) != nil {
			ips = append(ips, l)
		}
	}
	return ips
}

func setDNSServers(svc string, servers ...string) error {
	args := append([]string{"-setdnsservers", svc}, servers...)
	_, err := runOut("networksetup", args...)
	return err
}

func parsePins(s string) ([]string, error) {
	var pins []string
	seen := map[string]bool{}
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '，' || r == ';'
	})
	for _, p := range fields {
		if net.ParseIP(p) == nil {
			return nil, fmt.Errorf("无效的 DNS 地址: %q", p)
		}
		if !seen[p] {
			seen[p] = true
			pins = append(pins, p)
		}
	}
	if len(pins) == 0 {
		return nil, fmt.Errorf("必须至少指定一个 DNS 地址")
	}
	return pins, nil
}

// readPinsFile 读取用户维护的固定列表文件（支持 # 注释）。文件不存在或格式错误返回 error。
func readPinsFile(path string) ([]string, error) {
	if path == "" {
		return nil, os.ErrNotExist
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, line := range strings.Split(string(b), "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		lines = append(lines, line)
	}
	return parsePins(strings.Join(lines, "\n"))
}

func equalPins(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func isPinned(ips, want []string) bool {
	return equalPins(ips, want)
}

// ---------- 守护 ----------

// readIntervalFile 读取检查间隔（秒，1..300）；缺失或无效返回 defaultInterval。
func readIntervalFile(path string) int {
	if path == "" {
		return defaultInterval
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return defaultInterval
	}
	line := strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
	if i := strings.Index(line, "#"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	n, err := strconv.Atoi(line)
	if err != nil || n < 1 || n > maxInterval {
		return defaultInterval
	}
	return n
}

func runWatchdog(ctx context.Context, cfgPath string, intervalPath string, fallback []string) {
	want := fallback
	intervalSec := readIntervalFile(intervalPath)
	if p, err := readPinsFile(cfgPath); err == nil {
		want = p
	}
	wantText := strings.Join(want, ",")
	lastObs := map[string]string{}
	var lastLog time.Time

	// 每轮重读配置文件（用户/App 修改后约 1 秒内生效）；格式错误时保留上一份可用列表。
	reload := func() bool {
		p, err := readPinsFile(cfgPath)
		if err != nil {
			if !os.IsNotExist(err) {
				logfRate("cfg-err|"+err.Error(), "固定列表文件无效，继续使用 %s：%v", wantText, err)
			}
			return false
		}
		if !equalPins(p, want) {
			want = p
			wantText = strings.Join(want, ",")
			logf("固定列表更新为: %s", wantText)
			return true
		}
		return false
	}

	describe := func(ips []string) string {
		if len(ips) == 0 {
			return "(空/自动)"
		}
		return strings.Join(ips, ",")
	}

	for _, svc := range enabledServices() {
		cur := describe(getDNSServers(svc))
		logf("watchdog 初始: %s DNS=%s", svc, cur)
		lastObs[svc] = cur
	}

	for ctx.Err() == nil {
		reload()
		if n := readIntervalFile(intervalPath); n != intervalSec {
			intervalSec = n
			logf("检查间隔更新为 %d 秒", intervalSec)
		}
		for _, svc := range enabledServices() {
			ips := getDNSServers(svc)
			if isPinned(ips, want) {
				lastObs[svc] = wantText
				continue
			}
			if ctx.Err() != nil {
				return
			}
			was := describe(ips)
			if err := setDNSServers(svc, want...); err != nil {
				logf("watchdog 设置失败: %s -> %s err=%v", svc, wantText, err)
				continue
			}
			changed := lastObs[svc] != wantText
			lastObs[svc] = wantText
			if changed && time.Since(lastLog) > 10*time.Second {
				lastLog = time.Now()
				logf("watchdog 改回: %s DNS %s -> %s", svc, was, wantText)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(intervalSec) * time.Second):
		}
	}
}

func main() {
	pin := flag.String("pin", defaultPin, "默认固定的 DNS 列表（逗号分隔；配置文件存在时以配置文件为准）")
	cfgPath := flag.String("config", "", "固定列表配置文件路径（~/.config/aone-dns-split/pin.conf）")
	intervalPath := flag.String("interval-config", "", "检查间隔配置文件路径（秒，1..300；默认 1）")
	logFile := flag.String("log", defaultLogPath, "日志文件路径（空=不写）")
	flag.Parse()

	logPath = *logFile
	want, err := parsePins(*pin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "参数错误: %v\n", err)
		os.Exit(1)
	}
	logf("启动 pin=%s config=%s interval=%ds", strings.Join(want, ","), *cfgPath, readIntervalFile(*intervalPath))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go runWatchdog(ctx, *cfgPath, *intervalPath, want)
	<-ctx.Done()
	logf("收到停止信号，退出")
}
