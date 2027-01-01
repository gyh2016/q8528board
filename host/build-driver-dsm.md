# DSM 交叉编译 `qnap8528.ko` 指南

> **实测验证**：本流程及编译产物已在 **QNAP TS-466C + SA6400（`epyc7002`）+ DSM 7.4** 实测通过。

本指南适用于所有 x86_64 机型与 DSM 版本，使用临时 Docker 容器（`ubuntu:22.04`，`linux/amd64`）配合官方 ToolChain Toolkit 编译上游 [`0xGiddi/qnap8528`](https://github.com/0xGiddi/qnap8528) 内核模块。宿主机仅存放手动下载的归档包与最终产物 `qnap8528.ko`，所有解包与编译均在容器内完成，退出后自动清理。

---

## 第 1 步：准备工作目录并手动下载官方 Toolkit 归档

先在宿主机新建一个工作目录（例如 Windows 下 `C:\qnap8528-build`，或 Linux / macOS 下 `~/qnap8528-build`），然后前往官方 **[ToolChain Toolkit 归档站点](https://archive.synology.com/download/ToolChain/toolkit/)**：

1. 进入你当前使用的 **DSM 版本**目录（例如 `7.4`）；
2. 手动下载对应 **平台架构**（如 `epyc7002`、`geminilake`、`apollolake`、`broadwell` 等）的 **3 个 `.txz` 归档**放入工作目录：
   - `base/` 下的基础环境包：`base_env-<DSM版本>.txz`
   - `<平台>/` 下的环境包：`ds.<平台>-<DSM版本>.env.txz`
   - `<平台>/` 下的开发包：`ds.<平台>-<DSM版本>.dev.txz`

> 以下步骤中的命令以 **DSM 7.4 + `epyc7002`** 为例，请按你实际下载的版本号与平台名替换。

---

## 第 2 步：启动临时编译容器

确认 Docker Desktop（切换到 Linux 容器）或 Docker Engine 正在运行，并将第 1 步的工作目录挂载到容器的 `/work`：

- **Windows PowerShell**：
  ```powershell
  docker run --rm -it --privileged --platform linux/amd64 `
    --mount "type=bind,source=C:\qnap8528-build,target=/work" `
    ubuntu:22.04 bash
  ```
- **Linux / macOS**：
  ```bash
  docker run --rm -it --privileged --platform linux/amd64 \
    -v "$HOME/qnap8528-build:/work" \
    ubuntu:22.04 bash
  ```

> 以下第 3 ~ 8 步均在刚刚进入的容器 Shell 中依次执行。

---

## 第 3 步：安装容器内基础工具

```bash
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive LC_ALL=C

apt-get update && apt-get install -y --no-install-recommends \
  xz-utils tar git kmod ca-certificates file binutils
```

---

## 第 4 步：按官方顺序解包 Toolkit 至 `/chroot`

必须严格遵循官方 [`base → env → dev`](https://github.com/SynologyOpenSource/pkgscripts-ng/blob/DSM7.4/include/python/pkgdeploy.py#L189-L195) 解包顺序（以下以 `7.4` / `epyc7002` 为例，按你的实际文件名替换）：

```bash
mkdir -p /chroot
tar -xphf /work/base_env-7.4.txz -C /chroot
tar -xphf /work/ds.epyc7002-7.4.env.txz -C /chroot
tar -xphf /work/ds.epyc7002-7.4.dev.txz -C /chroot
```

---

## 第 5 步：拉取上游 `0xGiddi/qnap8528` 源码

将 [`0xGiddi/qnap8528`](https://github.com/0xGiddi/qnap8528) 克隆到 `/chroot/tmp/qnap8528`：

```bash
mkdir -p /chroot/tmp
git clone --config core.autocrlf=false \
  https://github.com/0xGiddi/qnap8528.git /chroot/tmp/qnap8528
```

---

## 第 6 步：定位内核构建目录并编译 `qnap8528.ko`

通过 `Module.symvers` 自动定位 Toolkit 内的内核构建目录，并读取 `utsrelease.h` 中的目标内核版本，然后进入 `/chroot` 使用 Toolkit 内置交叉编译器编译模块（以下以 `DSM-7.4` 为例；不同平台若交叉编译器前缀不同，可先在 `/chroot/usr/local/` 下确认实际前缀）：

```bash
KDIR=$(find /chroot/usr/local -path '*/usr/lib/modules/DSM-*/build/Module.symvers' -printf '%h\n' | head -n1)
RELEASE=$(awk -F '"' '/^#define UTS_RELEASE / { print $2 }' "$KDIR/include/generated/utsrelease.h")
echo "KDIR=${KDIR#/chroot}"
echo "UTS_RELEASE=$RELEASE"

chroot /chroot /bin/bash --noprofile --norc -s -- "${KDIR#/chroot}" <<'BUILD'
set -euo pipefail
export PATH=/usr/local/x86_64-pc-linux-gnu/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
x86_64-pc-linux-gnu-gcc --version | sed -n '1p'
make -j"$(nproc)" -C "$1" M=/tmp/qnap8528/src ARCH=x86_64 CROSS_COMPILE=x86_64-pc-linux-gnu- modules
BUILD
```

---

## 第 7 步：校验模块架构、`vermagic` 与内核导出符号

编译完成后在容器内做三项检查，确认产物与目标内核匹配：

```bash
MODULE=/chroot/tmp/qnap8528/src/qnap8528.ko

# 1. 检查 ELF 架构（应为 ELF 64-bit LSB relocatable, x86-64）
file -b "$MODULE"

# 2. 检查模块信息与 vermagic（vermagic 开头应与第 6 步 UTS_RELEASE 一致，depends 应为空）
modinfo "$MODULE"

# 3. 核对全部未定义内核符号是否均存在于 Toolkit 的 Module.symvers 中（预期 missing: 0）
nm -u -P "$MODULE" | awk '
    FNR == NR { exported[$2] = 1; next }
    $2 == "U" {
        count++
        if (!($1 in exported)) {
            print "Missing kernel export: " $1 > "/dev/stderr"
            missing++
        }
    }
    END {
        printf "Kernel imports checked: %d, missing: %d\n", count, missing
        exit (count == 0 || missing != 0)
    }
' "$KDIR/Module.symvers" -
```

确认输出中 `vermagic` 匹配你的目标内核（例如 DSM 7.4 SA6400 为 `5.10.55+`）、`depends` 为空且 `missing: 0`。

---

## 第 8 步：导出 `qnap8528.ko` 并退出容器

```bash
cp "$MODULE" /work/qnap8528.ko
ls -l /work/qnap8528.ko
exit
```

退出后容器自动销毁，产物 `qnap8528.ko` 保存在第 1 步创建的工作目录中。将其上传至 NAS 的 `/usr/local/qnap8528/qnap8528.ko` 后，返回顶层 [README.md](../README.md#第-2-步部署宿主机温控脚本与-fanconf如需风扇调速) 继续手动加载验证与部署。


