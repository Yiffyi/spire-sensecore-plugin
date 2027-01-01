# SPIRE SenseCore NodeAttestor

面向 SenseCore ACP 和 CCI 的 SPIRE 外部节点认证插件。项目基于 SPIRE Plugin SDK v1.17.0 的 [Agent 模板](https://github.com/spiffe/spire-plugin-sdk/tree/v1.17.0/templates/agent/nodeattestor) 和 [Server 模板](https://github.com/spiffe/spire-plugin-sdk/tree/v1.17.0/templates/server/nodeattestor)。

**当前仅供开发和加载验证。** 两端均已注册 NodeAttestor v1 和 Config v1 服务，支持空的 `plugin_data`。配置成功后，认证 RPC 返回 `Unimplemented`，不会签发节点身份。尚未接入 SenseCore API 或实现日志挑战，无需提供 AK/SK。

| 运行环境 | 可执行入口 | 插件实现 | 认证 RPC |
| --- | --- | --- | --- |
| 任务容器中的 SPIRE Agent | [spire-agent-sensecore](cmd/spire-agent-sensecore) | [Agent 插件](internal/agent/nodeattestor) | `AidAttestation` |
| 独立部署的 SPIRE Server | [spire-server-sensecore](cmd/spire-server-sensecore) | [Server 插件](internal/server/nodeattestor) | `Attest` |

## 构建和测试

模块最低要求 Go 1.27.5。在仓库根目录执行以下命令。

```sh
go build -o bin/ ./cmd/...
go test ./...
go vet ./...
```

测试使用 SDK 的 `plugintest` 启动插件，通过 gRPC 配置并调用两端的认证接口。测试不访问集群，无法验证 ACP 或 CCI 的真实认证流程。

## 在 SPIRE 中加载

由 SPIRE 启动对应的插件进程。将两端的二进制分别部署到可信位置，把下面的配置块放入各自已有的 `plugins` 块中，按部署位置修改 `plugin_cmd`。两端保持相同的插件名 `sensecore`。

### Agent

Agent 只启用一个 NodeAttestor。用以下配置替换原有的 NodeAttestor，并保留原有的信任根和其他必要插件配置。

```hcl
NodeAttestor "sensecore" {
    plugin_cmd = "/opt/spire/bin/spire-agent-sensecore"
    plugin_data {}
}
```

### Server

```hcl
NodeAttestor "sensecore" {
    plugin_cmd = "/opt/spire/bin/spire-server-sensecore"
    plugin_data {}
}
```

可在可信构建环境中运行 `sha256sum bin/spire-*-sensecore`，把每个二进制对应的十六进制摘要写入各自的 `plugin_checksum` 字段。插件二进制与配置应避免放在其他用户可修改的共享卷上。
