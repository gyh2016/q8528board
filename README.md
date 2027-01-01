# Q8528Board

面向 **QNAP x86_64 NAS（IT8528 EC，运行任意 Linux 系统 + [`0xGiddi/qnap8528`](https://github.com/0xGiddi/qnap8528) 驱动）** 的轻量级硬件监控与控制面板。

> **实测验证**：已在 **QNAP TS-466C + SA6400 + DSM 7.4** 环境完整实测通过；底层全部基于标准 Linux `sysfs` / `/proc`，同样适用于 Debian、Ubuntu、Proxmox VE、TrueNAS SCALE、Unraid、OpenMediaVault、DSM 等任意 x86_64 Linux 系统。

使用单个 Docker 容器部署，提供实时温度/转速趋势、可视化 6 路风扇曲线编辑、听噪试速、前面板灯光控制、休眠安全硬盘测温与 VPD 硬件信息查看。

- **极致轻量**：Go 单二进制内嵌 Vue 3 前端，容器镜像约 16–20 MB，常驻内存约 10–15 MB，折线图纯内存缓冲、**零持续磁盘写入**。
- **温控安全解耦**：面板**绝不**直接操作 `hwmon/pwm*`，仅通过原地覆写 `fan.conf`（保留 inode）交由宿主机温控脚本热加载——容器重启、升级甚至停止期间，风扇调速零中断。
- **最小权限隔离**：非特权运行、只读根文件系统（`read_only: true`）、`/sys` 整体只读，仅单独放行 LED 目录写权限与只读块设备测温。
- **跨发行版 & 多机型自适应**：自动从 VPD 读取本机型号与槽位，支持 Intel（`coretemp`）与 AMD（`k10temp`）、动态多核 CPU、单/多风扇及动态 EC 温度通道。

---

## 功能一览

| 页面 | 核心能力 |
| :--- | :--- |
| **监控概览（`/`）** | 风扇 RPM/PWM 与控制权状态、CPU 封装/多核温度与过热降频计数、主板/机箱 EC 温度、主机 CPU/内存占用与物理整盘吞吐、SATA/NVMe 盘温与休眠状态表，以及 5/15 分钟三泳道同步趋势图。 |
| **风扇与温控（`/fan`）** | `auto` / `fixed` / `ec` 三模式切换、6 路测温通道 `MAX()` 投票与可拖拽 SVG 曲线编辑器、自动恢复的「听噪试速」、保存后三步热加载回执；通用机型默认使用 PWM/% 视图，TS-466C 与配置校准表的机型支持 RPM 视图。 |
| **灯光控制（`/leds`）** | 前面板全局调光（0–100%）与一键夜间熄灯/恢复、按本机节点生成的模拟前面板灯条、系统状态灯 / USB / HDD / M.2 SSD / 扩展指示灯独立模式切换与闪烁频率滑块调节。 |
| **硬件信息（`/hardware`）** | EC / CPLD 固件版本、主板/背板/机箱 VPD 参数（启动缓存、避免高频抢占 EC 锁）、驱动节点与容器挂载自检。 |
| **温控日志（`/logs`）** | 只读查看宿主机温控脚本日志尾部，支持 SSE 自动跟随、级别/关键词筛选与一键复制。 |

> 面板默认支持亮色 / 暗色 / 跟随系统主题，任意页面按 `⌘K`（或 `Ctrl+K`）可打开全局快捷命令面板。

---

## 适用条件

1. **硬件**：搭载 IT8528 EC 且被 [`0xGiddi/qnap8528`](https://github.com/0xGiddi/qnap8528) 支持的 x86_64 QNAP NAS（如 TS-464 / TS-466C / TS-664 / TS-473A / TS-673A / TS-873A / TS-453B 等）。
2. **操作系统**：任意可加载 `qnap8528.ko` 内核模块的 x86_64 Linux 发行版（Debian、Ubuntu、Proxmox VE、TrueNAS SCALE、Unraid、OpenMediaVault、DSM 等均可；已在 **TS-466C + SA6400 + DSM 7.4** 实测通过）。
3. **运行环境**：已安装 Docker 与 Docker Compose。

> **只看监控 + 控制灯光？** 你只需完成「第 1 步（驱动）」+「第 4 步（启动容器）」即可直接运行，不需要部署宿主机温控脚本（风扇页面会自动只读降级，不影响其他全部功能）。

---

## 快速开始（5 步部署）

### 第 1 步：编译并准备 `qnap8528.ko` 驱动

面板依赖 [`0xGiddi/qnap8528`](https://github.com/0xGiddi/qnap8528) 内核模块暴露 EC 温度、风扇、LED 与 VPD 节点：

- **通用 Linux（Debian / Ubuntu / Proxmox VE / OMV 等）**：安装当前内核头文件后直接通过 `make` 或 DKMS 编译安装：
  ```bash
  sudo apt-get update && sudo apt-get install -y build-essential git dkms linux-headers-"$(uname -r)"
  git clone https://github.com/0xGiddi/qnap8528.git
  make -C qnap8528/src   # 产物为 qnap8528/src/qnap8528.ko（或按上游 README 用 DKMS 安装）
  ```
- **DSM 交叉编译**：详见分步编译指南 **[host/build-driver-dsm.md](./host/build-driver-dsm.md)**（已在 **TS-466C + SA6400 + DSM 7.4** 实测通过）。

### 第 2 步：部署宿主机温控脚本与 `fan.conf`（如需风扇调速）

仓库已提供通用化的 [host/fan_ctrl.sh](./host/fan_ctrl.sh) 与 [host/fan.conf](./host/fan.conf)，推荐统一放入 `/usr/local/qnap8528/`（也可放任意目录，`fan_ctrl.sh` 会自动读取同目录下的 `fan.conf`）：

```bash
sudo mkdir -p /usr/local/qnap8528
sudo cp host/fan_ctrl.sh host/fan.conf /usr/local/qnap8528/
sudo chmod +x /usr/local/qnap8528/fan_ctrl.sh
sudo chmod 644 /usr/local/qnap8528/fan.conf
```

> - 确保 `fan.conf` **文件已存在**后再启动 Docker 容器（Docker 单文件挂载若宿主机文件不存在，会自动误建同名目录导致失败）。
> - `fan_ctrl.sh` 支持可选环境变量：`QNAP8528_CONF`（默认同目录 `fan.conf`）、`QNAP8528_LOG`（默认 `/tmp/qnap8528_fan.log`）、`QNAP8528_PID`（默认 `/var/run/qnap8528_fan.pid`）、`QNAP8528_BACKUP_DIR`（默认关闭，填入后热加载自动去重回写备份）。

### 第 3 步：先手动加载驱动并试跑脚本验证，再配置开机自启

**配置开机自启前，务必先手动跑通一次**，确认驱动与温控脚本在你的机器上工作正常：

```bash
# 1. 手动加载驱动（DKMS 安装用 sudo modprobe qnap8528；单文件 .ko 可按需加 skip_hw_check=1）
sudo insmod /usr/local/qnap8528/qnap8528.ko skip_hw_check=1

# 2. 检查 sysfs 节点与传感器（应看到 ec / hwmon / leds / vpd，以及 qnap8528 与 coretemp/k10temp）
ls -l /sys/devices/platform/qnap8528/
grep . /sys/class/hwmon/hwmon*/name

# 3. 手动运行温控脚本并观察日志（应出现 Started fan control，无 ERROR）
sudo /usr/local/qnap8528/fan_ctrl.sh &
sleep 3 && cat /tmp/qnap8528_fan.log

# 4. 确认风扇控制权已接管（pwm1_enable=1，fan1_input 显示正常 RPM）
HWMON=$(grep -l '^qnap8528$' /sys/class/hwmon/hwmon*/name | head -n1 | xargs dirname)
echo "pwm1_enable=$(cat "$HWMON/pwm1_enable") pwm1=$(cat "$HWMON/pwm1") rpm=$(cat "$HWMON/fan1_input")"
```

验证热加载（可选）：执行 `sudo touch /usr/local/qnap8528/fan.conf`，等待 5 秒后查看 `tail -n 5 /tmp/qnap8528_fan.log` 应出现新的 `Loaded fan.conf` 记录。如需停止脚本，执行 `sudo kill "$(cat /var/run/qnap8528_fan.pid)"` 会自动归还 EC 原厂控制（`pwm1_enable=2`）。

确认上述手动验证全部正常后，按你的系统配置开机自启：

<details>
<summary><strong>方案 A：通用 Linux（Debian / Ubuntu / Proxmox VE / OMV 等 <code>systemd</code>）</strong></summary>

1. 配置开机加载内核模块：
   ```bash
   echo "qnap8528" | sudo tee /etc/modules-load.d/qnap8528.conf
   # 若你的机型需要 skip_hw_check=1：
   # echo "options qnap8528 skip_hw_check=1" | sudo tee /etc/modprobe.d/qnap8528.conf
   ```
2. 创建 `/etc/systemd/system/qnap8528-fan.service`：
   ```ini
   [Unit]
   Description=QNAP IT8528 EC Fan Control Daemon
   After=local-fs.target systemd-modules-load.service

   [Service]
   Type=simple
   ExecStart=/usr/local/qnap8528/fan_ctrl.sh
   Restart=on-failure
   RestartSec=5

   [Install]
   WantedBy=multi-user.target
   ```
3. 启用服务：
   ```bash
   sudo systemctl daemon-reload
   sudo systemctl enable --now qnap8528-fan.service
   ```

</details>

<details>
<summary><strong>方案 B：DSM（任务计划 + 可选系统升级自愈恢复）</strong></summary>

在 DSM **控制面板 → 任务计划 → 新增 → 触发的任务 → 用户定义的脚本**，账号选 `root`、事件选 `开机`（若开启升级自愈备份，请先将 `qnap8528.ko`、`fan_ctrl.sh`、`fan.conf` 复制一份到 `BACKUP_DIR`）：

```bash
#!/bin/bash
WORK_DIR="/usr/local/qnap8528"
# 可选：用于 DSM 大版本升级清空 /usr/local/ 后的自动自愈恢复；不需要可留空
BACKUP_DIR="/volume1/Backup/qnap8528"

if [ -n "$BACKUP_DIR" ] && [ -d "$BACKUP_DIR" ] && [ ! -f "$WORK_DIR/qnap8528.ko" ]; then
    mkdir -p "$WORK_DIR"
    cp -f "$BACKUP_DIR/qnap8528.ko" "$BACKUP_DIR/fan_ctrl.sh" "$BACKUP_DIR/fan.conf" "$WORK_DIR/"
    chmod +x "$WORK_DIR/fan_ctrl.sh"
fi

if ! lsmod | grep -q '^qnap8528 '; then
    insmod "$WORK_DIR/qnap8528.ko" skip_hw_check=1
fi

# 可选：开机自动初始化前面板亮度与状态绿灯
# echo 80 > /sys/devices/platform/qnap8528/leds/qnap8528::panel_brightness/brightness
# echo 1  > /sys/devices/platform/qnap8528/leds/qnap8528::status/brightness

QNAP8528_BACKUP_DIR="$BACKUP_DIR" nohup "$WORK_DIR/fan_ctrl.sh" >/dev/null 2>&1 &
```

</details>

### 第 4 步：使用 Docker Compose 启动面板

在 NAS 上创建部署目录（例如 `/opt/q8528board` 或 `/volume1/docker/q8528board`），将本仓库的 [docker-compose.yml](./docker-compose.yml) 保存到该目录并启动：

```bash
mkdir -p /opt/q8528board
cd /opt/q8528board
# 将本仓库的 docker-compose.yml 放入当前目录后启动：
sudo docker compose up -d
```

- **自定义 `fan.conf` 路径**：如果你把 `fan.conf` 放在了非默认目录，无需修改 `docker-compose.yml`，在同目录新建 `.env` 文件即可：
  ```dotenv
  Q8528_HOST_FAN_CONF=/path/to/qnap8528/fan.conf
  ```
- **仅监控 + 控灯（暂不用风扇脚本）**：注释掉 `docker-compose.yml` 里 `fan.conf` 那一行挂载即可直接启动。
- **后续升级到最新版**：
  ```bash
  sudo docker compose pull && sudo docker compose up -d
  ```

### 第 5 步：打开浏览器检查

浏览器访问 `http://<你的NAS_IP>:8528`：

1. 进入 **硬件信息** 页，查看底部「驱动节点与容器挂载探测」是否全部就绪；
2. 首次开机进入 **灯光控制** 页时，如看到「开机状态同步说明」，点击一次「初始化推荐灯光」即可让驱动同步状态；
3. 进入 **监控概览** 页，确认温度、风扇转速与硬盘温度正常刷新。

---

## 进阶配置

### 1. 硬盘测温方式说明

面板内置三层盘温采集：
1. **内核原生 `hwmon`（零特权自动生效）**：在现代 Linux 发行版上加载 `drivetemp` / `nvme` 驱动后，容器通过只读 `/host/sys:ro` 即可直接读取盘温；
2. **容器内休眠安全 `smartctl` 动态探测**（默认 [docker-compose.yml](./docker-compose.yml) 已开启 `/dev:/host/dev:ro` + 只读 `device_cgroup_rules`）：
   - 自动识别标准 Linux `/dev/sd*`、DSM `/dev/sata*`（自动附带 `-d sat -n standby`，**绝不唤醒休眠盘**）与 `/dev/nvme*`（`-d nvme`），并自动过滤可移动 U 盘 / 引导盘；
   - 后续拔盘、换槽或加装 M.2 NVMe SSD，**无需修改 `docker-compose.yml`**，容器会自动发现新盘。
3. **可选宿主机状态文件**：如果宿主机界面（如 DSM Container Manager 网页端）不支持 `device_cgroup_rules`，可改用 SSH 执行 `sudo docker compose up -d`，或将 `Q8528_DISK_SMARTCTL` 设为 `false` 并由宿主机脚本写入 `/tmp/qnap8528_disks.json`（支持 JSON 或 `sata1=36` / `sata3=standby` 行格式）。

### 2. 风扇 RPM 转速校准（可选）

不同 QNAP 机型或改装风扇的 PWM 与实际转速对应关系各不相同：
- **QNAP TS-466C（主板 `SAQ94`）**：自动识别 VPD 并启用内置 9 点实测校准表（支持按 RPM 直接编辑曲线）；
- **其他机型**：默认使用通用的 **PWM / 百分比** 视图；如果你测出了本机风扇的对应关系，可通过环境变量 `Q8528_FAN_CALIBRATION` 开启 RPM 视图：
  ```yaml
  environment:
    # 方式 A：直接写单调递增的 PWM:RPM 节点（至少 2 个点）
    Q8528_FAN_CALIBRATION: "60:700,120:1300,180:1850,255:2400"
    # 方式 B：或指向挂载进容器的 JSON 文件（格式：[{"pwm":60,"rpm":700},...]）
    # Q8528_FAN_CALIBRATION: "/host/config/fan_calibration.json"
  ```

### 3. 环境变量速查表

| 变量 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `TZ` | `Asia/Shanghai` | 容器时区（影响趋势图与日志时间显示） |
| `Q8528_ADDR` | `:8528` | Web 服务监听地址与端口 |
| `Q8528_SYS_ROOT` | `/host/sys` | 宿主机只读 `/sys` 挂载点（供 `hwmon`、EC/VPD、`nvme`/`drivetemp` 读取） |
| `Q8528_PROC_ROOT` | `/proc` | `/proc` 根目录（采集 CPU 占用、内存占用与物理整盘读写吞吐） |
| `Q8528_DEV_ROOT` | 自动（`/host/dev` 优先，否则 `/dev`） | `smartctl` 动态扫盘根目录 |
| `Q8528_LEDS_ROOT` | `/host/leds` | 独立可写 LED 目录挂载点（未挂载时自动降级只读） |
| `Q8528_FAN_CONF` | `/host/config/fan.conf` | 容器内 `fan.conf` 路径（Compose 宿主机侧可用 `.env` 的 `Q8528_HOST_FAN_CONF` 覆盖） |
| `Q8528_FAN_LOG` | `/host/tmp/qnap8528_fan.log` | 宿主机温控脚本日志路径（只读） |
| `Q8528_FAN_CALIBRATION` | `auto` | 风扇校准配置：`auto`、`ts-466c`、`none`、内联 `PWM:RPM` 列表或 JSON 路径 |
| `Q8528_POLL_INTERVAL` | `2s` | 传感器轮询与 SSE 推送间隔（最低 `500ms`） |
| `Q8528_HISTORY_WINDOW` | `15m` | 内存趋势图保留窗口（最低 `1m`） |
| `Q8528_DISK_POLL_INTERVAL` | `60s` | 硬盘盘温轮询周期（强制 `>= 60s`） |
| `Q8528_DISK_STATE_FILE` | `/host/tmp/qnap8528_disks.json` | 可选只读宿主机盘温状态文件 |
| `Q8528_DISK_SMARTCTL` | `false`（Compose 默认 `true`） | 是否在容器内调用休眠安全的 `smartctl` 读取盘温 |
| `Q8528_MOCK` | `false` | 设为 `true` 启动无硬件仿真体验模式 |

---

## 常见问题（FAQ）

- **为什么刚开机进入「灯光控制」页面，部分灯显示「未同步」且读数为 0？**  
  `qnap8528` 内核模块加载时不会从 EC 回读开机前的物理灯光状态，Linux sysfs 在首次写入前恒返回 `0`（不代表灯实际熄灭）。点击任意模式或「初始化推荐灯光」写入一次后即同步，同一开机周期内重启容器会自动保留状态。
- **为什么 HDD 盘位灯在「硬件默认」状态下写着「仅为示意动画」？**  
  在背板硬件直控读写绿灯的机型上（如 SBR00 背板），硬盘读写闪烁由背板硬件直接驱动，EC 驱动无法回读实时闪灯脉冲，因此页面绿灯仅表示处于硬件默认模式，不反映实时磁盘读写闪动。
- **为什么挂载 `/sys` 时必须整挂 `/sys:/host/sys:ro`，不能单独挂 `/sys/class/hwmon`？**  
  `/sys/class/hwmon/*` 下均为指向 `../../devices/...` 的相对软链接，单独挂载会导致容器内软链接断链而无法读取传感器。
- **为什么直接改 `fan.conf` 时不能用临时文件替换（`rename`）？**  
  Docker 单文件 bind-mount 绑定的是宿主机的 inode，`rename` 会更换 inode 导致宿主机 `stat -c %Y` 监听不到变化。本面板后端已采用原地覆写 + `fsync`，如果你用外部工具手动编辑，也请避免原子替换。

---

## 本地试玩与开发者构建（无需 NAS 硬件）

想先在电脑上体验界面或参与开发，可以直接以内置仿真模式运行（包含模拟的硬件传感器、硬盘温度、灯光节点与 `fan_ctrl` 热加载日志）：

```bash
# 一键编译前端 + 后端并以 Mock 模式启动，访问 http://127.0.0.1:8528
make run-mock
```

前后端分离热重载、测试与交叉编译：

```bash
make dev-go       # 终端 1：启动 Go 仿真后端 (:8528)
make dev-web      # 终端 2：启动 Vite 前端热重载 (:5173)
make test         # 运行 Go 竞态单元测试 + 前端类型检查
make build-linux  # 交叉编译 linux/amd64 静态二进制
```

---

## 开源协议与致谢

- 本项目基于 [MIT License](./LICENSE) 开源。
- 硬件 EC 接口支持基于开源内核驱动 [`0xGiddi/qnap8528`](https://github.com/0xGiddi/qnap8528)。
