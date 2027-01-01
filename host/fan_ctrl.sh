#!/bin/bash
set -u
export PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

# 默认自动定位脚本同目录下的 fan.conf，支持通过环境变量覆盖任意路径
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
CONF_FILE="${QNAP8528_CONF:-${SCRIPT_DIR}/fan.conf}"
# 可选备份目录（例如 DSM 防系统大版本升级清空 md0 时可设为 /volume1/Backup/qnap8528；留空则关闭备份同步）
BACKUP_DIR="${QNAP8528_BACKUP_DIR:-}"
BACKUP_CONF="${BACKUP_DIR:+${BACKUP_DIR}/fan.conf}"
PID_FILE="${QNAP8528_PID:-/var/run/qnap8528_fan.pid}"
LOG_FILE="${QNAP8528_LOG:-/tmp/qnap8528_fan.log}"

# 配置文件缺失时的内置兜底默认值
MODE="auto"
FIXED_PWM=120
INTERVAL=5
DISK_INTERVAL=60
MIN_PWM=76
MAX_PWM=255
DOWN_STEP=8
HYSTERESIS=4
CURVE_CPU_PKG="60:76,70:116,80:166,90:226,95:255"
CURVE_SYS="48:145,55:210"
CURVE_CPU_MAX=""
CURVE_CASE=""
CURVE_HDD_MAX=""
CURVE_NVME_MAX=""

LAST_MTIME=""
LAST_MODE=""
LAST_DISK_TS=0
CACHED_HDD_MAX=0
CACHED_NVME_MAX=0
SLEEP_PID=""

log_msg() {
    echo "$(date '+%F %T') $1" >> "$LOG_FILE"
}

# 防止重复启动：先优雅停止旧实例并等待其完成 cleanup
if [ -f "$PID_FILE" ]; then
    OLD_PID=$(cat "$PID_FILE" 2>/dev/null || true)
    if [ -n "$OLD_PID" ] && [ "$OLD_PID" != "$$" ] && kill -0 "$OLD_PID" 2>/dev/null; then
        kill "$OLD_PID" 2>/dev/null || true
        for _ in 1 2 3 4 5; do
            kill -0 "$OLD_PID" 2>/dev/null || break
            sleep 1
        done
    fi
fi
echo $$ > "$PID_FILE"

find_hwmon() {
    local target="$1"
    for h in /sys/class/hwmon/hwmon*; do
        if [ -r "$h/name" ] && [ "$(cat "$h/name" 2>/dev/null)" = "$target" ]; then
            echo "$h"
            return 0
        fi
    done
    return 1
}

find_cpu_hwmon() {
    local drv dir
    for drv in coretemp k10temp zenpower k8temp; do
        dir=$(find_hwmon "$drv" || true)
        if [ -n "$dir" ]; then
            echo "$dir"
            return 0
        fi
    done
    return 1
}

load_config() {
    [ -r "$CONF_FILE" ] || return 1
    local key val
    local new_mode="auto" new_fixed=120 new_interval=5 new_disk_int=60
    local new_min=76 new_max=255 new_step=8 new_hyst=4
    local new_cpu_pkg="" new_cpu_max="" new_sys="" new_case="" new_hdd="" new_nvme=""
    local curve_re='^[0-9]+:[0-9]+(,[0-9]+:[0-9]+)*$'

    while IFS='=' read -r key val || [ -n "$key" ]; do
        key=$(echo "$key" | tr -d ' \t\r')
        [[ -z "$key" || "$key" == \#* ]] && continue
        val=$(echo "${val%%#*}" | tr -d ' \t\r')
        case "$key" in
            MODE)           [[ "$val" =~ ^(auto|fixed|ec)$ ]] && new_mode="$val" ;;
            FIXED_PWM)      [[ "$val" =~ ^[0-9]+$ && "$val" -ge 40 && "$val" -le 255 ]] && new_fixed="$val" ;;
            INTERVAL)       [[ "$val" =~ ^[0-9]+$ && "$val" -ge 1 && "$val" -le 60 ]] && new_interval="$val" ;;
            DISK_INTERVAL)  [[ "$val" =~ ^[0-9]+$ && "$val" -ge 10 && "$val" -le 600 ]] && new_disk_int="$val" ;;
            MIN_PWM)        [[ "$val" =~ ^[0-9]+$ && "$val" -ge 40 && "$val" -le 255 ]] && new_min="$val" ;;
            MAX_PWM)        [[ "$val" =~ ^[0-9]+$ && "$val" -ge 40 && "$val" -le 255 ]] && new_max="$val" ;;
            DOWN_STEP)      [[ "$val" =~ ^[0-9]+$ && "$val" -ge 1 && "$val" -le 255 ]] && new_step="$val" ;;
            HYSTERESIS)     [[ "$val" =~ ^[0-9]+$ && "$val" -ge 0 && "$val" -le 50 ]] && new_hyst="$val" ;;
            CURVE_CPU_PKG)  { [ -z "$val" ] || [[ "$val" =~ $curve_re ]]; } && new_cpu_pkg="$val" ;;
            CURVE_CPU_MAX)  { [ -z "$val" ] || [[ "$val" =~ $curve_re ]]; } && new_cpu_max="$val" ;;
            CURVE_SYS)      { [ -z "$val" ] || [[ "$val" =~ $curve_re ]]; } && new_sys="$val" ;;
            CURVE_CASE)     { [ -z "$val" ] || [[ "$val" =~ $curve_re ]]; } && new_case="$val" ;;
            CURVE_HDD_MAX)  { [ -z "$val" ] || [[ "$val" =~ $curve_re ]]; } && new_hdd="$val" ;;
            CURVE_NVME_MAX) { [ -z "$val" ] || [[ "$val" =~ $curve_re ]]; } && new_nvme="$val" ;;
        esac
    done < "$CONF_FILE"

    [ "$new_min" -gt "$new_max" ] && new_min="$new_max"
    MODE="$new_mode"
    FIXED_PWM="$new_fixed"
    INTERVAL="$new_interval"
    DISK_INTERVAL="$new_disk_int"
    MIN_PWM="$new_min"
    MAX_PWM="$new_max"
    DOWN_STEP="$new_step"
    HYSTERESIS="$new_hyst"
    CURVE_CPU_PKG="$new_cpu_pkg"
    CURVE_CPU_MAX="$new_cpu_max"
    CURVE_SYS="$new_sys"
    CURVE_CASE="$new_case"
    CURVE_HDD_MAX="$new_hdd"
    CURVE_NVME_MAX="$new_nvme"
    LAST_DISK_TS=0

    local active=""
    [ -n "$CURVE_CPU_PKG" ]  && active="${active}CPU_PKG "
    [ -n "$CURVE_CPU_MAX" ]  && active="${active}CPU_MAX "
    [ -n "$CURVE_SYS" ]      && active="${active}SYS "
    [ -n "$CURVE_CASE" ]     && active="${active}CASE "
    [ -n "$CURVE_HDD_MAX" ]  && active="${active}HDD_MAX "
    [ -n "$CURVE_NVME_MAX" ] && active="${active}NVME_MAX "
    log_msg "Loaded fan.conf (MODE=$MODE FIXED=$FIXED_PWM MIN=$MIN_PWM MAX=$MAX_PWM ACTIVE=[${active% }])"
}

sync_backup() {
    [ -n "$BACKUP_DIR" ] || return 0
    if [ ! -d "$BACKUP_DIR" ]; then
        log_msg "WARN: Backup dir $BACKUP_DIR missing, skipped sync"
        return 0
    fi
    if [ -f "$BACKUP_CONF" ] && command -v cmp >/dev/null 2>&1 && cmp -s "$CONF_FILE" "$BACKUP_CONF"; then
        log_msg "Backup fan.conf already identical, skipped copy"
        return 0
    fi
    if cp -f "$CONF_FILE" "$BACKUP_CONF" 2>/dev/null; then
        chmod 644 "$BACKUP_CONF" 2>/dev/null || true
        log_msg "Synced fan.conf to $BACKUP_CONF"
    else
        log_msg "WARN: Failed to sync fan.conf to $BACKUP_CONF"
    fi
}

calc_curve() {
    local temp="$1" curve="$2"
    local prev_t="" prev_p="" pair t p
    local IFS=','
    for pair in $curve; do
        t="${pair%%:*}"
        p="${pair##*:}"
        if [ -z "$prev_t" ]; then
            if [ "$temp" -lt "$t" ]; then
                echo 0
                return
            elif [ "$temp" -eq "$t" ]; then
                echo "$p"
                return
            fi
        elif [ "$temp" -le "$t" ]; then
            if [ "$t" -eq "$prev_t" ]; then
                echo "$p"
            else
                echo $(( prev_p + (temp - prev_t) * (p - prev_p) / (t - prev_t) ))
            fi
            return
        fi
        prev_t="$t"
        prev_p="$p"
    done
    echo "${prev_p:-0}"
}

read_cpu_pkg() {
    local f lbl raw
    # 优先匹配 AMD Tdie 或 Intel Package 标签，兼容 coretemp 与 k10temp/zenpower
    for f in "$CPU_HWMON"/temp*_label; do
        [ -r "$f" ] || continue
        lbl=$(cat "$f" 2>/dev/null || true)
        case "$lbl" in
            Tdie|Package*)
                raw=$(cat "${f%_label}_input" 2>/dev/null || true)
                if [[ "$raw" =~ ^[0-9]+$ ]]; then
                    echo $((raw / 1000))
                    return 0
                fi
                ;;
        esac
    done
    raw=$(cat "$CPU_HWMON/temp1_input" 2>/dev/null || true)
    if [[ "$raw" =~ ^[0-9]+$ ]]; then
        echo $((raw / 1000))
        return 0
    fi
    return 1
}

read_cpu_max() {
    local max=0 f base raw c
    for f in "$CPU_HWMON"/temp*_input; do
        [ -r "$f" ] || continue
        base=$(basename "$f")
        [ "$base" = "temp1_input" ] && continue
        raw=$(cat "$f" 2>/dev/null || echo "")
        [[ "$raw" =~ ^[0-9]+$ ]] || continue
        c=$((raw / 1000))
        [ "$c" -gt "$max" ] && max="$c"
    done
    # 单传感器 AMD 平台（如仅暴露 temp1_input 的 Ryzen V1500B）兜底回退到包温
    if [ "$max" -eq 0 ]; then
        c=$(read_cpu_pkg 2>/dev/null || echo 0)
        [[ "$c" =~ ^[0-9]+$ ]] && max="$c"
    fi
    echo "$max"
}

read_hdd_max() {
    local max=0 d base rem t out
    command -v smartctl >/dev/null 2>&1 || { echo 0; return; }
    for d in /dev/sata[0-9] /dev/sata[0-9][0-9] /dev/sd[a-z]; do
        [ -b "$d" ] || continue
        base=$(basename "$d")
        # 跳过可移动 U 盘 / 引导盘，避免无关报错或唤醒
        if [[ "$base" == sd* ]] && [ -r "/sys/block/$base/removable" ]; then
            rem=$(cat "/sys/block/$base/removable" 2>/dev/null || echo 0)
            [ "$rem" = "1" ] && continue
        fi
        if [[ "$base" == sata* ]]; then
            out=$(smartctl -d sat -A -n standby "$d" 2>/dev/null || smartctl -A -n standby "$d" 2>/dev/null || true)
        else
            out=$(smartctl -A -n standby "$d" 2>/dev/null || true)
        fi
        t=$(printf '%s\n' "$out" | awk '$2 ~ /Temperature_Celsius|Airflow_Temperature/ {print $10; exit}')
        [[ "$t" =~ ^[0-9]+$ ]] && [ "$t" -gt "$max" ] && max="$t"
    done
    echo "$max"
}

read_nvme_max() {
    local max=0 h raw c d t
    # 优先零开销读取 Linux 内核原生 nvme hwmon 节点
    for h in /sys/class/hwmon/hwmon*; do
        if [ -r "$h/name" ] && [ "$(cat "$h/name" 2>/dev/null)" = "nvme" ] && [ -r "$h/temp1_input" ]; then
            raw=$(cat "$h/temp1_input" 2>/dev/null || true)
            if [[ "$raw" =~ ^[0-9]+$ ]]; then
                c=$((raw / 1000))
                [ "$c" -gt "$max" ] && max="$c"
            fi
        fi
    done
    if [ "$max" -gt 0 ] || ! command -v smartctl >/dev/null 2>&1; then
        echo "$max"
        return
    fi
    for d in /dev/nvme[0-9]n[0-9] /dev/nvme[0-9][0-9]n[0-9]; do
        [ -b "$d" ] || continue
        t=$(smartctl -d nvme -A "$d" 2>/dev/null | awk '/^Temperature:/ {print $2; exit}')
        [[ "$t" =~ ^[0-9]+$ ]] && [ "$t" -gt "$max" ] && max="$t"
    done
    echo "$max"
}

# 最多等待 20 秒确保 hwmon 节点就绪
EC=""
CPU_HWMON=""
for _ in $(seq 1 10); do
    EC=$(find_hwmon "qnap8528" || true)
    CPU_HWMON=$(find_cpu_hwmon || true)
    [ -n "$EC" ] && [ -n "$CPU_HWMON" ] && break
    sleep 2
done

if [ -z "$EC" ] || [ -z "$CPU_HWMON" ]; then
    log_msg "ERROR: hwmon node not found (EC=$EC, CPU=$CPU_HWMON)"
    exit 1
fi

cleanup() {
    if [ -n "$SLEEP_PID" ]; then
        kill "$SLEEP_PID" 2>/dev/null || true
    fi
    # 仅在当前进程仍持有 PID 文件时才恢复 EC 控制并清理 PID，避免重启竞态误伤新实例
    if [ ! -f "$PID_FILE" ] || [ "$(cat "$PID_FILE" 2>/dev/null || true)" = "$$" ]; then
        echo 2 > "$EC/pwm1_enable" 2>/dev/null || true
        rm -f "$PID_FILE"
        log_msg "Stopped fan control, restored pwm1_enable=2"
    fi
    exit 0
}
trap cleanup EXIT INT TERM

interruptible_sleep() {
    sleep "$1" &
    SLEEP_PID=$!
    wait "$SLEEP_PID" 2>/dev/null || true
    SLEEP_PID=""
}

if [ -r "$CONF_FILE" ]; then
    LAST_MTIME=$(stat -c %Y "$CONF_FILE" 2>/dev/null || true)
    load_config || true
fi

CUR_PWM=$(cat "$EC/pwm1" 2>/dev/null || echo "")
[[ "$CUR_PWM" =~ ^[0-9]+$ ]] || CUR_PWM="$MIN_PWM"
CPU_DRV=$(cat "$CPU_HWMON/name" 2>/dev/null || echo "cpu")
log_msg "Started fan control (EC=$EC, CPU=$CPU_HWMON/$CPU_DRV, CONF=$CONF_FILE)"

while true; do
    # 1. 热加载配置并在启用 BACKUP_DIR 时自动回写备份
    if [ -r "$CONF_FILE" ]; then
        cur_mtime=$(stat -c %Y "$CONF_FILE" 2>/dev/null || true)
        if [ -n "$cur_mtime" ] && [ "$cur_mtime" != "$LAST_MTIME" ]; then
            LAST_MTIME="$cur_mtime"
            if load_config; then
                sync_backup
            fi
        fi
    fi

    # 2. 按 MODE 执行调速策略
    if [ "$MODE" = "ec" ]; then
        if [ "$(cat "$EC/pwm1_enable" 2>/dev/null)" != "2" ]; then
            echo 2 > "$EC/pwm1_enable" 2>/dev/null || true
        fi
        if [ "$LAST_MODE" != "ec" ]; then
            log_msg "Switched to EC auto mode (pwm1_enable=2)"
            LAST_MODE="ec"
        fi
        interruptible_sleep "$INTERVAL"
        continue
    fi

    if [ "$LAST_MODE" = "ec" ]; then
        CUR_PWM=$(cat "$EC/pwm1" 2>/dev/null || echo "")
        [[ "$CUR_PWM" =~ ^[0-9]+$ ]] || CUR_PWM="$MIN_PWM"
    fi

    if [ "$MODE" = "fixed" ]; then
        next_pwm="$FIXED_PWM"
        if [ "$LAST_MODE" != "fixed" ]; then
            log_msg "Switched to fixed mode (PWM=$FIXED_PWM)"
            LAST_MODE="fixed"
        fi
    else
        if [ "$LAST_MODE" != "auto" ]; then
            [ -n "$LAST_MODE" ] && log_msg "Switched to auto curve mode"
            LAST_MODE="auto"
        fi

        target="$MIN_PWM"

        # CPU 封装 / Tdie 温度
        if [ -n "$CURVE_CPU_PKG" ]; then
            c=$(read_cpu_pkg 2>/dev/null || echo "")
            if [[ "$c" =~ ^[0-9]+$ ]]; then
                p=$(calc_curve "$c" "$CURVE_CPU_PKG")
            else
                p=180
            fi
            [ "$p" -gt "$target" ] && target="$p"
        fi

        # CPU 最高单核温度
        if [ -n "$CURVE_CPU_MAX" ]; then
            c=$(read_cpu_max)
            [ "$c" -gt 0 ] && p=$(calc_curve "$c" "$CURVE_CPU_MAX") && [ "$p" -gt "$target" ] && target="$p"
        fi

        # 主板温度
        if [ -n "$CURVE_SYS" ]; then
            raw=$(cat "$EC/temp1_input" 2>/dev/null || echo "")
            if [[ "$raw" =~ ^[0-9]+$ ]]; then
                p=$(calc_curve $((raw / 1000)) "$CURVE_SYS")
                [ "$p" -gt "$target" ] && target="$p"
            fi
        fi

        # 机箱温度
        if [ -n "$CURVE_CASE" ]; then
            raw=$(cat "$EC/temp6_input" 2>/dev/null || echo "")
            if [[ "$raw" =~ ^[0-9]+$ ]]; then
                p=$(calc_curve $((raw / 1000)) "$CURVE_CASE")
                [ "$p" -gt "$target" ] && target="$p"
            fi
        fi

        # 硬盘 / NVMe 低频防唤醒轮询（仅当对应曲线非空时才触发）
        if [ -n "$CURVE_HDD_MAX" ] || [ -n "$CURVE_NVME_MAX" ]; then
            now_ts=$(date +%s)
            if [ $((now_ts - LAST_DISK_TS)) -ge "$DISK_INTERVAL" ]; then
                [ -n "$CURVE_HDD_MAX" ]  && CACHED_HDD_MAX=$(read_hdd_max)
                [ -n "$CURVE_NVME_MAX" ] && CACHED_NVME_MAX=$(read_nvme_max)
                LAST_DISK_TS="$now_ts"
            fi
            if [ -n "$CURVE_HDD_MAX" ] && [ "$CACHED_HDD_MAX" -gt 0 ]; then
                p=$(calc_curve "$CACHED_HDD_MAX" "$CURVE_HDD_MAX")
                [ "$p" -gt "$target" ] && target="$p"
            fi
            if [ -n "$CURVE_NVME_MAX" ] && [ "$CACHED_NVME_MAX" -gt 0 ]; then
                p=$(calc_curve "$CACHED_NVME_MAX" "$CURVE_NVME_MAX")
                [ "$p" -gt "$target" ] && target="$p"
            fi
        fi

        [ "$target" -lt "$MIN_PWM" ] && target="$MIN_PWM"
        [ "$target" -gt "$MAX_PWM" ] && target="$MAX_PWM"

        # 升速立即响应，降速按死区与步长平滑过渡
        if [ "$target" -gt "$CUR_PWM" ]; then
            next_pwm="$target"
        elif [ $((CUR_PWM - target)) -ge "$HYSTERESIS" ]; then
            next_pwm=$((CUR_PWM - DOWN_STEP))
            [ "$next_pwm" -lt "$target" ] && next_pwm="$target"
        else
            next_pwm="$CUR_PWM"
        fi
    fi

    if [ "$(cat "$EC/pwm1_enable" 2>/dev/null)" != "1" ]; then
        echo 1 > "$EC/pwm1_enable" 2>/dev/null || true
    fi
    if [ "$next_pwm" -ne "$CUR_PWM" ]; then
        echo "$next_pwm" > "$EC/pwm1" 2>/dev/null || true
        CUR_PWM="$next_pwm"
    fi

    interruptible_sleep "$INTERVAL"
done
