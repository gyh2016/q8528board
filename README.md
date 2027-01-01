# Q8528Board

面向 **QNAP IT8528 EC 机型（黑群晖 DSM 7.x / Linux + `0xGiddi/qnap8528` 驱动，已在 TS-466C 实机验证）** 的轻量级 EC 硬件监控与温控面板。  
采用 **Go（标准库）单二进制内嵌 Vue 3 + TypeScript 静态资源**，容器镜像仅 ~15 MB，常驻内存 ~10–15 MB，监控曲线纯内存环形缓冲、零持续磁盘写入。

## 核心架构约束

- **风扇控制严格解耦**：面板**绝不**直接写 `hwmon/pwm*` 或 `pwm*_enable`，仅通过**原地覆写 `fan.conf`**（不执行 `rename`，严格保留单文件 bind-mount 的 inode 与宿主机 `stat -c %Y` 监听）触发宿主机 `fan_ctrl.sh` 热加载。配置备份同步由宿主机脚本可选负责，容器仅只读解析日志中的备份回执。
- **LED 写权限精细隔离**：`/sys` 整体只读挂载（`/host/sys:ro`），仅将 `/sys/devices/platform/qnap8528/leds` 独立并行挂载至 `/host/leds:rw`，与 `hwmon/pwm*` 完全隔离；所有多步写入串行加锁并严格遵循 `trigger=none → brightness=0 → 目标状态` 以清除 `qnap8528` 驱动内部的 `is_hw_blink` 标记。
- **动态硬件探测与 EC 锁保护**：按 `/host/sys/class/hwmon/hwmon*/name` 动态匹配 Intel `coretemp` / AMD `k10temp`（含动态核心数）、`qnap8528`（动态多风扇与 EC 温度通道，自动忽略 `<= 2.5°C` 空占位传感器）及 `nvme` / `drivetemp`；EC/VPD 信息启动缓存一次，禁止高频轮询抢占 EC 锁。

## 核心功能

1. **监控概览（`/`）**：顶部 4 列细线遥测带（单/多风扇 RPM·PWM 与控制权、Intel/AMD CPU 封装与动态多核温度及过热降频计数、主板/机箱及扩展 EC 温度、主机负载与整盘吞吐）、**SATA/NVMe 硬盘温度与休眠状态表**（支持 `/host/dev` 热插拔自动探测）、当前温控策略摘要、顶栏快捷夜间熄灯与 `⌘K` 全局命令面板，以及 5/15 分钟三泳道单轴同步趋势图。
2. **风扇与温控（`/fan`）**：
   - `auto` / `fixed` / `ec` 三模式切换，原生支持 **PWM / 百分比** 通用调速；识别到 TS-466C（`SAQ94`）或通过 `Q8528_FAN_CALIBRATION` 提供本机校准表时自动解锁 **RPM 转速视图**与折叠式实测换算曲线；
   - **临时试速 / 听噪测试**：支持点击任意曲线节点行的「试速」或自定义/快捷档位临时切至目标转速/PWM 试听噪声（通过原地修改主 `fan.conf` 实现，绝不直写 `pwm1`，到达目标速度后开始倒计时并在到期或停止时自动无损恢复原配置）；
   - 6 路测温通道 `MAX()` 投票轨 + 原生 SVG 可拖拽分段线性曲线编辑器 + 节点精确编辑表与实时温度落点（含 `HDD` / `NVMe` 实测盘温落点）和综合目标预测；
   - 保存后自动追踪宿主机日志与实时硬件遥测，形成三步热加载回执与动态备份状态反馈闭环。
3. **灯光控制（`/leds`）**：
   - 前面板总亮度（0–100 防抖调光、快捷档位）+ **按本机 VPD 型号与节点动态生成的模拟前面板灯条** + 一键夜间熄灯 / 恢复上次亮度；
   - 指示灯节点矩阵：自动适配 `status`、`usb`、`hdd1~N`、`m2ssd1~M` 以及其他机型可能暴露的 `ident` / `10GbE` / `jbod`，支持滑块调频与开机未同步状态一键初始化。
4. **硬件信息（`/hardware`）**：EC/CPLD 固件版本、动态枚举的主板/背板/机箱 VPD（启动缓存 + 手动刷新）、以及驱动节点与挂载状态诊断。
5. **温控日志（`/logs`）**：只读查看宿主机温控日志尾部记录，支持行数切换、SSE 自动跟随开关、关键词筛选与一键复制。

## 新用户 4 步上手

1. **编译并加载 `qnap8528.ko`**：按自己黑群晖平台内核编译 `0xGiddi/qnap8528` 并加载（详见 [host/README.md](./host/README.md) 预留目录）。
2. **部署宿主机 `fan_ctrl.sh` + `fan.conf`**（仅监控+控灯可跳过）：放入默认 `/usr/local/qnap8528/`（或任意自定义路径），在群晖任务计划添加开机启动任务。
3. **启动 Docker 面板**：复制本仓库 [docker-compose.yml](./docker-compose.yml)（若 `fan.conf` 放在自定义路径，同目录建 `.env` 设置 `Q8528_HOST_FAN_CONF=/你的路径/fan.conf`），执行 `sudo docker compose up -d`。
4. **访问面板**：浏览器打开 `http://<群晖IP>:8528`，即可查看实时硬件遥测、编辑温控曲线与控制前面板灯光。

## 本地开发与 Mock 调试（无需 NAS 硬件）

```bash
# 一键编译前端 + Go 二进制并以 TS-466C 仿真模式启动（含模拟 fan_ctrl.sh 热加载与日志）
make run-mock
# 浏览器打开 http://127.0.0.1:8528
```

前后端分离热重载开发：

```bash
# 终端 1：启动 Go 仿真后端 (:8528)
make dev-go

# 终端 2：启动 Vite 前端开发服务器 (:5173，自动代理 /api 到 :8528)
make dev-web
```

运行测试与 `linux/amd64` 交叉编译：

```bash
make test
make build-linux
```

## 群晖 DSM Docker 部署与自动更新（GitHub Actions + GHCR）

### 1. 自动构建镜像
推送代码到 GitHub `main` 分支或打 `v*` 标签后，[docker-publish.yml](./.github/workflows/docker-publish.yml) 会自动执行：
1. Go 竞态单元测试 + 前端类型检查与生产构建；
2. 构建 `linux/amd64` 多阶段精简镜像并推送至 `ghcr.io/<你的GitHub用户名>/q8528board:latest`。

> 若仓库为私有，需在群晖 SSH 中执行一次 `echo <PAT> | sudo docker login ghcr.io -u <你的用户名> --password-stdin`；若公开镜像，则直接免密拉取。

### 2. 群晖首次部署
在群晖创建项目目录（如 `/volume1/docker/q8528board/`），放入本仓库的 [docker-compose.yml](./docker-compose.yml)（默认镜像已指向 `ghcr.io/gyh2016/q8528board:latest`，如需自定义可通过 `.env` 覆盖 `Q8528_IMAGE`）。

> 注意：确认宿主机主配置文件 `/usr/local/qnap8528/fan.conf` 已存在（Docker 单文件挂载若宿主机文件不存在会自动建成目录导致失败）；配置备份同步由宿主机 `fan_ctrl.sh` 热加载后自动完成，容器不再挂载 `/volume1/Backup/qnap8528/fan.conf`；日志采用 `/tmp:/host/tmp:ro` 目录只读挂载，可安全避开 NAS 重启后的竞态。

在群晖 Container Manager 中以「项目（Project）」方式导入该目录，或 SSH 执行：

```bash
cd /volume1/docker/q8528board
sudo docker compose up -d
```

访问 `http://<群晖IP>:8528` 即可打开面板。

### 3. 后续更新重新部署
电脑端 `git push` 后等待 GitHub Actions 构建完成，群晖端只需：

```bash
cd /volume1/docker/q8528board
sudo docker compose pull && sudo docker compose up -d
```

（或在 Container Manager 对应项目中点击「更新 / 重新构建」）。重建容器期间宿主机 `fan_ctrl.sh` 持续运行，风扇调速零中断。

## 环境变量说明

| 变量 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `Q8528_ADDR` | `:8528` | HTTP 监听地址 |
| `Q8528_SYS_ROOT` | `/host/sys` | 宿主机只读 `/sys` 挂载根目录（供 `hwmon`、EC/VPD、`nvme`/`drivetemp` 使用） |
| `Q8528_PROC_ROOT` | `/proc` | 宿主机 `/proc` 根目录（读取 CPU 占用、内存占用与物理整盘读写速率） |
| `Q8528_DEV_ROOT` | 自动（`/host/dev` 优先，否则 `/dev`） | 宿主机 `/dev` 只读挂载路径，配合 `device_cgroup_rules` 实现热插拔硬盘自动探测 |
| `Q8528_LEDS_ROOT` | `/host/leds` | 独立并行挂载的可写 `qnap8528` LED 目录（未挂载则自动降级只读） |
| `Q8528_FAN_CONF` | `/host/config/fan.conf` | 容器内主 `fan.conf` 路径（宿主机映射路径可在 `.env` 用 `Q8528_HOST_FAN_CONF` 覆盖） |
| `Q8528_FAN_LOG` | `/host/tmp/qnap8528_fan.log` | 宿主机 `fan_ctrl.sh` 日志路径（只读） |
| `Q8528_FAN_CALIBRATION` | 自动（TS-466C 自动启用预设，其他机型默认 PWM） | 可填 `auto`、`ts-466c`、`none`、内联点表（如 `76:900,130:1464,255:2500`）或 JSON 文件路径 |
| `Q8528_POLL_INTERVAL` | `2s` | 传感器采样与 SSE 推送间隔 |
| `Q8528_HISTORY_WINDOW` | `15m` | 内存折线图环形缓冲窗口 |
| `Q8528_DISK_POLL_INTERVAL` | `60s` | 硬盘测温低频轮询周期（强制 `>= 60s`） |
| `Q8528_DISK_STATE_FILE` | `/host/tmp/qnap8528_disks.json` | 可选只读宿主机盘温状态文件（支持 JSON 或 `sata1=36` 行格式） |
| `Q8528_DISK_SMARTCTL` | `false` | 设为 `true` 启用休眠安全的 `smartctl -n standby` 采集（需在 Compose 放行磁盘设备与 `SYS_RAWIO`） |
| `Q8528_MOCK` | `false` | 设为 `true` 启用本地仿真模式 |
