# 宿主机配套文件目录（`host/`）

本目录预留用于存放 QNAP 黑群晖宿主机侧的配套脚本与文档，后续将陆续补充：

- `fan_ctrl.sh`：宿主机常驻温控守护脚本（唯一向 `hwmon/pwm*` 写入的执行者，监听 `fan.conf` `mtime` 自动校验热加载，并可选同步备份配置）
- `fan.conf.example`：默认 6 路温控曲线与基础参数配置模板
- 群晖「任务计划」开机自启与 DSM 大版本升级自愈恢复脚本示例
- `0xGiddi/qnap8528` 内核模块（`qnap8528.ko`）在黑群晖平台（如 SA6400 5.10 内核）的编译与加载指南

## 推荐目录与可配置路径

- 推荐默认目录：`/usr/local/qnap8528/`（存放 `qnap8528.ko`、`fan_ctrl.sh`、`fan.conf`）
- 如需自定义宿主机 `fan.conf` 存放路径，无需修改 `docker-compose.yml`，在同目录 `.env` 中设置即可：

```dotenv
Q8528_HOST_FAN_CONF=/volume1/scripts/qnap8528/fan.conf
```
