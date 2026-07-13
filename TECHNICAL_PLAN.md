# w-liveserver 技术方案

## 1. 背景与目标

`w-liveserver` 是一个使用 Go 实现的命令行静态资源服务工具。编译后的可执行文件放入系统环境变量后，可以在任意目录执行命令，并将当前目录或指定目录作为静态资源根目录启动本地 HTTP 服务。

目标体验类似 Node.js 生态中的 `live-server`，但具备 Go 工具的优势：

- 单文件分发，无 Node.js 运行时依赖
- 启动速度快
- 跨平台编译方便
- 适合作为本地开发、静态页面预览、构建产物检查工具

## 2. 核心功能

第一阶段优先实现稳定可用的静态服务能力。

### 2.1 MVP 功能

- 在任意目录执行 `w-liveserver`
- 默认以当前工作目录作为静态资源根目录
- 支持指定静态资源目录
- 支持指定服务端口
- 默认端口被占用时自动寻找可用端口
- 支持指定监听地址
- 支持启动后自动打开浏览器
- 支持 SPA fallback
- 输出清晰的服务地址和根目录信息

### 2.2 后续增强功能

- 支持 CORS
- 支持禁止目录浏览
- 支持 live reload
- 支持文件监听忽略规则
- 支持配置文件
- 支持更细致的日志输出

## 3. 命令设计

### 3.1 基础用法

```bash
w-liveserver
```

等价于：

```bash
w-liveserver --root . --host 127.0.0.1 --port 3000
```

### 3.2 指定端口

```bash
w-liveserver --port 8080
```

### 3.3 指定静态资源目录

```bash
w-liveserver --root ./dist
```

### 3.4 允许局域网访问

```bash
w-liveserver --host 0.0.0.0
```

### 3.5 启动后打开浏览器

```bash
w-liveserver --open
```

### 3.6 SPA 模式

```bash
w-liveserver --spa
```

### 3.7 文件监听和自动刷新

```bash
w-liveserver --watch
```

## 4. CLI 参数设计

建议第一版支持以下参数：

```text
Options:
  -r, --root <path>       静态资源目录，默认当前目录
  -p, --port <port>       服务端口，默认 3000
  -H, --host <host>       监听地址，默认 127.0.0.1
  -o, --open              启动后自动打开浏览器
  --spa                   开启 SPA fallback，404 时返回 index.html
  --watch                 开启文件监听和 live reload
  --version               查看版本
  -h, --help              查看帮助
```

后续版本可扩展：

```text
  --cors                  开启 CORS
  --no-dir-list           禁止目录浏览
  --ignore <patterns>     文件监听忽略规则
```

## 5. 技术选型

第一版尽量使用 Go 标准库，降低依赖和分发复杂度。

| 能力 | 推荐实现 |
| --- | --- |
| CLI 参数解析 | 标准库 `flag` |
| 静态资源服务 | 标准库 `net/http` |
| 当前目录识别 | 标准库 `os.Getwd` |
| 路径解析 | 标准库 `filepath.Abs` |
| 端口监听 | 标准库 `net.Listen` / `http.Server` |
| 自动打开浏览器 | 标准库 `os/exec` |
| SPA fallback | 自定义 HTTP middleware |
| CORS | 自定义 HTTP middleware |
| live reload | `fsnotify` + `gorilla/websocket` |

如果后续需要复杂子命令、配置文件、自动补全等能力，可以从 `flag` 迁移到 `github.com/spf13/cobra`。

## 6. 推荐项目结构

第一版可以保持简单：

```text
w-liveserver/
  go.mod
  main.go
  TECHNICAL_PLAN.md
```

当功能变多后，建议拆分为：

```text
w-liveserver/
  go.mod
  main.go
  internal/
    cli/
      options.go
    server/
      server.go
      middleware.go
    browser/
      open.go
    watcher/
      watcher.go
```

模块职责：

| 模块 | 职责 |
| --- | --- |
| `main.go` | 程序入口，组织 CLI、server、browser |
| `internal/cli` | 参数解析与配置结构 |
| `internal/server` | HTTP 服务、静态资源处理、中间件 |
| `internal/browser` | 跨平台打开浏览器 |
| `internal/watcher` | 文件监听和 live reload |

## 7. 启动流程

程序执行后的核心流程如下：

```text
1. 解析命令行参数
2. 获取并解析静态资源根目录
3. 校验根目录是否存在且是否为目录
4. 构建 HTTP handler
5. 按需包裹 middleware
6. 启动 HTTP 服务
7. 打印访问地址、根目录、运行模式
8. 如果设置 --open，则打开默认浏览器
9. 阻塞运行，直到用户按 Ctrl+C 退出
```

## 8. 静态资源服务设计

基础实现使用：

```go
http.FileServer(http.Dir(root))
```

需要注意：

- 所有文件访问应限制在 root 目录内
- 路径解析使用 `filepath.Clean` 和 `filepath.Join`
- 目录访问默认尝试返回 `index.html`
- 对不存在的资源返回 404
- SPA 模式下，不存在的非文件资源返回根目录下的 `index.html`

## 9. SPA fallback 设计

SPA 模式用于支持前端路由，例如：

```text
/dashboard
/user/profile
/settings/account
```

在普通静态服务中，这些路径如果没有真实文件会返回 404。开启 `--spa` 后，处理逻辑如下：

```text
1. 请求路径对应的文件存在：返回该文件
2. 请求路径对应的目录存在：按静态服务默认逻辑处理
3. 请求路径不存在：
   - 如果 root/index.html 存在，返回 index.html
   - 否则返回 404
```

该逻辑应避免影响真实静态资源，例如：

```text
/assets/app.js
/style.css
/favicon.ico
```

这些文件不存在时仍应返回 404，而不是返回 `index.html`。可通过判断请求路径是否带扩展名来区分页面路由和资源文件。

## 10. 自动打开浏览器

通过不同系统执行不同命令：

| 系统 | 命令 |
| --- | --- |
| Windows | `cmd /c start <url>` |
| macOS | `open <url>` |
| Linux | `xdg-open <url>` |

Go 中可通过 `runtime.GOOS` 判断系统类型，再使用 `exec.Command` 执行。

如果监听地址是 `0.0.0.0`，浏览器打开时建议使用 `127.0.0.1`：

```text
监听地址: 0.0.0.0:3000
浏览器地址: http://127.0.0.1:3000
```

## 11. 端口策略

第一版建议：

- 默认端口为 `3000`
- 如果用户未显式指定端口，`3000` 被占用时自动尝试后续端口
- 如果用户指定端口且端口被占用，默认从该端口开始继续向后寻找可用端口
- 找到可用端口后，在启动日志中明确输出实际监听端口
- 建议默认扫描范围为起始端口到起始端口加 `99`

自动寻找端口策略：

```text
1. 确定起始端口：
   - 未指定 --port 时，从 3000 开始
   - 指定 --port 8080 时，从 8080 开始
2. 尝试监听起始端口
3. 如果失败，依次尝试后续端口
4. 默认最多尝试 100 个端口
5. 找到可用端口后启动服务
6. 如果都不可用，报错退出
```

实现上建议使用 `net.Listen` 先占用可用端口，再将 listener 交给 `http.Server.Serve`，避免先检测再启动之间出现端口竞争。

伪代码：

```go
func findAvailableListener(host string, startPort int, maxAttempts int) (net.Listener, int, error) {
	for port := startPort; port < startPort+maxAttempts; port++ {
		addr := fmt.Sprintf("%s:%d", host, port)
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			return ln, port, nil
		}
	}

	return nil, 0, fmt.Errorf("no available port from %d to %d", startPort, startPort+maxAttempts-1)
}
```

## 12. CORS 设计

开启 `--cors` 后，在响应头中加入：

```text
Access-Control-Allow-Origin: *
Access-Control-Allow-Methods: GET, HEAD, OPTIONS
Access-Control-Allow-Headers: *
```

对于 `OPTIONS` 请求，直接返回 `204 No Content`。

## 13. 禁止目录浏览

Go 标准库 `http.FileServer` 默认会展示目录列表。后续如果支持 `--no-dir-list`，可以通过自定义 `http.FileSystem` 或 wrapper 实现。

期望行为：

```text
1. 请求目录
2. 如果目录下有 index.html，则返回 index.html
3. 如果目录下没有 index.html：
   - 默认模式：展示目录列表
   - --no-dir-list 模式：返回 403
```

## 14. live reload 设计

live reload 已在 `0.2.0` 版本通过 `--watch` 参数实现。

### 14.1 实现思路

1. 使用 `fsnotify` 监听静态资源根目录
2. 服务端提供 WebSocket 地址：

```text
/__w_liveserver_ws
```

3. HTML 响应返回前注入 reload 脚本
4. 文件变化时广播 reload 消息
5. 浏览器收到消息后执行 `location.reload()`

### 14.2 注入脚本示例

```html
<script>
  const ws = new WebSocket("ws://" + location.host + "/__w_liveserver_ws");
  ws.onmessage = () => location.reload();
</script>
```

### 14.3 注意事项

- 不修改源文件，只修改 HTTP 响应内容
- 只对 HTML 响应注入脚本
- 忽略 `.git`、`node_modules`、临时文件和构建缓存
- 文件变化需要防抖，避免保存一次触发多次刷新

## 15. 日志输出

启动成功后建议输出：

```text
w-liveserver

Root: E:\project\demo
Local: http://127.0.0.1:3000
Network: http://192.168.1.10:3000
SPA fallback: enabled

Press Ctrl+C to stop.
```

请求日志第一版可以不做，后续支持：

```text
[GET] 200 /index.html
[GET] 404 /assets/missing.js
```

## 16. 编译与安装

### 16.1 Windows

```bash
go build -o w-liveserver.exe .
```

将 `w-liveserver.exe` 所在目录加入系统环境变量 `Path`。

### 16.2 macOS / Linux

```bash
go build -o w-liveserver .
```

复制到：

```bash
/usr/local/bin
```

或用户自己的 bin 目录。

### 16.3 go install

如果后续发布到 Git 仓库，可以支持：

```bash
go install github.com/yourname/w-liveserver@latest
```

## 17. 开发阶段规划

### 阶段一：MVP

- 初始化 Go 项目
- 实现 CLI 参数解析
- 实现静态资源服务
- 实现 `--root`
- 实现 `--port`
- 实现自动寻找可用端口
- 实现 `--host`
- 实现 `--open`
- 实现 `--spa`
- 编译生成可执行文件

### 阶段二：体验增强

- CORS
- 禁止目录浏览
- 更清晰的启动日志
- 请求日志
- 单元测试

### 阶段三：live reload

- [x] 文件监听
- [x] WebSocket 服务
- [x] HTML 注入 reload 脚本
- [x] 文件变化防抖
- [x] 默认忽略 `.git`、`node_modules` 和常见临时文件
- [ ] 自定义忽略规则

## 18. 风险与注意事项

- Windows 下自动打开浏览器需要正确处理命令参数和空格路径
- `0.0.0.0` 只适合监听，不适合作为浏览器打开地址
- SPA fallback 不应吞掉真实静态资源的 404
- live reload 注入 HTML 时要避免破坏响应编码和压缩逻辑
- 文件监听递归在不同系统上的表现不同，需要额外处理子目录
- 目录浏览功能需要明确安全边界，不能突破静态资源根目录

## 19. 推荐第一版范围

建议第一版只实现以下能力：

```bash
w-liveserver --root . --port 3000 --host 127.0.0.1 --open --spa
```

其中端口行为要求为：从 `--port` 指定端口开始监听，如果端口被占用，则自动向后寻找可用端口；未指定 `--port` 时从 `3000` 开始寻找。

这一范围已经可以覆盖大部分本地静态资源预览场景，复杂度可控，也方便后续持续增强。
