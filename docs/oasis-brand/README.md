# Oasis（绿洲）品牌视觉资产套件

定稿方案：**方案 3 — 极简切口 · 状态点 `O`**。纯扁平 2D 瑞士几何规范：均厚正圆 `O` 在右上 45° 切出利落径向断口，平嵌一颗实心翡翠绿状态方点，克制传达“全天候在线指示灯”意象。

---

## 色彩规范（Color Tokens）

| 用途 | 名称 | Hex | RGB |
|---|---|---|---|
| 主背景 / 图标底座 | Obsidian Black | `#0A0A0A` | `10, 10, 10` |
| 深色模式主图形 / 字标 | Pure White | `#FFFFFF` | `255, 255, 255` |
| 浅色模式主图形 / 字标 | Obsidian Black | `#0A0A0A` | `10, 10, 10` |
| 唯一品牌强调色（状态点） | Emerald | `#10B981` | `16, 185, 129` |
| 圆角图标极细描边 | Hairline Gray | `#222222` | `34, 34, 34` |

> 命名建议：主控 `oasis` / `oasis-server`，矿机 Agent `oasis-agent`，配置文件 `/etc/oasis/agent.json`。

---

## 文件清单

| 文件 | 尺寸 / ViewBox | 底色 | 适用场景 |
|---|---|---|---|
| `oasis-app-icon-ios.svg` | `1024×1024` | `#0A0A0A` 直角满幅 | iOS App Store 图标 / `flutter_launcher_icons` |
| `oasis-app-icon-rounded.svg` | `512×512` (`rx=112`) | `#0A0A0A` + `#222222` 描边 | Web 启动页、README 徽标、文档封面 |
| `oasis-android-adaptive-fg.svg` | `1024×1024` | 透明（配合 `#0A0A0A` 背景层） | Android 自适应图标前景层（直径 `62.5%`，严格在 `66%` 安全区内） |
| `oasis-mark-dark.svg` | `512×512` | 透明 | 深色背景独立图形标（白环 + 绿点） |
| `oasis-mark-light.svg` | `512×512` | 透明 | 浅色背景独立图形标（黑环 + 绿点） |
| `oasis-favicon.svg` | `32×32` | `#0A0A0A` (`rx=7`) | 浏览器标签页 Favicon（针对 16×16 做了光学加粗与宽缝处理） |
| `oasis-notification-mono.svg` | `24×24` | 透明纯白 `#FFFFFF` | Android 状态栏 / 锁屏告警通知单色剪影 |
| `oasis-logo-horizontal-dark.svg` | `640×160` | 透明 | 深色背景横版组合标（图形 + 纯矢量 `OASIS` 字标） |
| `oasis-logo-horizontal-light.svg` | `640×160` | 透明 | 浅色背景横版组合标（图形 + 纯矢量 `OASIS` 字标） |

---

## 几何参数（Canonical `512×512`）

- 中心点：`(256, 256)`
- 外径 / 内径：`R_out = 160`、`R_in = 104`（笔画厚度 `56`）
- 翡翠绿状态点：居中于右上 `-45°`，圆心角跨度 `24°`（`-57°` 至 `-33°`），中线弧长 `55.3px ≈ 56px`
- 负空间切缝：左右对称各 `7.5°`
- 白色主圆环：跨度 `321°`（`-25.5°` 至 `295.5°`）

> 横版字标 `OASIS` 已全部转为纯矢量轮廓（`<path>` / `<rect>`），不依赖任何系统字体，在 GitHub、Figma、Windows/macOS/Linux 与 Flutter 中渲染 100% 一致。

---

## 快速集成示例

### 1. Web（`index.html`）

```html
<link rel="icon" type="image/svg+xml" href="/oasis-favicon.svg" />
<meta name="theme-color" content="#0A0A0A" />
```

### 2. Flutter（`pubspec.yaml` — 导出 PNG 后使用）

先用 `rsvg-convert` / Inkscape / Figma 将 `oasis-app-icon-ios.svg` 和 `oasis-android-adaptive-fg.svg` 导出为 `1024×1024` PNG：

```yaml
flutter_launcher_icons:
  android: true
  ios: true
  image_path: "assets/brand/oasis-app-icon-ios.png"
  adaptive_icon_background: "#0A0A0A"
  adaptive_icon_foreground: "assets/brand/oasis-android-adaptive-fg.png"
  remove_alpha_ios: true
```

### 3. Android 通知栏小图标

将 `oasis-notification-mono.svg` 导入 Android Studio Vector Asset（生成 `res/drawable/ic_stat_oasis.xml`），并在 FCM / `flutter_local_notifications` 中指定：

```xml
<meta-data
    android:name="com.google.firebase.messaging.default_notification_icon"
    android:resource="@drawable/ic_stat_oasis" />
<meta-data
    android:name="com.google.firebase.messaging.default_notification_color"
    android:resource="@color/oasis_emerald" /> <!-- #10B981 -->
```
