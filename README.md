# Ditto Cleaner

[Ditto Clipboard Manager](https://ditto-cp.sourceforge.io/) 数据库分析与清理工具。

A desktop tool for analyzing and cleaning Ditto Clipboard Manager databases.

Ditto 的 SQLite 数据库长期使用后可能膨胀到 **10+ GB**。本工具帮助你可视化空间占用，并通过可配置的规则进行清理。

Ditto's SQLite database can grow to **10+ GB** over time. This tool helps you visualize what's taking up space and clean it up with configurable rules.

![Welcome](screenshots/welcome.png)

## 功能 Features

- **空间可视化** — 堆叠条形图按格式展示大小占比（文本、图片、HTML、文件）
- **可配置清理规则** — 按格式设置时间和大小阈值（如：删除超过 1 个月且大于 5 MB 的图片）
- **内容预览** — 悬浮快速预览，点击查看完整内容并切换格式
  - 图片 (CF_DIB)：渲染为 PNG
  - HTML：iframe 渲染
  - 文本/RTF：格式化文本
- **另存为** — 导出任意剪贴板内容为文件（PNG、TXT、HTML、RTF）
- **搜索** — 全文搜索剪贴板内容
- **预删除工作流** — 规则标记为红色，手动标记为橙色，统一执行
- **推荐预设** — 每种格式的合理默认值，支持保存和重置
- **安全** — 清理前自动备份，检测 Ditto 是否运行中

---

- **Space visualization** — stacked bar showing size breakdown by format
- **Configurable cleanup rules** — per-format time and size thresholds
- **Content preview** — hover for tooltip, click for full preview with format switching
- **Save as** — export clips to file (PNG, TXT, HTML, RTF)
- **Search** — full-text search across clipboard content
- **Pre-delete workflow** — rules mark red, manual picks mark orange, execute once
- **Recommended presets** — sensible defaults per format, with save/reset
- **Safe** — auto-backup before cleanup, detects if Ditto is running

![Main](screenshots/main.png)

## 使用 Usage

1. 下载 `DittoCleaner.exe`（单文件，约 15 MB）
2. 双击运行
3. 引导页自动检测 `%APPDATA%\Ditto\Ditto.db`
4. 点击"开始扫描"（首次扫描大数据库约需 1-2 分钟）
5. 配置规则或手动勾选要删除的条目
6. 点击"执行清理"

---

1. Download `DittoCleaner.exe` (single file, ~15 MB)
2. Double-click to run
3. Welcome page auto-detects `%APPDATA%\Ditto\Ditto.db`
4. Click "Start Scan" (first scan takes 1-2 min for large DBs)
5. Configure rules or manually select clips to delete
6. Click "Execute Cleanup"

![Preview](screenshots/preview.png)

## 界面语言 UI Language

程序界面采用中英双语显示，所有文本均为"中文 English"格式。

The UI is bilingual (Chinese + English). All labels are displayed in both languages.

## 从源码构建 Build from Source

### 前置条件 Prerequisites

- [Go](https://golang.org/) 1.22+
- [Wails](https://wails.io/) v2 CLI：`go install github.com/wailsapp/wails/v2/cmd/wails@latest`
- Windows + [WebView2](https://developer.microsoft.com/en-us/microsoft-edge/webview2/) 运行时（Windows 11 已内置）

### 构建 Build

```bash
cd ditto-cleaner
wails build
```

产出：`build/bin/DittoCleaner.exe`

### 开发 Development

```bash
wails dev
```

带热重载和开发者工具。也可在浏览器访问 `http://localhost:34115`。

Opens the app with hot-reload and DevTools. Also accessible at `http://localhost:34115` in a browser.

## 架构 Architecture

```
ditto-cleaner/
  main.go              # Wails 入口，嵌入前端资源
  app.go               # 前端绑定方法（扫描、查询、清理、配置）
  db.go                # SQLite 操作、BMP/PNG 转换、格式解码
  frontend/
    index.html         # 单页 UI（Tailwind CSS + 原生 JS）
    tailwind.js        # Tailwind CSS 运行时（离线）
```

**关键设计 Key decisions：**

| 设计 Design | 说明 Description |
|---|---|
| 离线优先 Offline-first | Tailwind CSS 本地打包，无需网络 |
| DataSize 索引表 | 预计算 `LENGTH(ooData)` 避免重复扫描 10 GB BLOB |
| 增量刷新 Incremental refresh | 清理后就地更新分析库，无需重新复制整个数据库 |
| Wails 绑定 | Go 方法通过 `window.go.main.App.*` 直接调用，无 HTTP 层 |
| 纯 Go SQLite | 使用 `modernc.org/sqlite`（无 CGO），可交叉编译 |
| 自定义 BMP 解码 | DIB→PNG 转换无需外部图像库 |

## Ditto 数据库结构 Database Schema

| 表 Table | 用途 Purpose |
|----------|-------------|
| `Main` | 剪贴板元数据 Clip metadata（ID、日期、文本预览、快捷键）|
| `Data` | 剪贴板数据 Clip data blobs（格式 + 二进制数据）|
| `DataSize` | 本工具创建 Created by this tool：缓存的 `LENGTH(ooData)` |

剪贴板格式 Clipboard formats：`CF_UNICODETEXT`、`CF_TEXT`、`CF_DIB`（图片）、`HTML Format`、`Rich Text Format`、`CF_HDROP`（文件拖放）

## 许可证 License

MIT
