package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

const (
	tabOverview = "概览"
	tabLog      = "日志"
)

var tabs = []string{tabOverview, tabLog}

type model struct {
	tab      string
	delivery *app.Delivery
	toast    ui.Toaster

	snap   snapshot
	snapAt time.Time

	busy string // "" | "start" | "stop"

	// 固定 DNS 列表编辑
	pinEdit   string
	pinLoaded bool
	pinMsg    string
	pinMsgErr bool

	// 检查间隔编辑
	intervalEdit   string
	intervalLoaded bool
	intervalMsg    string
	intervalMsgErr bool

	logLines  []string
	logFollow bool

	refreshSig chan struct{}

	// 窗口是否可见（隐藏到菜单栏时只做轻量轮询）
	visible atomic.Bool
	tray    *app.StatusItem
}

func (m *model) pinDisplay() string {
	if m.snap.PinText != "" {
		return m.snap.PinText
	}
	return defaultPinText
}

func (m *model) savePinAction() {
	line, err := savePinConfig(m.pinEdit)
	if err != nil {
		m.pinMsg = "保存失败：" + err.Error()
		m.pinMsgErr = true
		m.toast.Show("保存失败", err.Error(), ui.ToastError)
		return
	}
	m.pinMsg = "已保存：" + line + "（守护进程约 1 秒内生效）"
	m.pinMsgErr = false
	m.pinEdit = line
	m.toast.Show("已保存", "守护进程约 1 秒内应用新列表", ui.ToastSuccess)
	m.wake()
	time.Sleep(1200 * time.Millisecond)
	m.wake()
}

func (m *model) saveIntervalAction() {
	n, err := saveInterval(m.intervalEdit)
	if err != nil {
		m.intervalMsg = "保存失败：" + err.Error()
		m.intervalMsgErr = true
		m.toast.Show("保存失败", err.Error(), ui.ToastError)
		return
	}
	m.intervalMsg = fmt.Sprintf("已保存：每 %d 秒检查一次（守护进程约 1 秒内生效）", n)
	m.intervalMsgErr = false
	m.intervalEdit = strconv.Itoa(n)
	m.toast.Show("已保存", fmt.Sprintf("检查间隔：%d 秒", n), ui.ToastSuccess)
	m.wake()
	time.Sleep(1200 * time.Millisecond)
	m.wake()
}

func (m *model) updateTrayTooltip() {
	if m.tray == nil {
		return
	}
	status := "未运行"
	if m.snap.DaemonRunning {
		status = "运行中"
	}
	m.tray.SetTooltip("AOne DNS Split · " + status)
}

func newModel() *model {
	m := &model{
		tab:        tabOverview,
		delivery:   &app.Delivery{},
		logFollow:  true,
		refreshSig: make(chan struct{}, 1),
	}
	m.visible.Store(true)
	return m
}

func (m *model) wake() {
	select {
	case m.refreshSig <- struct{}{}:
	default:
	}
}

// ---------- 后台刷新 ----------

func (m *model) background() {
	tl := &logTailer{}
	first := true
	refresh := func() {
		snap := collectSnapshot()
		syncAutostart(snap.DaemonRunning)
		tl.read()
		recent := append([]string(nil), tl.recent()...)
		now := time.Now()
		for !m.delivery.Post(func() {
			m.snap = snap
			m.snapAt = now
			if !m.pinLoaded {
				m.pinEdit = snap.PinText
				m.pinLoaded = true
			}
			if !m.intervalLoaded {
				m.intervalEdit = strconv.Itoa(snap.Interval)
				m.intervalLoaded = true
			}
			if first || len(recent) > 0 {
				m.logLines = recent
			}
			m.updateTrayTooltip()
		}) {
			time.Sleep(150 * time.Millisecond) // 窗口尚未就绪或已关闭
		}
		first = false
	}

	lightRefresh := func() {
		running, pid := probeDaemon()
		syncAutostart(running)
		for !m.delivery.Post(func() {
			m.snap.DaemonRunning = running
			m.snap.DaemonPID = pid
			m.updateTrayTooltip()
		}) {
			time.Sleep(150 * time.Millisecond)
		}
	}

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		// 窗口可见：完整刷新（2 秒）；隐藏到菜单栏：只做一次 launchctl 轻量探测（5 秒）
		if m.visible.Load() {
			refresh()
			select {
			case <-ticker.C:
			case <-m.refreshSig:
			}
		} else {
			lightRefresh()
			select {
			case <-time.After(5 * time.Second):
			case <-m.refreshSig:
			}
		}
	}
}

// ---------- 操作 ----------

func (m *model) startAction(kind string) {
	if m.busy != "" {
		return
	}
	m.busy = kind
	go func() {
		var (
			out string
			err error
		)
		if kind == "start" {
			out, err = startService()
		} else {
			out, err = stopService()
		}
		if ok := m.delivery.Post(func() {
			m.busy = ""
			switch {
			case errors.Is(err, errCanceled):
				m.toast.Show("已取消", "未获得管理员密码授权", ui.ToastWarning)
			case err != nil:
				msg := strings.TrimSpace(strings.Join([]string{out, err.Error()}, " "))
				msg = strings.ReplaceAll(msg, "\n", " ")
				if r := []rune(msg); len(r) > 200 {
					msg = string(r[len(r)-200:])
				}
				title := "停止失败"
				if kind == "start" {
					title = "启动失败"
				}
				m.toast.Show(title, msg, ui.ToastError)
			case kind == "start":
				m.toast.Show("已启动", "系统 DNS 已按固定列表设置", ui.ToastSuccess)
			default:
				m.toast.Show("已停止", "已恢复本工具改过的 DNS", ui.ToastSuccess)
			}
		}); !ok {
			log.Print("窗口正在关闭，操作结果被丢弃")
		}
		m.wake()
		time.Sleep(800 * time.Millisecond)
		m.wake()
	}()
}

// ---------- 页面 ----------

func (m *model) page() {
	ui.Column().Fill().Pad(16).Gap(10).Children(func() {
		ui.Row().Gap(10).Items(ui.Center).Children(func() {
			ui.Text("AOne DNS Split").FontSize(20).Bold()
			ui.Text("把系统 DNS 固定为下方列表（aOne 会以此为上游解析外网，内网仍走 aOne）").Muted().FontSize(12)
			ui.Spacer()
			if ui.Button("刷新状态").Outline().Small().Clicked() {
				m.wake()
			}
		})

		if ui.Tabs(&m.tab, tabs, nil).Line().Changed() {
			m.wake()
		}

		switch m.tab {
		case tabLog:
			m.logPage()
		default:
			m.overviewPage()
		}
	})
	ui.Toasts(&m.toast)
}

func (m *model) kv(key, val string, col gfx.Color) {
	ui.Row().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(key).Width(170).Muted()
		ui.Text(val).Color(col)
	})
}

func (m *model) kvRow(rowKey int, key, val string, col gfx.Color) {
	ui.KeyInt(rowKey)
	ui.Row().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(key).Width(170).Muted()
		ui.Text(val).Color(col)
	})
}

func (m *model) overviewPage() {
	theme := ui.PageTheme()
	okColor := theme.Success
	warnColor := theme.Warning
	badColor := theme.Danger

	ui.Scroll().Grow(1).Children(func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			ui.Row().Gap(10).Items(ui.Center).Children(func() {
				if ui.Button("启动服务").Primary().Loading(m.busy == "start").Disabled(m.busy != "").Clicked() {
					m.startAction("start")
				}
				if ui.Button("停止服务").DangerOutline().Loading(m.busy == "stop").Disabled(m.busy != "").Clicked() {
					m.startAction("stop")
				}
				if m.busy != "" {
					ui.Text("处理中…（如弹出密码框，请输入管理员密码）").Muted()
				}
				ui.Spacer()
				if m.snap.Collected.IsZero() {
					ui.Text("尚未刷新").Muted()
				} else {
					ui.Text("最后刷新 " + m.snap.Collected.Format("15:04:05")).Muted()
				}
			})

			ui.Column().FillWidth().Pad(14).Gap(8).Radius(10).Border(1, theme.Border).Background(theme.Card).Children(func() {
				ui.Text("运行状态").Bold()
				if m.snap.DaemonRunning {
					pid := m.snap.DaemonPID
					if pid != "" {
						pid = " (PID " + pid + ")"
					}
					if containsPin(m.snap.PinList, m.snap.Resolver) {
						m.kv("守护进程", "运行中"+pid, okColor)
					} else {
						m.kv("守护进程", "运行中，但系统 DNS 尚未按列表固定"+pid, warnColor)
					}
				} else {
					m.kv("守护进程", "未运行", badColor)
				}
				if containsPin(m.snap.PinList, m.snap.Resolver) {
					m.kv("系统 DNS (resolver #1)", m.snap.Resolver, okColor)
				} else if m.snap.Resolver == "" {
					m.kv("系统 DNS (resolver #1)", "(未获取)", warnColor)
				} else {
					m.kv("系统 DNS (resolver #1)", m.snap.Resolver+"（期望在固定列表中）", warnColor)
				}
				m.kv("日志大小", fmt.Sprintf("%.1f KB", float64(m.snap.LogSize)/1024), theme.Foreground)
			})

			ui.Column().FillWidth().Pad(14).Gap(8).Radius(10).Border(1, theme.Border).Background(theme.Card).Children(func() {
				ui.Text("固定 DNS 列表").Bold()
				ui.Row().Gap(8).Items(ui.Center).Children(func() {
					ui.TextField(&m.pinEdit, "固定 DNS 列表", "多个用逗号分隔，如 223.5.5.5, 8.8.8.8").Grow(1)
					if ui.Button("保存列表").Primary().Clicked() {
						m.savePinAction()
					}
				})
				if m.pinMsg != "" {
					col := theme.MutedForeground
					if m.pinMsgErr {
						col = theme.Danger
					}
					ui.Text(m.pinMsg).Color(col).FontSize(12)
				} else {
					ui.Text("修改并保存后约 1 秒内生效，无需点启动；按顺序依次使用。任意输入框回车不会保存，请点「保存列表」。").Muted().FontSize(12)
				}
				ui.Text("配置文件：" + configPath()).Muted().FontSize(12)
			})

			ui.Column().FillWidth().Pad(14).Gap(8).Radius(10).Border(1, theme.Border).Background(theme.Card).Children(func() {
				ui.Text("检查间隔").Bold()
				ui.Row().Gap(8).Items(ui.Center).Children(func() {
					ui.Text("每").Muted()
					ui.TextField(&m.intervalEdit, "检查间隔（秒）", "1-300").Width(90)
					ui.Text("秒检查一次 DNS（1-300）").Muted()
					ui.Spacer()
					if ui.Button("保存间隔").Primary().Small().Clicked() {
						m.saveIntervalAction()
					}
				})
				if m.intervalMsg != "" {
					col := theme.MutedForeground
					if m.intervalMsgErr {
						col = theme.Danger
					}
					ui.Text(m.intervalMsg).Color(col).FontSize(12)
				} else {
					ui.Text("默认 1 秒；保存后约 1 秒内生效，间隔越大越省电、aOne 改回 DNS 后恢复越慢。").Muted().FontSize(12)
				}
				ui.Text("配置文件：" + intervalPath()).Muted().FontSize(12)
			})

			ui.Column().FillWidth().Pad(14).Gap(8).Radius(10).Border(1, theme.Border).Background(theme.Card).Children(func() {
				ui.Text("网络服务 DNS").Bold()
				if len(m.snap.Services) == 0 {
					ui.Text("未获取到网络服务").Muted()
				}
				want := strings.Join(m.snap.PinList, ", ")
				for i, svc := range m.snap.Services {
					col := warnColor
					if svc.DNS == want {
						col = okColor
					}
					m.kvRow(i, svc.Name, svc.DNS, col)
				}
			})

			ui.Paragraph("启动：安装/加载守护进程并开机自启，把已启用网络服务的 DNS 固定为上面的列表；停止：禁用开机自启，只清除本工具写入的那组 DNS。可在「日志」页查看改回记录。", 3).Muted().FontSize(12)
			ui.Text("日志文件：" + logFile).Muted().FontSize(12)
		})
	})
}

func (m *model) logPage() {
	theme := ui.PageTheme()
	ui.Column().Grow(1).Gap(8).Children(func() {
		ui.Row().Gap(10).Items(ui.Center).Children(func() {
			ui.Text("日志：" + logFile).Muted().FontSize(12)
			ui.Text("（只记启动与改回事件，>5MB 截断）").Muted().FontSize(12)
			ui.Spacer()
			ui.Switch(&m.logFollow, "自动跟随").Small()
			if ui.Button("刷新日志").Outline().Small().Clicked() {
				m.wake()
			}
		})
		ui.Scroll().Grow(1).FillWidth().Follow(m.logFollow).Pad(8).Radius(8).Border(1, theme.Border).Background(theme.Card).Children(func() {
			if len(m.logLines) == 0 {
				ui.Text("暂无日志").Muted()
			}
			for _, line := range m.logLines {
				ui.Text(line).Mono().FontSize(12).Color(theme.Foreground)
			}
		})
	})
}

// ---------- 登录自启（--hidden 只留在菜单栏） ----------

const autostartID = "com.pangtao.aonednssplit"

func syncAutostart(daemonRunning bool) {
	enabled, err := app.AutostartEnabled(autostartID)
	if err != nil {
		return
	}
	exe, err := os.Executable()
	inApplications := err == nil && strings.HasPrefix(exe, "/Applications/")
	if daemonRunning && !enabled && inApplications {
		_ = app.SetAutostart(app.Autostart{ID: autostartID, Name: "AOne DNS Split", Args: []string{"--hidden"}}, true)
	} else if !daemonRunning && enabled {
		_ = app.SetAutostart(app.Autostart{ID: autostartID}, false)
	}
}

// ---------- 菜单栏图标（模板图标：只提供盾牌轮廓的 alpha，由系统着色） ----------

func pointInPoly(px, py float64, poly [][2]float64) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		xi, yi := poly[i][0], poly[i][1]
		xj, yj := poly[j][0], poly[j][1]
		if (yi > py) != (yj > py) && px < (xj-xi)*(py-yi)/(yj-yi)+xi {
			in = !in
		}
	}
	return in
}

func trayStatusIcon() app.StatusIcon {
	const n = 32
	outer := [][2]float64{{16, 2.5}, {25.8, 6.2}, {25.8, 13.5}, {25.3, 18.2}, {22.6, 22.8}, {18.6, 26.2}, {16, 28.2}, {13.4, 26.2}, {9.4, 22.8}, {6.7, 18.2}, {6.2, 13.5}, {6.2, 6.2}}
	inner := make([][2]float64, len(outer))
	for i, p := range outer {
		inner[i] = [2]float64{16 + (p[0]-16)*0.64, 14.2 + (p[1]-14.2)*0.64}
	}
	rgba := make([]byte, n*n*4)
	const ss = 4
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			cov := 0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					px := float64(x) + (float64(sx)+0.5)/ss
					py := float64(y) + (float64(sy)+0.5)/ss
					if pointInPoly(px, py, outer) && !pointInPoly(px, py, inner) {
						cov++
					}
				}
			}
			a := byte(cov * 255 / (ss * ss))
			i := (y*n + x) * 4
			rgba[i], rgba[i+1], rgba[i+2], rgba[i+3] = 255, 255, 255, a
		}
	}
	return app.StatusIcon{Size: n, RGBA: rgba, Template: true}
}

func runApp(application *app.Application, hidden bool) error {
	m := newModel()
	m.delivery = application.Delivery()
	if hidden {
		m.visible.Store(false)
	}

	var win *app.Window
	w, err := desktop.OpenWindow(application, app.Config{
		Title:     "AOne DNS Split",
		Width:     1020,
		Height:    720,
		MinWidth:  760,
		MinHeight: 520,
		// 红叉关闭 = 隐藏到菜单栏，App 继续驻留
		OnCloseRequest: func(allow func()) {
			m.visible.Store(false)
			win.Hide()
		},
		// 窗口重新显示（点菜单栏图标）→ 恢复完整轮询
		OnShow: func() {
			m.visible.Store(true)
			m.wake()
		},
	}, ui.PageConfig{View: m.page})
	if err != nil {
		return err
	}
	win = w

	tray, err := application.AddStatusItem(app.StatusItemConfig{
		Tooltip: "AOne DNS Split",
		Icon:    trayStatusIcon(),
		OnClick: func(app.StatusClick) {
			w.Show()
		},
		Menu: func() []app.MenuItem {
			state := "状态：未运行"
			if m.snap.DaemonRunning {
				state = "状态：运行中"
				if m.snap.DaemonPID != "" {
					state += " (PID " + m.snap.DaemonPID + ")"
				}
			}
			busy := m.busy != ""
			return []app.MenuItem{
				{Title: state, Disabled: true},
				{Title: "固定 DNS：" + m.pinDisplay(), Disabled: true},
				{Separator: true},
				{Title: "启动服务", Disabled: busy || m.snap.DaemonRunning, OnSelect: func() { m.startAction("start") }},
				{Title: "停止服务", Disabled: busy || !m.snap.DaemonRunning, OnSelect: func() { m.startAction("stop") }},
				{Separator: true},
				{Title: "打开 AOne DNS Split", OnSelect: func() { w.Show() }},
				{Title: "退出", OnSelect: application.Quit},
			}
		},
	})
	if err != nil {
		log.Printf("状态栏图标不可用：%v", err)
	} else {
		m.tray = tray
	}

	hideDockIcon() // 只在菜单栏出现，不占 Dock
	if hidden {
		w.Hide()
	}
	go m.background()
	return nil
}

func main() {
	// Viva needs the main goroutine on the process main thread for AppKit.
	runtime.LockOSThread()

	hidden := false
	for _, a := range os.Args[1:] {
		if a == "--hidden" {
			hidden = true
		}
	}
	if err := app.RunApplication(func(application *app.Application) error {
		return runApp(application, hidden)
	}); err != nil {
		log.Fatal(err)
	}
}
