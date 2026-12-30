# aone-dns-split

本机同时跑 aTrust + aOne，aOne 连接时会把系统 DNS 改成它自己的 `127.0.0.1:53`，
且外网解析结果不好用。本工具把系统 DNS 固定为一个可配置的列表（默认
`223.5.5.5, 119.29.29.29, 114.114.114.114, 8.8.8.8`）：

- 守护进程每 1s 检查所有已启用的网络服务，DNS 不是配置列表就用 `networksetup -setdnsservers` 改回
- 固定列表保存在 `~/.config/aone-dns-split/pin.conf`（归你所有，可在 App「概览」里直接修改保存，
  也可手改文件，逗号/空格分隔，支持 `#` 注释；约 1 秒内生效，改坏了保留上一份可用列表）
- aOne 以「当前系统 DNS」作为上游（其日志 `resolverGet upstream dns: [...]`），所以上游自动变成固定列表
- 日志 `/var/log/aone-dns-split.log`：只记启动与改回事件，超过 5MB 自动截断

> 历史教训：早先版本在 `127.0.0.2:53` 自建转发器并让 aOne 回退给它，结果 aOne 的
> `resolverGet upstream dns: [127.0.0.2]` 与转发器互相指向上游形成死循环，导致接管即断网。
> 现在不再运行任何本地 DNS 代理，只做系统 DNS 固定。

## 使用

### 可视化界面（Viva 原生桌面 App，装在 `/Applications/AOne DNS Split.app`）

- **概览**：守护进程、系统 resolver、各网络服务 DNS 实时状态（2 秒刷新），「启动服务」「停止服务」（弹系统密码框提权），以及「固定 DNS 列表」编辑框 + 保存
- 关闭 GUI 不影响守护进程；开机自启由 LaunchDaemon 负责（`RunAtLoad` + `KeepAlive`），点过「停止服务」后才会禁用
- **菜单栏图标**：App 常驻菜单栏显示盾牌图标，左键点击打开主窗口；右键菜单显示当前状态与固定列表，并可「启动服务 / 停止服务 / 打开 / 退出」；点窗口红叉只是隐藏到菜单栏，不退出
- **隐藏省电**：窗口隐藏到菜单栏时只每 5 秒做一次轻量状态探测（launchctl），完整状态与日志刷新只在窗口可见时进行（2 秒）
- **登录自启**：守护进程运行时自动注册登录项（`--hidden` 只留在菜单栏），停止服务后自动移除（`~/Library/LaunchAgents/com.pangtao.aonednssplit.plist`）；仅当 App 位于 `/Applications` 下才注册
- **检查间隔**：守护进程检查 DNS 的间隔可在 App「检查间隔」卡片里改（1-300 秒，默认 1），存 `~/.config/aone-dns-split/interval.conf`，约 1 秒内生效
- **日志**：实时查看 `/var/log/aone-dns-split.log`，支持自动跟随

重编 GUI：`./build-gui.sh`；重新打包：`./package-gui.sh`（用本机固定证书 `Ignite Local Sign` 签名，同 bundle id 下 designated requirement 固定，首次「允许访问文稿目录」后，重建/重装 App 不会再重复询问；参考 PangVivaSuite 的打包方式）。macOS 上 Viva 依赖 cgo，不能设 `CGO_ENABLED=0`。

### 脚本方式

- `启动.command` / `停止.command`：终端版启停（会弹密码框）
- 停止：禁用开机自启，等 LaunchDaemon 退出，只把恰好等于固定列表的那组 DNS 清掉（保留其他 DNS 配置）
- 完全卸载：`sudo ./uninstall.sh`

## 文件

| 文件 | 说明 |
|---|---|
| `main.go` | DNS 固定守护（LaunchDaemon 运行） |
| `gui/` | Viva 可视化界面工程（独立 Go 模块） |
| `dist/AOne DNS Split.app` | 打包好的可视化 App |
| `install.sh` / `stop.sh` / `uninstall.sh` | 安装 / 停止 / 卸载（需 root） |
| `启动.command` / `停止.command` | 终端版启停 |
| `build.sh` / `build-gui.sh` / `package-gui.sh` | 构建守护二进制 / 构建界面 / 固定签名打包 App |
| `test-stop.sh` | 停止脚本回归测试（假命令，不改本机网络） |

## 注意

- Clash Verge 保持系统代理模式（非 TUN）时互不干扰；开 TUN 模式后 fake-ip 会接管 DNS，需另行适配。
- 仅处理 IPv4 DNS。
- 若你手工把某服务 DNS 设成恰好 `114.114.114.114 + 8.8.8.8`，停止时也会被恢复为自动获取。
