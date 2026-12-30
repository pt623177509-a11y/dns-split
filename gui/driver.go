package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	projectDir      = "/Users/pangtao/Documents/pangtao/project/dns-split"
	jobLabel        = "com.pangtao.dns-split"
	logFile         = "/var/log/aone-dns-split.log"
	defaultPinText  = "223.5.5.5, 119.29.29.29, 114.114.114.114, 8.8.8.8"
	keepLog         = 600 // 界面保留的日志行数
	defaultInterval = 1   // 秒
	maxInterval     = 300
)

func configPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "/Users/pangtao/.config/aone-dns-split/pin.conf"
	}
	return filepath.Join(home, ".config", "aone-dns-split", "pin.conf")
}

func intervalPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "/Users/pangtao/.config/aone-dns-split/interval.conf"
	}
	return filepath.Join(home, ".config", "aone-dns-split", "interval.conf")
}

func parseInterval(text string) (int, error) {
	s := strings.TrimSpace(text)
	if i := strings.Index(s, "#"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > maxInterval {
		return 0, fmt.Errorf("检查间隔需为 1-%d 的整数秒", maxInterval)
	}
	return n, nil
}

func loadInterval() int {
	if b, err := os.ReadFile(intervalPath()); err == nil {
		if n, err := parseInterval(string(b)); err == nil {
			return n
		}
	}
	return defaultInterval
}

func saveInterval(text string) (int, error) {
	n, err := parseInterval(text)
	if err != nil {
		return 0, err
	}
	path := intervalPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	if err := os.WriteFile(path, []byte(fmt.Sprintf("%d\n", n)), 0o644); err != nil {
		return 0, err
	}
	return n, nil
}

func parsePinText(s string) ([]string, error) {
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
		return nil, fmt.Errorf("至少填一个 DNS 地址")
	}
	return pins, nil
}

// loadPinConfig 读取用户的固定列表；文件不存在或无效时回退到默认列表。
func loadPinConfig() ([]string, string) {
	if b, err := os.ReadFile(configPath()); err == nil {
		var lines []string
		for _, line := range strings.Split(string(b), "\n") {
			if i := strings.Index(line, "#"); i >= 0 {
				line = line[:i]
			}
			lines = append(lines, line)
		}
		if pins, err := parsePinText(strings.Join(lines, "\n")); err == nil {
			return pins, strings.Join(pins, ", ")
		}
	}
	pins, _ := parsePinText(defaultPinText)
	return pins, strings.Join(pins, ", ")
}

func savePinConfig(text string) (string, error) {
	pins, err := parsePinText(text)
	if err != nil {
		return "", err
	}
	path := configPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	line := strings.Join(pins, ", ")
	if err := os.WriteFile(path, []byte(line+"\n"), 0o644); err != nil {
		return "", err
	}
	return line, nil
}

type serviceDNS struct {
	Name string
	DNS  string
}

type snapshot struct {
	DaemonRunning bool
	DaemonPID     string
	Resolver      string
	Services      []serviceDNS
	LogSize       int64
	PinList       []string
	PinText       string
	Interval      int
	Collected     time.Time
}

func containsPin(pins []string, s string) bool {
	for _, p := range pins {
		if p == s {
			return true
		}
	}
	return false
}

func run(cmd string, args ...string) (string, error) {
	return runWithTimeout(4*time.Second, cmd, args...)
}

func runWithTimeout(timeout time.Duration, cmd string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, cmd, args...)
	out, err := c.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return string(out), fmt.Errorf("%s: 超时", cmd)
	}
	return string(out), err
}

// probeDaemon 只检查守护进程状态（轻量：一次 launchctl print）
func probeDaemon() (running bool, pid string) {
	if out, err := run("launchctl", "print", "system/"+jobLabel); err == nil {
		for _, line := range strings.Split(out, "\n") {
			l := strings.TrimSpace(line)
			if strings.HasPrefix(l, "state =") {
				running = strings.Contains(l, "running")
			}
			if strings.HasPrefix(l, "pid =") {
				pid = strings.TrimSpace(strings.TrimPrefix(l, "pid ="))
				running = true
			}
		}
		if pid == "" && strings.Contains(out, "state = running") {
			running = true
		}
	}
	return running, pid
}

func collectSnapshot() snapshot {
	s := snapshot{Collected: time.Now()}
	s.PinList, s.PinText = loadPinConfig()
	s.Interval = loadInterval()
	s.DaemonRunning, s.DaemonPID = probeDaemon()

	// 系统 resolver #1
	if out, err := run("scutil", "--dns"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			l := strings.TrimSpace(line)
			if strings.HasPrefix(l, "nameserver[0]") {
				if i := strings.Index(l, ":"); i >= 0 {
					s.Resolver = strings.TrimSpace(l[i+1:])
				}
				break
			}
		}
	}

	// 所有已启用网络服务的 DNS
	if out, err := run("networksetup", "-listallnetworkservices"); err == nil {
		lines := strings.Split(out, "\n")
		for i, l := range lines {
			if i == 0 {
				continue
			}
			svc := strings.TrimSpace(l)
			if svc == "" || strings.HasPrefix(svc, "*") {
				continue
			}
			dns := "(自动/空)"
			if o, err := run("networksetup", "-getdnsservers", svc); err == nil {
				var ips []string
				for _, dl := range strings.Split(o, "\n") {
					dl = strings.TrimSpace(dl)
					if net.ParseIP(dl) != nil {
						ips = append(ips, dl)
					}
				}
				if len(ips) > 0 {
					dns = strings.Join(ips, ", ")
				}
			}
			s.Services = append(s.Services, serviceDNS{Name: svc, DNS: dns})
		}
	}

	if st, err := os.Stat(logFile); err == nil {
		s.LogSize = st.Size()
	}
	return s
}

// ---------- 日志增量读取 ----------

type logTailer struct {
	offset int64
	buf    string
	lines  []string
}

func (t *logTailer) read() []string {
	st, err := os.Stat(logFile)
	if err != nil {
		return nil
	}
	if st.Size() < t.offset { // 日志被截断
		t.offset = 0
		t.buf = ""
	}
	if st.Size() == t.offset {
		return nil
	}
	f, err := os.Open(logFile)
	if err != nil {
		return nil
	}
	defer f.Close()
	if _, err := f.Seek(t.offset, io.SeekStart); err != nil {
		return nil
	}
	data, err := io.ReadAll(f)
	if err != nil || len(data) == 0 {
		return nil
	}
	t.buf += string(data)
	t.offset += int64(len(data))
	var got []string
	for {
		idx := strings.IndexByte(t.buf, '\n')
		if idx < 0 {
			break
		}
		line := strings.TrimRight(t.buf[:idx], "\r")
		t.buf = t.buf[idx+1:]
		got = append(got, line)
		t.lines = append(t.lines, line)
	}
	if len(t.lines) > 5000 {
		t.lines = t.lines[len(t.lines)-5000:]
	}
	return got
}

func (t *logTailer) recent() []string {
	if len(t.lines) > keepLog {
		return t.lines[len(t.lines)-keepLog:]
	}
	return t.lines
}

// ---------- 启动 / 停止（复用项目里的 shell 脚本）----------

func appleQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

func runAsAdmin(shellCmd string) (string, error) {
	script := "do shell script " + appleQuote(shellCmd) + " with administrator privileges"
	// 状态查询有短超时，交互授权和 launchctl 操作需要单独的时限。
	return runWithTimeout(5*time.Minute, "/usr/bin/osascript", "-e", script)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Chmod(mode)
}

func stage(script string, withBinary bool) (string, error) {
	// 使用独占的 0700 目录，避免两个窗口或其他本机用户替换待提权文件。
	dir, err := os.MkdirTemp("/private/tmp", "aone-dns-split-")
	if err != nil {
		return "", err
	}
	ready := false
	defer func() {
		if !ready {
			_ = os.RemoveAll(dir)
		}
	}()
	if err := copyFile(filepath.Join(projectDir, script), filepath.Join(dir, script), 0o700); err != nil {
		return "", err
	}
	if withBinary {
		if err := copyFile(filepath.Join(projectDir, "stop.sh"), filepath.Join(dir, "stop.sh"), 0o700); err != nil {
			return "", err
		}
		if err := os.Mkdir(filepath.Join(dir, "bin"), 0o700); err != nil {
			return "", err
		}
		if err := copyFile(filepath.Join(projectDir, "bin", "aone-dns-split"), filepath.Join(dir, "bin", "aone-dns-split"), 0o700); err != nil {
			return "", err
		}
	}
	ready = true
	return dir, nil
}

func startService() (string, error) {
	dir, err := stage("install.sh", true)
	if err != nil {
		return "", fmt.Errorf("暂存失败: %w", err)
	}
	defer os.RemoveAll(dir)
	cmd := fmt.Sprintf("PROJECT_DIR='%s' '%s/install.sh'", projectDir, dir)
	out, err := runAsAdmin(cmd)
	if err != nil {
		if isCanceled(out, err) {
			return out, errCanceled
		}
		return out, err
	}
	return out, nil
}

func stopService() (string, error) {
	dir, err := stage("stop.sh", false)
	if err != nil {
		return "", fmt.Errorf("暂存失败: %w", err)
	}
	defer os.RemoveAll(dir)
	out, err := runAsAdmin(fmt.Sprintf("CONFIG='%s' '%s/stop.sh'", configPath(), dir))
	if err != nil {
		if isCanceled(out, err) {
			return out, errCanceled
		}
		return out, err
	}
	return out, nil
}

var errCanceled = fmt.Errorf("已取消（未输入管理员密码）")

func isCanceled(out string, err error) bool {
	s := out + " " + err.Error()
	return strings.Contains(s, "User canceled") || strings.Contains(s, "(-128)") || strings.Contains(s, "已取消")
}
