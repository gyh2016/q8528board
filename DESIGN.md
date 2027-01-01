# Q8528Board Design System (`DESIGN.md`)

**设计方向**：方案 A — **Precision SaaS**（精致克制工程风，参考 Linear · Vercel · Raycast）  
**适用产品**：Q8528Board — QNAP TS-466C（IT8528 EC）硬件监控、温控策略与前面板灯光面板

---

## 1. Design Principles

1. **克制与高信噪比（Signal over Chrome）**：拒绝无意义渐变、厚重投影、多层嵌套卡片与凑数灰色说明文字；优先用 `1px` 细线分割带（Hairline Ribbon）与清晰排版层级组织数据。
2. **默认亮色，双模一致（Light-First Precision）**：默认呈现干净纸白（`#FAFAFA` / `#FFFFFF`）工程画布，同时提供完整的深黑曜石暗色模式（`#09090B` / `#111114`），两种主题共享同一套语义 Token。
3. **单轴因果可读（Single-Axis Visual Honesty）**：彻底放弃交叉拥挤的双轴折线图，改用上下时间对齐的单轴同步通道（温度 °C / 风扇 RPM / CPU&内存 % / 磁盘吞吐 MB/s）与跨通道十字准星。
4. **任务导向与上下文操作（Contextual Efficiency）**：高频操作（夜间熄灯、快捷键 `⌘K` 命令面板、节点旁试速、前面板点击高亮）零冗余跳转；高级低频功能（听噪试速抽屉、TS-466C 9 点实测换算曲线、热加载原始日志）渐进式按需展开。
5. **硬件契约透明（Hardware-Safe Clarity）**：只读降级、冷启动未同步、`fan.conf` 冲突、风扇故障（`fan1_fault`）与过热降频（`package_throttle_count`）采用明确的高语义状态条提示，平时不占主视觉面积。

---

## 2. Color Tokens

所有页面与组件必须通过 `web/src/style.css` 中定义的 CSS Custom Properties 使用颜色，禁止在组件内随意写死色值。

### 2.1 Surface & Border Tokens

| Token | Light（默认） | Dark（`.dark`） | 用途 |
| :--- | :--- | :--- | :--- |
| `--qb-bg-canvas` | `#fafafa` | `#09090b` | 全局页面画布背景 |
| `--qb-bg-surface` | `#ffffff` | `#111114` | 面板、顶栏、侧边栏、表格主表面 |
| `--qb-bg-subtle` | `#f4f4f5` | `#16161a` | 输入框底、分段控件底、前面板模拟槽、图表顶读数条 |
| `--qb-bg-hover` | `#ececef` | `#1f1f25` | 按钮/导航/表格行 Hover 背景 |
| `--qb-bg-active` | `rgba(2, 132, 199, 0.09)` | `rgba(56, 189, 248, 0.11)` | 导航选中态、活动通道行高亮 |
| `--qb-border` | `#e4e4e7` | `rgba(255, 255, 255, 0.085)` | 1px 标准细线分割与面板边框 |
| `--qb-border-strong` | `#d4d4d8` | `rgba(255, 255, 255, 0.16)` | 控件 Hover 边框、开关轨道、分组竖线 |
| `--qb-terminal-bg` | `#0c0c0f` | `#070709` | 宿主机日志终端视口背景 |
| `--qb-terminal-border` | `#27272a` | `rgba(255, 255, 255, 0.08)` | 终端边框 |

### 2.2 Text Tokens

| Token | Light | Dark | 用途 |
| :--- | :--- | :--- | :--- |
| `--qb-text-1` | `#09090b` | `#f4f4f5` | 主标题、KPI 核心数值、关键正文（对比度 ≥ 13:1） |
| `--qb-text-2` | `#52525b` | `#a1a1aa` | 次级标签、表格正文、未选中导航（对比度 ≥ 5.5:1） |
| `--qb-text-3` | `#71717a` | `#71717a` | 坐标轴刻度、次要元数据、单位标注（对比度 ≥ 4.5:1） |

### 2.3 Semantic & Hardware Status Tokens

| Token | Light | Dark | Soft Fill Token | 语义 |
| :--- | :--- | :--- | :--- | :--- |
| `--qb-accent` | `#0284c7` | `#38bdf8` | `--qb-accent-soft` | 主交互聚焦、当前曲线、CPU 封装温度 |
| `--qb-emerald` | `#059669` | `#10b981` | `--qb-emerald-soft` | 正常在线（SSE）、风扇 RPM、主导通道、热加载确认、绿灯 |
| `--qb-amber` | `#d97706` | `#f59e0b` | `--qb-amber-soft` | 偏暖预警（≥70°C / 盘温 ≥45°C）、未保存草稿、EC 接管、MOCK |
| `--qb-rose` | `#e11d48` | `#fb7185` | `--qb-rose-soft` | 危险高温（≥85°C / 盘温 ≥55°C）、风扇故障、禁区、红灯 |
| `--qb-purple` | `#7c3aed` | `#a78bfa` | `--qb-purple-soft` | 临时听噪试速、机箱 CASE 温度 |
| `--qb-indigo` | `#4f46e5` | `#818cf8` | `--qb-indigo-soft` | 硬盘休眠态（Standby）、CPU 负载 % |
| `--qb-teal` | `#0d9488` | `#2dd4bf` | — | NVMe 最高温度 |
| `--qb-cyan` | `#0891b2` | `#22d3ee` | — | CPU 最高核温度、磁盘读取 MB/s |
| `--qb-orange` | `#ea580c` | `#fb923c` | — | 磁盘写入 MB/s |

---

## 3. Typography Scale

离线局域网优先（无阻塞外部字体请求），采用系统几何无衬线 + 等宽字体栈：

- **Sans (`--qb-font-sans`)**：`"Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif`
- **Mono (`--qb-font-mono`)**：`"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace`
- **数字排版铁律**：所有实时遥测数字、百分比、温度、转速、时间戳、行号均强制应用 `font-variant-numeric: tabular-nums`（`.tabular-nums`），杜绝 2 秒刷新时的数字抖动。

| Role | Size | Weight | Line-Height | Tracking | Font |
| :--- | :--- | :--- | :--- | :--- | :--- |
| KPI Hero Number | `26px` (`--qb-text-kpi`) | `600` | `1.10` | `-0.03em` | Mono + `tabular-nums` |
| KPI Secondary Number | `22px` (`--qb-text-kpi-sm`) | `600` | `1.15` | `-0.025em` | Mono + `tabular-nums` |
| Page Title / Topbar Crumb | `13.5px` | `600` | `1.40` | `-0.015em` | Sans |
| Panel Title | `13px` | `600` | `1.40` | `-0.01em` | Sans |
| Body / Nav / Table Cell | `13px` / `12px` | `400`–`500` | `1.45` | `0` | Sans |
| Control / Button / Chip | `12px` / `11.5px` | `500`–`600` | `1.30` | `0` | Sans |
| Table Header / Section Kicker | `10.5px` | `600` | `1.30` | `+0.04em` | Sans Uppercase |
| Axis Tick / Badge / Sysfs Node | `10px`–`11px` | `400`–`600` | `1.25` | `+0.02em` | Mono |

---

## 4. Spacing Scale

基于 `4px` 基准网格（少量紧凑微距使用 `2px` / `6px`）：

| Token | Value | 典型场景 |
| :--- | :--- | :--- |
| `--qb-space-1` | `4px` | 图标与文字间距、进度条上方微距、紧凑徽章内边距 |
| `--qb-space-2` | `8px` | 控件组内间隙、按钮行距 |
| `--qb-space-3` | `12px` | 面板标题内边距、表格单元格水平边距、小模块间隙 |
| `--qb-space-3-5` | `14px` | 面板内容区垂直边距、模块间纵向间距（`gap: 14px`） |
| `--qb-space-4` | `16px` | 面板标准水平内边距、Ribbon 单元格内边距 |
| `--qb-space-5` | `20px` | 主内容区外边距、顶栏水平内边距 |

---

## 5. Layout Grid

- **整体应用骨架（App Shell）**：
  - 左侧固定侧边栏：`224px`（`>= 820px` 显示；移动端隐藏并切换为底部 5 项 Tab 栏）。
  - 顶部状态条：`48px` 高度，`sticky top-0`，左为当前页标题，右为试速胶囊（激活时）、告警胶囊（异常时）、SSE 实时状态与核心读数、快捷夜间熄灯、主题切换器。
  - 主内容容器：`max-width: 1440px`，居中，`padding: 18px 20px 32px`。
- **概览页（`/`）**：
  - 顶部一体化 4 栏 **Hairline Telemetry Ribbon**（`grid-template-columns: 1.12fr 1.18fr 1fr 1.05fr`，依次为机箱风扇、CPU 封装与过热降频、主板/机箱 EC 温度、主机负载与吞吐），1px 内部细线分割，无独立卡片阴影。
  - 下方非对称 **8:4 分栏工作区**（`minmax(0, 1.85fr) minmax(300px, 1fr)`）：左为同步 3 层单轴遥测图，右为存储盘位温度表 + 温控策略摘要。
- **风扇与温控页（`/fan`）**：
  - 顶部粘性极简工具栏（模式分段 + 单位分段 + 听噪试速按钮 + 宿主机备份状态 + 未保存/还原/保存）。
  - 按需展开的听噪试速抽屉 & 3 步热加载回执条 & 固定/EC 模式上下文条。
  - **Master-Detail 3 栏曲线工作室**（`224px minmax(0, 1fr) 290px`）：左为 6 路 `MAX()` 投票轨，中为可拖拽 SVG 曲线画布，右为当前通道开关与节点编辑表。
  - 底部 3 栏一体化参数细线带（安全边界 / 平滑与滞回 / 宿主机轮询周期）。
- **灯光控制页（`/leds`）**：顶部冷启动/只读提示（按需）→ 全局亮度面板（内置 `STATUS · USB | HDD1–4 | M.2 1–2` 前面板模拟条 + 防抖调光条 + 快捷档位）→ 8 路物理灯位紧凑数据表（闪烁态按需内嵌频率滑块）。
- **硬件信息页（`/hardware`）**：4 栏固件/缓存摘要带 → 2 栏 VPD 规格表（支持点击数值复制）→ 容器挂载与节点诊断表。
- **温控日志页（`/logs`）**：单面板工具头（事件级别胶囊 + 关键词筛选 + 行数切换 + 自动跟随 + 刷新/复制）+ 等宽带行号终端区。

---

## 6. Border Radius

| Token | Value | 用途 |
| :--- | :--- | :--- |
| `--qb-radius-xs` | `4px` | 徽章、键盘快捷键 `⌘K`、分段控件内按钮、超小按钮 |
| `--qb-radius-sm` | `6px` | 标准按钮、输入框、导航项、分段控件容器、节点高亮 |
| `--qb-radius-md` | `8px` | 主面板（`.qb-panel`）、Ribbon、工具栏、曲线工作室 |
| `--qb-radius-lg` | `10px` | 模态命令面板（`⌘K`） |
| `--qb-radius-full` | `9999px` | 状态胶囊、灯珠、进度条轨道、Switch 开关 |

---

## 7. Elevation

Precision SaaS 原则：**以 1px 边框与表面明度差建立层级，不给常规卡片添加投影**。

| Level | Token | Value | 用途 |
| :--- | :--- | :--- | :--- |
| Level 0 | `none` | `none` | 画布、Ribbon、常规面板、表格 |
| Level 1 | `--qb-shadow-seg` | `0 1px 2px rgba(0, 0, 0, 0.08)` | 分段控件激活项微浮起 |
| Level 2 | `--qb-shadow-pop` | Light: `0 16px 40px -12px rgba(0,0,0,0.18)`<br>Dark: `0 24px 60px -12px rgba(0,0,0,0.75)` | `⌘K` 快捷命令面板、Toast 轻提示 |

---

## 8. Icons

- **品牌标志（[BrandLogo.vue](./web/src/components/BrandLogo.vue) & [favicon.svg](./web/public/favicon.svg)）**：采用 TS-466C 4 盘位前面板几何抽象（左侧绿色状态灯 + 天蓝 USB 灯条 + 右侧 4 条带卡扣槽硬盘架）的双态反色自适应 SVG——亮色模式为黑曜石底（`#09090B`）+ 银白盘位，暗色模式自动反转为亮银白底（`#F4F4F5`）+ 黑曜石盘位；页面内绑定 `--qb-logo-*` Token，浏览器 Favicon 通过内嵌 `@media (prefers-color-scheme: dark)` 自动适配标签栏主题。
- 仅在导航与关键功能入口使用极简 `16×16` 线性 SVG 图标（`stroke-width: 1.5`、`stroke-linecap: round`、`stroke-linejoin: round`、`fill: none`、`currentColor`）。
- 禁止为每个指标标题或纯装饰目的堆砌彩色圆底图标。
- 状态点统一使用 `6px` 圆形 `.qb-dot`（正常绿、试速紫、警告琥珀、故障红、离线灰）；物理 LED 模拟灯珠使用 `10px` 圆形 [LedLamp.vue](./web/src/components/LedLamp.vue)。

---

## 9. Component Variants

所有基础控件通过 `web/src/style.css` 语义类统一风格：

1. **Buttons (`.qb-btn`)**：
   - `default`：1px 边框 + `--qb-bg-surface`，Hover 切 `--qb-bg-hover`。
   - `primary`（`.qb-btn-primary`）：反色高对比实心键（Light 黑底白字 / Dark 白底黑字），仅用于页面唯一主提交动作（如「保存并应用」「初始化推荐灯光」）。
   - `accent`（`.qb-btn-accent`）：冰川蓝柔底 + 细边框，用于选中/激活状态。
   - `purple`（`.qb-btn-purple`）：紫罗兰柔底，专用于「听噪试速」相关动作。
   - `danger`（`.qb-btn-danger`）：玫瑰红实心/柔底，专用于强制覆盖/高风险操作。
   - 尺寸：`default`（`5px 10px`）、`sm`（`3px 8px`）、`xs`（`2px 6px`）。
2. **Segmented Controls (`.qb-seg`)**：`--qb-bg-subtle` 槽底 + `2px` 内边距，选中项为 `--qb-bg-surface` + `--qb-shadow-seg`，用于模式切换、单位切换、时间窗、主题、日志级别/行数。
3. **Tags / Pills (`.qb-tag`)**：圆角胶囊，支持 `ok`、`warn`、`hot`、`sleep`、`accent`、`purple`、`neutral` 七种语义变体，强制 `white-space: nowrap`。
4. **Hairline Panel & Ribbon (`.qb-panel`, `.qb-ribbon`)**：`1px solid var(--qb-border)`、`8px` 圆角、零外阴影。
5. **Data Table (`.qb-tbl`)**：`10.5px` 大写灰表头 + `1px` 底部细线 + 轻量 Hover 行高亮，数值列强制右对齐与 `tabular-nums`。
6. **Toggle Switch ([ToggleSwitch.vue](./web/src/components/ToggleSwitch.vue))**：`32×18px` 精简圆轨开关，激活时切 `--qb-accent`。
7. **Command Palette (`⌘K`)**：居中浮层，支持键盘上下键选择、回车执行、ESC 关闭，涵盖 5 页导航与高频硬件操作（夜间熄灯、快捷试速、主题切换）。

---

## 10. Interaction States

| State | 表现规范 |
| :--- | :--- |
| **Hover** | 仅背景色与边框微调（`120ms` 过渡），**禁止**使用卡片整体 `translateY` 上浮动画。 |
| **Active / Selected** | 导航与列表采用 `--qb-bg-active` + `--qb-accent` 文字；通道列表附加 `inset 2px 0 0 var(--qb-accent)` 左侧聚焦条。 |
| **Focus-visible** | 统一 `2px solid var(--qb-accent)` 外轮廓（`outline-offset: 2px`），保证键盘操作可见。 |
| **Disabled / Read-only** | `opacity: 0.42; cursor: not-allowed;`；当 `fan.conf` 或 LED 目录为只读挂载时保留完整查看与诊断能力，锁定写控件并展示只读状态条。 |
| **Loading / Empty / Error** | 加载态展示克制文字或骨架占位；空数据提供明确的排查/操作引导；错误态用 `--qb-rose-soft` 状态条提供重试或冲突解决操作。 |

---

## 11. Data Visualization

1. **统一传感器色彩语义**（全站折线图、投票条、表格进度条完全一致）：
   - CPU 封装：`--qb-accent`（实线）
   - CPU 最高核：`--qb-cyan`（虚线）
   - 主板 SYS：`--qb-amber`（虚线）
   - 机箱 CASE：`--qb-purple`（点线）
   - HDD 最高：`--qb-rose`（点划线）
   - NVMe 最高：`--qb-teal`（实线）
   - 风扇 RPM：`--qb-emerald`（实线 + 12% 面积填充）
   - CPU 占用：`--qb-indigo`；内存占用：`#8b5cf6`（虚线）
   - 磁盘读取：`--qb-cyan`；磁盘写入：`--qb-orange`（虚线）
2. **三层单轴同步趋势图（[TrendChart.vue](./web/src/components/TrendChart.vue)）**：
   - 顶部固定实时/悬停读数条（`LIVE` 或具体时刻 `HH:MM:SS`）。
   - **01 · 传感器温度 (°C)**：独立温度轴 + `85°C 降频警戒` 虚线 + 可点击图例开关。
   - **02 · 机箱风扇响应 (RPM)**：独立转速轴 + `minRpm` 琥珀参考线 + 翠绿面积折线。
   - **03A / 03B**：双栏独立单轴——左为 `CPU & 内存占用 (0–100%)`，右为 `物理整盘吞吐 (MB/s)`。
   - 全部子图共享 `hoverIndex` 同步十字准星与 `5 分钟 / 15 分钟` 窗口和「暂停查看」冻结。
3. **6 路曲线工作室（[CurveEditorSvg.vue](./web/src/components/CurveEditorSvg.vue)）**：
   - 显示 `[MIN, MAX]` 淡蓝安全带、`< 900 RPM` / `< 40 PWM` 玫瑰红禁区、琥珀下限线、紫色试速目标线（试速时）、绿色实时温度垂线与插值落点卡片。
   - 拖拽节点实时更新且保持严格温度升序；空白点击加点、双击删除。
   - 内置按需展开的 **TS-466C 9 点实测校准曲线图**，直观区分 `PWM 40–75` 非单调回弹区与 `PWM 76–255` 线性单调段。

---

## 12. Motion Guidelines

- **原则**：功能反馈优先，短促克制，绝不炫技。
- **标准微过渡**：颜色、边框、背景切换 `120ms–150ms ease`；进度条宽度变化 `300ms ease`。
- **硬件指示动效**：仅保留有真实物理映射的动画——LED 闪烁（按真实 `delay_on + delay_off` 周期）、红绿交替、硬盘读写示意、以及热加载/试速等待态脉冲点。
- **降级尊重**：支持 `@media (prefers-reduced-motion: reduce)`，减弱非必要过渡动画。

---

## 13. Responsive Design

验收覆盖五大标准视口：

| 视口 | 布局策略 |
| :--- | :--- |
| `1920 × 1080` & `1440 × 900` | 224px 侧边栏 + 4 栏 Ribbon + 8:4 概览分栏 + 3 栏曲线工作室（224 / 1fr / 290）+ 3 栏参数带 |
| `1280 × 800` | 保持完整桌面多栏布局，紧凑内边距零水平溢出 |
| `768 × 1024`（平板） | 隐藏左侧边栏切换至底部 5 项 Tab 栏；Ribbon 折为整齐 2×2 网格；概览 8:4 与曲线 3 栏转为上下堆叠，通道选择为 3 列网格 |
| `390 × 844`（手机） | 底部固定 Tab 栏 + 单栏垂直流；表格支持水平微滚动保护；所有按钮与开关满足触控可点面积 |

---

## 14. Accessibility

- **对比度**：主文字与次级文字均满足 WCAG AA（≥ 4.5:1），状态语义同时结合符号（`●` / `▲` / `☾` / `✓`）与文字标签，不依赖单一颜色。
- **语义角色与 ARIA**：主题选择器与模式切换使用 `role="radiogroup"` / `aria-pressed`；开关使用 `role="switch"` + `aria-checked`；告警条使用 `role="alert"` / `role="status"`；SVG 图表提供 `role="img"` 与 `aria-label`；命令面板使用 `role="dialog"` + `aria-modal="true"`。
- **键盘可用性**：全站支持 `Tab` 焦点可见、`⌘K` / `Ctrl+K` 唤起命令面板、`↑/↓/Enter/Esc` 导航、滑块支持方向键调节。

---

## 15. Dark Mode

- 通过 `html.dark` 类切换（由 `web/index.html` 启动脚本防闪烁注入，并由 [useTheme.ts](./web/src/composables/useTheme.ts) 管理 `light` / `dark` / `system` 三态，初次访问默认 `light`）。
- 暗色模式采用深黑曜石中性面（`#09090B` 画布 / `#111114` 表面 / `#16161A` 凹槽），边框改用低透明白细线（`rgba(255,255,255,0.085)`），所有彩色语义自动切为更柔和的高明度暗色版（如 `#38BDF8`、`#10B981`、`#F59E0B`、`#FB7185`），避免刺眼高饱和荧光。
