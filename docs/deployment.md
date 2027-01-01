# 在 SenseCore ACP 和 CCI 上部署 SPIRE

本指南使用 Linux amd64、SPIRE 1.17.0 和本仓库的两个 NodeAttestor 插件。先在独立可信主机启动单台 Server，再在每个目标容器里启动一个 Agent。完成第 5 节即可验收节点认证。第 6 节可选，用一个临时注册条目验证业务进程能取得工作负载 SVID。

| 位置 | 完整配置文件 | 状态和密钥 |
| --- | --- | --- |
| 独立 Server | [server.conf](../examples/spire/server.conf) | 本机持久目录、SQLite 和磁盘 KeyManager |
| 每个 ACP Worker 的目标容器 | [agent-acp.conf](../examples/spire/agent-acp.conf) | 容器私有运行目录和内存 KeyManager，只需指定工作空间 |
| 每个 CCI 实例的目标主容器 | [agent-cci.conf](../examples/spire/agent-cci.conf) | 同上，默认自动定位 |

示例用于单机部署。SQLite 和签名密钥都保存在 Server 本机，未配置高可用。已有 SPIRE 集群可参考 [README 中的插件配置](../README.md#server-配置) 合并插件，保留现有信任域、数据存储和 CA 配置。

## 1. 确认部署条件

- **网络**。示例 Server 绑定内网地址 `10.0.0.10:8081`。改为 Server 实际拥有、目标容器可达的地址，仅向需要认证的网络放通 TCP 8081。Server 管理 API 和 Agent Workload API 都使用本机 Unix 套接字。
- **查询权限**。只向独立 Server 注入 `SENSECORE_AK`、`SENSECORE_SK`。使用能只读查询目标用户任务、运行实例、工作空间、租户监控空间和实时日志的服务账号。禁止将凭据放入 ACP 或 CCI 任务配置、共享卷、镜像或 Agent 环境。
- **日志可信性**。Agent 必须能唯一识别与自身同 cgroup、父 PID 为 0 的入口进程，并能打开其标准输出管道。其他用户若能直接写入该管道，或诱使业务程序原样输出认证行，就不能依赖此方案判定归属。详见[信任前提](../README.md#部署前提)。
- **文件权限**。Server 数据和管理套接字仅向服务账号开放。Agent 运行目录留在容器内，优先使用私有 tmpfs。不要把任何一端的状态目录或套接字放到共享卷。以下命令假设运行用户已获得对应目录的创建或写入权限。

以 `cn-sh-01z` 为 API 查询区域时，Server 需要通过 HTTPS 访问以下服务。Agent 只需连接 Server。

| 用途 | Server 出站主机 |
| --- | --- |
| ACP Job 和 Worker | `aec2.cn-sh-01.sensecoreapi.cn` |
| CCI App 和 Instance | `cci.cn-sh-01.sensecore.cn` |
| 资源目录和日志令牌 | `management.sensecoreapi.cn`、`monitor.sensecoreapi.cn` |
| 实时日志 | CMS 返回的同地域端点，例如 `monitor-data.cn-sh-01g.sensecoreapi.cn` |

## 2. 准备二进制和配置

在可信构建机上下载并核验 [SPIRE 1.17.0 官方发行包](https://github.com/spiffe/spire/releases/tag/v1.17.0)。以下命令假定已将 Linux amd64 发行包解压到 `$HOME/spire-1.17.0`。在本仓库根目录用 Go 1.27.5 构建插件，并分别准备两端的文件。

```bash
set -eu
SPIRE_DIST="$HOME/spire-1.17.0"
CGO_ENABLED=0 go build -o bin/ ./cmd/...

for role in server agent; do
    dest="bin/deploy/$role"
    install -d "$dest/bin" "$dest/conf"
    install -m 0755 "$SPIRE_DIST/bin/spire-$role" "bin/spire-$role-sensecore" "$dest/bin/"
done
install -m 0644 examples/spire/server.conf bin/deploy/server/conf/
install -m 0644 examples/spire/agent-{acp,cci}.conf bin/deploy/agent/conf/
for role in server agent; do
    (cd "bin/deploy/$role" && sha256sum bin/* conf/*.conf)
done
```

分别将 `bin/deploy/server/` 和 `bin/deploy/agent/` 的内容安装到对应主机或容器的 `/opt/spire/`，保留 `bin/` 与 `conf/` 目录结构。可将 Agent 文件构建进可信任务镜像。将构建机输出的摘要通过可信渠道传递。若通过共享卷传输，先复制到本机受保护的目录，核对所有文件的摘要后再执行。安装目录不得允许非受信任进程修改。

以下示例均使用 Bash。配置文件中的 `${变量名}` 由 SPIRE 的 `-expandEnv` 展开。每端的 `SPIRE_PLUGIN_SHA256` 填该端 **SenseCore 插件** 的 64 位十六进制 SHA-256。请从可信构建结果取值。替换信任域、内网地址、资源名及摘要后再运行。配置变量来自受信任的部署配置。

## 3. 启动 Server，导出信任根

在独立 Server 上操作。示例假定服务管理器已将 AK/SK 安全注入当前服务环境。`validate` 也会检查凭据是否存在，实际权限在认证时验证。

```bash
set -eu
umask 077
export SPIRE_HOME=/opt/spire
export SPIRE_STATE=/var/lib/spire-server
export SPIRE_TRUST_DOMAIN=sensecore.example.org
export SPIRE_SERVER_ADDR=10.0.0.10
export SPIRE_PLUGIN_SHA256='替换为 spire-server-sensecore 的 SHA-256'
export SENSECORE_SUBSCRIPTION='替换为订阅资源名'
export SENSECORE_RESOURCE_GROUP=default
export SENSECORE_API_ZONE=cn-sh-01z
: "${SENSECORE_AK:?缺少 Server 访问密钥 ID}" "${SENSECORE_SK:?缺少 Server 访问密钥}"
install -d -m 0700 "$SPIRE_STATE" "$SPIRE_STATE/data" "$SPIRE_STATE/private"
cd "$SPIRE_HOME"
printf '%s  %s\n' "$SPIRE_PLUGIN_SHA256" bin/spire-server-sensecore | sha256sum -c -
bin/spire-server validate -expandEnv -config conf/server.conf
exec bin/spire-server run -expandEnv -config conf/server.conf
```

`SENSECORE_API_ZONE` 填平台 API 路径中的查询区域。即便任务资源池在 `cn-sh-01g`，查询区域仍可为 `cn-sh-01z`。Server 根据任务资源池生成身份中的可用区。示例的认证超时为 60 秒。

保持 Server 运行。在 Server 主机另开一个终端，以能访问管理套接字的账号执行以下命令。保留此终端用于后续核验。

```bash
export SPIRE_HOME=/opt/spire
export SPIRE_STATE=/var/lib/spire-server
export SERVER_SOCKET="$SPIRE_STATE/private/api.sock"
export SERVER="$SPIRE_HOME/bin/spire-server"
"$SERVER" healthcheck -socketPath "$SERVER_SOCKET"
(
    set -eu
    umask 077
    "$SERVER" bundle show -socketPath "$SERVER_SOCKET" -format pem > "$SPIRE_STATE/bundle.pem"
    test -s "$SPIRE_STATE/bundle.pem"
    sha256sum "$SPIRE_STATE/bundle.pem"
)
```

将公开的 `bundle.pem` 安装到每个目标容器的 `/opt/spire/conf/bundle.pem`。通过可信渠道单独提供摘要。不要复制 Server 的 `data/`、`private/` 或服务环境。控制台可见的信任根仍需要防篡改。

## 4. 在目标容器启动 Agent

在每个目标容器中选择一份配置。所有副本可使用相同配置。Agent 会读取容器入口进程的初始环境，Web Terminal 无需手工导出平台注入的变量。

| 场景 | 执行以下命令选择配置 | 自动定位条件 |
| --- | --- | --- |
| ACP | `export AGENT_CONF=agent-acp.conf ACP_WORKSPACE=team` | 将 `team` 换成工作空间资源名。入口进程提供 `SENSECORE_JOB_NAME` 或 `ECP_JOB_NAME` |
| CCI | `export AGENT_CONF=agent-cci.conf` | 入口进程提供 `ECP_APP_NAME` 和 `WORKSPACE_NAME` |

两个示例都优先用 `POD_NAME` 定位实例，缺失时使用系统主机名。若有多个候选容器，需在 `NodeAttestor "sensecore"` 的 `plugin_data` 内指定 `container`。若入口进程环境不可读，可将该块替换为下例并填写真实资源名。显式配置仍需满足写入日志的权限条件。

```hcl
plugin_data {
    platform  = "acp"
    workspace = "team"
    task      = "training-job"
    instance  = "om-example-worker-0"
    container = "pytorch"
}
```

在选择配置的同一个终端启动 Agent。示例让业务进程与 Agent 使用同一受信任的容器内 UID，只有该用户可遍历运行目录。若使用不同账号，应只授予业务进程访问 Workload API 所需的目录遍历权和套接字连接权，保持 `data/` 私有。

```bash
set -eu
umask 077
export SPIRE_HOME=/opt/spire
export SPIRE_STATE=/run/spire-agent
export SPIRE_TRUST_DOMAIN=sensecore.example.org
export SPIRE_SERVER_ADDR=10.0.0.10
export SPIRE_PLUGIN_SHA256='替换为 spire-agent-sensecore 的 SHA-256'
export BUNDLE_SHA256='替换为第 3 节导出的 bundle.pem 的 SHA-256'
: "${AGENT_CONF:?请先选择 ACP 或 CCI 配置}"
if [ "$AGENT_CONF" = agent-acp.conf ]; then
    : "${ACP_WORKSPACE:?请设置工作空间资源名}"
fi
install -d -m 0700 "$SPIRE_STATE" "$SPIRE_STATE/data" "$SPIRE_STATE/workload"
cd "$SPIRE_HOME"
printf '%s  %s\n' "$SPIRE_PLUGIN_SHA256" bin/spire-agent-sensecore | sha256sum -c -
printf '%s  %s\n' "$BUNDLE_SHA256" conf/bundle.pem | sha256sum -c -
bin/spire-agent validate -expandEnv -config "conf/$AGENT_CONF"
exec bin/spire-agent run -expandEnv -config "conf/$AGENT_CONF"
```

以上为前台命令。长期运行时，让服务管理器或容器进程管理器在每次启动时设置相同的环境和目录，并管理重启。Agent 必须与业务进程运行在目标容器内。业务进程应等到 Agent 就绪后再请求身份。

## 5. 验收节点认证

在目标容器另开终端，确认 Agent 日志出现 `Node attestation was successful`，并以 Agent 运行用户检查套接字。

```bash
export AGENT=/opt/spire/bin/spire-agent
export AGENT_SOCKET=/run/spire-agent/workload/api.sock
"$AGENT" healthcheck -socketPath "$AGENT_SOCKET"
```

在第 3 节保留的 Server 管理终端查询。默认文本列表不展示选择器，使用 JSON 查看全部属性，或用完整 ID 查看单个节点。

```bash
"$SERVER" agent list -socketPath "$SERVER_SOCKET" -attestationType sensecore -output json
export AGENT_ID='替换为目标 Agent 日志中的完整 spiffe:// 地址'
"$SERVER" agent show -socketPath "$SERVER_SOCKET" -spiffeID "$AGENT_ID"
```

验收时核对以下三项。

1. Agent 健康，Server 上的认证类型为 `sensecore`，SVID 未过期，SPIFFE ID 包含预期资源池可用区、任务 UID、实例 UID 和容器名。
2. 对照认证时的任务和实例详情，检查 [18 个节点选择器](../README.md#认证与授权)，特别是 `creator_id`、`task_uid`、`instance_uid` 和 [配置摘要](../README.md#配置摘要)。创建者应是任务所属用户，查询服务账号仅负责查证。
3. 同一 Job 的不同 Worker 拥有相同的 `task_uid` 和不同的 `instance_uid`。同一实例中的不同容器应拥有不同的 Agent ID。

## 6. 可选：验证工作负载身份

节点认证通过后，业务进程还需要匹配 SPIRE 注册条目才能获取自己的 SVID。以下实验仅适用于隔离的测试容器，使用第 5 节核实过的一个 Agent ID，且该 UID 下的进程均可信。共享同一 UID 并能访问套接字的进程都可能匹配这条规则。不要直接用此规则向共享账号授予生产权限。

先在容器中用业务进程的账号执行 `id -u`。然后在 Server 管理终端将 `10001` 替换为实际 UID，将信任域改为第 3 节的值。记下创建结果中的 Entry ID。

```bash
export WORKLOAD_UID=10001
export WORKLOAD_ID=spiffe://sensecore.example.org/workload/demo
"$SERVER" entry create -socketPath "$SERVER_SOCKET" \
    -parentID "$AGENT_ID" -spiffeID "$WORKLOAD_ID" \
    -selector "unix:uid:$WORKLOAD_UID"
```

在第 5 节的容器终端，以同一业务账号执行以下命令。调用 Workload API 的应用也可使用这里的 `SPIFFE_ENDPOINT_SOCKET`。条目同步可能需要几秒，刚创建时若返回 `PermissionDenied`，稍后重试。

```bash
export SPIFFE_ENDPOINT_SOCKET="unix://$AGENT_SOCKET"
"$AGENT" api fetch x509 -socketPath "$AGENT_SOCKET" -timeout 10s
```

输出应包含刚注册的业务 SPIFFE ID。不要用 `-write` 将私钥导出到共享卷或可被镜像快照读取的目录。完成测试后，在 Server 管理终端删除本次创建的临时条目。

```bash
"$SERVER" entry delete -socketPath "$SERVER_SOCKET" -entryID '替换为本次创建的 Entry ID'
```

## 7. 运维与排障

- **重启与备份**。Server 使用同一 `SPIRE_STATE/data` 恢复数据库、密钥和 CA 状态。对该目录做一致性备份，按私钥级别保护。常规重启无需清空状态。若重新建立信任根，重新导出并核验 bundle。Agent 使用内存密钥，每次重启需重新认证。
- **升级**。核对新插件与配置文件的摘要，更新两端各自的 `SPIRE_PLUGIN_SHA256`，先校验再启动。检查引用旧可用区、Agent ID 或 `env_sha256` 的注册条目。用新认证结果复验，已有的节点记录不能证明新版插件已生效。

| 现象 | 优先检查 |
| --- | --- |
| `validate` 失败 | `-expandEnv`、必填变量、插件路径与校验值。Server 校验时需要 AK/SK，Agent 校验时需要在目标容器中取得定位信息 |
| 无法连接或验证 Server | 内网地址、TCP 8081、两端信任域、可信 bundle 和系统时间 |
| `resolve container` 失败 | API 查询区域、资源名称、任务运行状态、容器选择和 API 读权限。上述查询区域与资源池可用区可以不同 |
| 无法定位入口或打开 stdout | 检查同 cgroup 的入口数量、procfs 权限及标准输出是否为管道。共享 PID 命名空间的 PID 1 可能属于 `pause` |
| `verify container log record` 超时 | 检查目标容器日志中是否出现本次独立认证行、日志采集延迟、CMS 权限和出站端点。不要放宽到其他副本的日志 |
| 节点已认证，业务进程拿不到 SVID | 检查套接字访问权、注册条目的父 ID、进程 UID 及条目同步。实例重建后，按旧 Agent ID 绑定的条目需要更新 |

更多配置项见 SPIRE 官方的 [Server 配置参考](https://spiffe.io/docs/latest/deploying/spire_server/)、[Agent 配置参考](https://spiffe.io/docs/latest/deploying/spire_agent/) 和 [工作负载注册指南](https://spiffe.io/docs/latest/deploying/registering/)。升级 SPIRE 版本时应使用对应版本的二进制重新校验配置。
