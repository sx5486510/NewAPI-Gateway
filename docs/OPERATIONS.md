# 运维手册

> 返回文档入口：[README.md](./README.md)

## 文档导航

- 上一篇：[DEPLOYMENT.md](./DEPLOYMENT.md)
- 下一篇：[FAQ.md](./FAQ.md)
- 接口索引：[API_REFERENCE.md](./API_REFERENCE.md)

## 日常巡检清单

1. 登录后台检查 `Dashboard` 请求量、失败率、耗时趋势。
2. 检查供应商列表中的余额更新时间与同步状态。
3. 抽查 `Routes` 页面，确认关键模型存在可用路由。
4. 检查日志中是否有持续 `upstream request failed` 或 `service_unavailable`。

## 关键运维动作

### 手动同步单个供应商

- 后台：`供应商 -> 同步`
- API：`POST /api/provider/:id/sync`

### 手动签到

- 后台：`供应商 -> 签到`
- API：`POST /api/provider/:id/checkin`

### 自动签到策略

- 调度时间：每天本地时间 `00:05` 触发自动签到任务。
- 启动补跑：服务启动后立即补跑一次自动签到。
- 当日短路：若供应商 `last_checkin_at` 已是当天，则自动签到任务跳过该供应商。

### 全量重建路由

- API：`POST /api/route/rebuild`
- 适用场景：大量变更 token 分组、模型定价或供应商信息后。

## 故障排查

### 现象：Relay 返回 401 invalid_api_key

排查步骤：

1. 确认请求头是否带 `ag-` 聚合 token。
2. 检查聚合 token 是否禁用或过期。
3. 检查调用 IP 是否在 `allow_ips` 白名单内。

### 现象：Relay 返回 403 model_not_allowed

排查步骤：

1. 检查聚合 token 的 `model_limits_enabled`。
2. 确认请求 `model` 是否在白名单。

### 现象：Relay 返回 503 service_unavailable

排查步骤：

1. 检查目标模型在 `model_routes` 是否存在并启用。
2. 触发供应商同步与路由重建。
3. 检查上游网络、上游 token 可用性。

### 现象：流式响应卡住

排查步骤：

1. 确认上游接口本身支持 SSE。
2. 确认反向代理关闭了响应缓冲（`proxy_buffering off`）。
3. 检查网络层超时配置（`proxy_read_timeout`）。

## 数据备份与恢复

### SQLite

备份：

```bash
cp gateway-aggregator.db gateway-aggregator.db.bak.$(date +%Y%m%d%H%M%S)
```

恢复：

```bash
cp gateway-aggregator.db.bak.<timestamp> gateway-aggregator.db
```

建议在服务停止或低峰时执行，避免并发写入冲突。

### MySQL / PostgreSQL

按各自标准工具进行逻辑备份（`mysqldump` / `pg_dump`）。

### 全量配置导出 / 恢复（Web 界面）

设置 → 备份与恢复（仅 root 可见）提供跨数据库驱动的逻辑备份，与上面的整库备份互补：

- 导出用户、系统设置、供应商、上游令牌、聚合令牌、模型路由、系统提示词、模型定价共 8 类配置，生成单个带版本号的 JSON 文件。
- 恢复会**全量替换**这 8 类配置（备份之后新增的数据会丢失），在单个事务内完成，失败整体回滚；原 ID 保留，路由与提示词的绑定不会散。
- **备份文件含明文凭据**，请离线加密保管，不要放进仓库或公开存储。
- 不包含调用日志、LLM Trace、CPA 磁盘配置与认证文件、`SESSION_SECRET`、TLS 私钥、上传文件。这些资产需要单独备份：CPA 相关文件在 `cpa/` 与 `auth-dir` 目录，会话密钥在部署侧 `.session_secret`（`deploy-on-centos.sh` 生成），TLS 私钥为 `server.key`。
- 恢复成功后建议刷新页面；若备份中的 root 密码与当前不同，需要重新登录。涉及 CPA 配置时还需重启 CPA 服务。

接口细节见 [API_REFERENCE.md](./API_REFERENCE.md)。

## 安全建议

1. 首次登录后立即修改 `root` 密码。
2. 为聚合 token 启用模型白名单与 IP 白名单。
3. 定期轮换上游 `access_token` 与 `provider_tokens`。
4. 生产环境固定 `SESSION_SECRET`，避免会话漂移。
5. 排障完成后关闭 `DEBUG_PROXY_AUTH`。

## 相关文档

- 部署指南：[DEPLOYMENT.md](./DEPLOYMENT.md)
- 配置说明：[CONFIGURATION.md](./CONFIGURATION.md)
- 常见问题：[FAQ.md](./FAQ.md)
- API 参考：[API_REFERENCE.md](./API_REFERENCE.md)
