# SPIRE SenseCore NodeAttestor

这对 SPIRE 外部插件为 SenseCore ACP 和 CCI 中的 Linux 容器提供节点认证。每个目标容器运行一个 SPIRE Agent。独立的 SPIRE Server 持有只读查询凭据，验证任务归属、运行实例和本次日志挑战，向 SPIRE 返回 Agent SPIFFE ID 及节点选择器。业务身份授权由 SPIRE 注册条目决定。

## 部署前提

- 信任集群控制面、宿主机和 SPIRE Server。将插件、配置和 Agent 的公开信任根置于使用者可验证完整性的位置。任务创建者负责检查镜像、命令、依赖和业务程序。不要从其他用户可修改的共享卷直接执行未经验证的代码。
- **目标容器的日志必须具备可靠的写入来源。** 认证记录可以公开读取。如果外部请求能让业务程序逐字输出有效的认证行，或不受信任的进程能访问目标输出管道，该部署不适合此认证方式。共享 PID 命名空间的同组进程也要考虑在内。
- Agent 需要访问 Linux procfs，能唯一识别与自身同 cgroup、父 PID 为 0 的容器入口进程，并有权限打开它的标准输出管道。PID 1 可能属于 Pod 的 `pause`。文件、终端和空设备均不作为日志管道使用。
- Agent 必须能主动连接 Server。只向 Server 提供 `SENSECORE_AK` 和 `SENSECORE_SK` 环境变量。服务账号需能查询目标工作空间的 ACP 任务与 Worker、CCI 应用与实例、资源管理目录和租户监控空间，并能获取 CMS 实时日志令牌和读取日志。不要按服务账号自身创建的任务筛选。

## 构建

在 Linux 上用 Go 1.27.5 或更高版本执行以下命令。两个入口分别基于 SPIRE Plugin SDK v1.17.0 的 [Agent 模板](https://github.com/spiffe/spire-plugin-sdk/tree/v1.17.0/templates/agent/nodeattestor) 和 [Server 模板](https://github.com/spiffe/spire-plugin-sdk/tree/v1.17.0/templates/server/nodeattestor)。

```sh
go test ./...
go vet ./...
go build -o bin/ ./cmd/...
sha256sum bin/spire-*-sensecore
```

由 SPIRE 启动插件进程。分别将两个二进制安装到相应主机的可信目录。在现有 `plugins` 块中加入以下配置，修改路径和示例资源名。两端统一使用 `sensecore` 作为插件名。可以在 `plugin_cmd` 同级设置 `plugin_checksum`，填写对应构建产物的 SHA-256 十六进制摘要。

## Server 配置

```hcl
NodeAttestor "sensecore" {
    plugin_cmd = "/opt/spire/bin/spire-server-sensecore"
    plugin_data {
        subscription   = "example-subscription"
        resource_group = "default"
        zone           = "cn-sh-01z"
        timeout        = "60s"
    }
}
```

一个 Server 插件配置限定一个订阅、资源组和可用区。前三项必填。当前支持形如 `cn-sh-01z` 的可用区，去掉末尾的 `z` 得到地域名。CMS 日志端点须为同地域的 `monitor-data.<地域名><可用区字母>.sensecoreapi.cn`。`timeout` 是单次认证的总时限，默认 60 秒，仍受 SPIRE 上层调用时限限制。启动 Server 前应通过受保护的服务环境注入凭据。查询目标由服务端确定，Agent 没有指定 API 地址的能力。

## Agent 配置

替换原有 NodeAttestor 和 KeyManager，保留工作负载认证等其他插件。在 Agent 主配置中通过 `trust_bundle_path` 提供可信的 SPIRE 信任根。使用内存 KeyManager，避免把私钥保存在共享卷或能被镜像快照读取的容器存储上。Agent 数据目录和 Workload API 套接字也应放在容器私有位置。

```hcl
KeyManager "memory" {
    plugin_data {}
}

NodeAttestor "sensecore" {
    plugin_cmd = "/opt/spire/bin/spire-agent-sensecore"
    plugin_data {
        workspace = "team"
        container = "worker"
    }
}
```

| 定位字段 | ACP | CCI | 省略时的行为 |
| --- | --- | --- | --- |
| `platform` | `acp` | `cci` | `ECP_APP_NAME` 非空时推断为 CCI，否则 `SENSECORE_JOB_NAME` 或 `ECP_JOB_NAME` 非空时推断为 ACP |
| `workspace` | 工作空间名 | 工作空间名 | 读取 `WORKSPACE_NAME` |
| `task` | Job 名称 | App 名称 | ACP 优先读取 `SENSECORE_JOB_NAME`，为空时读取 `ECP_JOB_NAME`。CCI 读取 `ECP_APP_NAME` |
| `instance` | Worker 名称 | 实例名 | 优先读取 `POD_NAME`，否则取系统主机名 |
| `container` | Worker 内的容器名 | 实例内的主容器名 | 只有一个候选容器时由 Server 确定 |

显式配置优先。插件从与自身同 cgroup、父 PID 为 0 的唯一入口进程的 `/proc/<pid>/environ` 读取上表中的定位变量。Web Terminal 无需继承或导出这些变量。共享 PID 命名空间内的 PID 1 可能属于其他容器。若 Agent 无权读取入口进程的环境，请显式设置 `platform`、`workspace`、`task` 和 `instance`。写入挑战仍需访问该入口进程的标准输出。

上例通过 [ACP 自动注入的任务名](https://www.sensecore.cn/help/docs/cloud-foundation/compute/acp/acpUserGuide/acpEnvironmentVariable) 同时确定平台和任务。若三个名称变量均为空，请显式设置 `platform` 和 `task`。若变量值与平台资源名称不一致，请显式设置 `task`。

请用平台资源名称，避免使用展示名或把 `POD_ID` 当作实例 UID。对于提供上述环境变量的单主容器 CCI 应用，Agent 的 `plugin_data` 可以为空。多容器场景应显式设置 `container`。

## 认证与授权

1. Agent 通过 SPIRE 的认证流发送公开的定位字段。Server 查询资源详情和实例列表，检查父资源路径、归属、运行状态及容器成员关系，排除不明确的匹配。
2. Server 生成本次会话的 32 字节随机挑战。Agent 将以 `spire-sensecore-v1` 开头的完整认证行写入容器入口的标准输出，然后在同一认证流中回应。
3. Server 按工作空间、平台、任务名称及 UID、实例名和容器名读取日志。必须匹配本次完整记录，单独回应挑战无法完成认证。Server 再次查询原目标，检查创建者、UID、运行信息及下表中的任务属性是否一致。
4. 认证通过后，SPIRE 为该 Agent 签发身份。同一实例内的同名容器重启时需要重新证明，可沿用 Agent ID。重建实例或更换容器名会改变 ID。

Agent ID 格式为

```text
spiffe://<trust-domain>/spire/agent/sensecore/<subscription>/<resource_group>/<zone>/<platform>/<workspace>/<task_uid>/<instance_uid>/<container>
```

ID 和节点选择器中的 `zone` 均取自任务资源池。例如，查询范围为 `cn-sh-01z`、资源池可用区为 `cn-sh-01g` 时，ID 路径包含 `/cn-sh-01g/`，选择器为 `sensecore:zone:cn-sh-01g`。缺少资源池可用区时，认证失败。升级后请按新的 ID 和可用区检查注册条目。

节点选择器使用 `sensecore:<键>:<值>`。例如 `sensecore:platform:cci`。注册条目应结合创建者 ID、作用域和业务所需属性授权，避免仅按用户名或公开任务名授权。

| 键 | 来源 |
| --- | --- |
| `subscription`、`resource_group` | Server 配置的查询范围 |
| `zone` | `resource_pool.available_zone`。[ACP Job API](https://www.sensecore.cn/help/docs/API/acp/training-job-service-get-training-job) 使用 `resource_pool.zone` |
| `platform`、`workspace` | 通过平台资源路径核实的类型和工作空间 |
| `creator_id`、`creator_name` | Job 或 App 的 `ownership.user_id`、`ownership.user_name` |
| `task_name` | Job 或 App 的资源名 `name` |
| `task_uid` | Job UID 或 App UID |
| `instance_uid` | Worker UID 或 CCI Instance UID |
| `container` | 运行实例的目标容器名 |
| `image_path` | ACP Worker 角色或 [CCI 应用模板](https://www.sensecore.cn/help/docs/API/cci/app-service-get-app) 中目标容器的 `image_path` |
| `quota_type` | 任务的 `scheduling.quota_type` |
| `resource_spec` | ACP Worker 的 `resource_spec[].name` 或 CCI 的 `template.resource_spec.name`。ACP 有多个规格时按 Worker 容器的 limits 和 requests 唯一匹配 |
| `task_create_time`、`task_update_time` | 任务的 `create_time`、`update_time`，按 UTC RFC3339Nano 格式输出 |
| `command_sha256` | ACP Worker 的 `startup_script` 或 CCI 模板中目标容器的 `command` |
| `env_sha256` | ACP Job 的 `env` 或 CCI 模板中目标容器的 `env` |

两个摘要均使用 SHA-256，输出小写十六进制。摘要对应认证时平台返回的配置，包含 API 可能做出的脱敏处理，无法证明实际运行的程序或进程环境。

- `command_sha256` 对 ACP 脚本取 API 解码后的 UTF-8 原文，保留空白和换行。CCI 命令取 Go `encoding/json.Marshal` 生成的紧凑 JSON 数组，保留数组顺序，使用默认 HTML 转义。缺失或为空的命令数组按 `[]` 计算。
- `env_sha256` 按 API 数组顺序将每项写为 `KEY=VALUE`，ACP 取 `key`，CCI 取 `name`，两者均取 `value`。仅在相邻项之间插入一个 LF（`\n`），再对 UTF-8 字节计算摘要。保留重复键、空值和原始空白，忽略其他字段。缺失或为空的数组按空字节串计算。值内的换行原样保留，因此含多行值时该摘要无法唯一标识条目边界。

可用以下命令复算两项环境变量的摘要。

```sh
printf '%s\n%s' 'KEY1=VALUE1' 'KEY2=VALUE2' | sha256sum
```

## 验证和限制

默认 Go 测试不访问集群。要在有只读凭据的可信环境中测试跨会话回应和缺失日志的拒绝行为，使用以下命令，将示例字段替换为同一运行容器的实际信息。测试会查询资源及日志，不向容器写入内容。

```sh
SENSECORE_TEST_SCOPE='subscription = "example-subscription" resource_group = "default" zone = "cn-sh-01z"' \
SENSECORE_TEST_HINT='{"platform":"cci","workspace":"team","task":"example-app","instance":"example-instance","container":"main"}' \
go test -count=1 -run '^TestLiveProofRequired$' ./internal/server/nodeattestor
```

端到端验收需在受控任务中运行 Agent 和 Server。用 `spire-server agent list -attestationType sensecore` 查询注册结果，再用 `spire-server agent show -spiffeID <Agent-ID>` 对照平台检查选择器。为非默认套接字追加 `-socketPath`。用不存在的容器名验证拒绝路径，再恢复配置并重启 Agent，确认必须出现新的认证记录。

CCI 可以比较实例和容器的启动时间、重启次数及实例修订信息。ACP 的 Worker 接口提供运行阶段、容器列表、创建和更新时间，未提供每个容器的重启计数。日志按实例名过滤，实际部署需确认平台能隔离同名重建和不同副本的输出。插件不能识别平台未反映的运行变化，也不证明镜像或进程完整性。
