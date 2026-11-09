# API 参考文档

> 返回文档入口：[README.md](./README.md)

## 文档导航

- 上一篇：[ARCHITECTURE.md](./ARCHITECTURE.md)
- 下一篇：[CONFIGURATION.md](./CONFIGURATION.md)
- 入口索引：[README.md](./README.md)

## 认证与会话

### 1. Relay API 认证（聚合 Token）

支持以下方式携带 `ag-` 令牌：

```http
Authorization: Bearer ag-xxxxxxxx
x-api-key: ag-xxxxxxxx
x-goog-api-key: ag-xxxxxxxx
GET /v1beta/models/xxx?key=ag-xxxxxxxx
```

### 2. 管理 API 认证（Session 为主）

- 先调用 `POST /api/user/login` 登录，使用 Cookie Session 访问管理接口。
- 多数管理接口启用了 `NoTokenAuth`，不支持用户 Token。
- 仅少数未加 `NoTokenAuth` 的接口可用 `Authorization: Bearer <user-token>`（例如 `GET /api/dashboard`）。

## 响应格式

### Relay 接口

- 成功响应：上游透传。
- 失败响应：OpenAI 风格。

```json
{
  "error": {
    "message": "error detail",
    "type": "authentication_error",
    "code": "invalid_api_key"
  }
}
```

### 管理接口

```json
{
  "success": true,
  "message": "",
  "data": {}
}
```

## Relay API（`/v1*`）

| Method | Path | 说明 |
| --- | --- | --- |
| POST | `/v1/chat/completions` | Chat 补全 |
| POST | `/v1/completions` | Text 补全 |
| POST | `/v1/embeddings` | 向量生成 |
| POST | `/v1/images/generations` | 图片生成 |
| POST | `/v1/audio/speech` | 文本转语音 |
| POST | `/v1/audio/transcriptions` | 语音转文本 |
| POST | `/v1/moderations` | 内容审核 |
| POST | `/v1/rerank` | 重排序 |
| POST | `/v1/video/generations` | 视频生成 |
| POST | `/v1/responses` | OpenAI Responses |
| POST | `/v1/messages` | Anthropic 兼容 |
| POST | `/v1beta/models/*path` | Gemini 兼容 |
| GET | `/v1/models` | 获取可用模型 |
| GET | `/v1/models/:model` | 获取模型详情 |
| GET | `/dashboard/billing/subscription` | 兼容返回（模拟） |
| GET | `/dashboard/billing/usage` | 兼容返回（模拟） |

## 公共与登录相关 API（`/api`）

| Method | Path | 认证 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/status` | 无 | 系统状态 |
| GET | `/api/notice` | 无 | 公告 |
| GET | `/api/about` | 无 | 关于 |
| GET | `/api/verification` | 无 | 发送邮箱验证码（限流 + Turnstile） |
| GET | `/api/reset_password` | 无 | 发送密码重置邮件 |
| POST | `/api/user/reset` | 无 | 使用邮箱 token 重置密码 |
| POST | `/api/user/register` | 无 | 注册 |
| POST | `/api/user/login` | 无 | 登录并建立 Session |
| GET | `/api/user/logout` | 无 | 登出 |
| GET | `/api/oauth/github` | 无 | GitHub OAuth 回调 |
| GET | `/api/oauth/wechat` | 无 | 微信登录 |
| GET | `/api/oauth/wechat/bind` | UserAuth | 微信绑定 |
| GET | `/api/oauth/email/bind` | UserAuth | 邮箱绑定 |

## 用户与管理员 API

### 用户自助（Session，`UserAuth + NoTokenAuth`）

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/api/user/self` | 获取当前用户 |
| PUT | `/api/user/self` | 更新当前用户 |
| DELETE | `/api/user/self` | 删除当前用户 |
| GET | `/api/user/token` | 生成用户 Token |

### 管理员用户管理（Session，`AdminAuth + NoTokenAuth`）

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/api/user/` | 用户列表 |
| GET | `/api/user/search` | 用户搜索 |
| GET | `/api/user/:id` | 用户详情 |
| POST | `/api/user/` | 创建用户 |
| POST | `/api/user/manage` | 用户状态/角色管理 |
| PUT | `/api/user/` | 更新用户 |
| DELETE | `/api/user/:id` | 删除用户 |

### 系统选项（Session，`RootAuth + NoTokenAuth`）

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/api/option/` | 读取系统选项（隐藏 Secret/Token 字段） |
| GET | `/api/option/system` | 读取系统运行信息（数据库类型与 SQLite 路径） |
| PUT | `/api/option/` | 更新系统选项 |

通用系统选项（通过 `PUT /api/option/` 更新）：

| Key | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `HTTPProxy` | string | 空 | HTTP 代理地址（如 `http://127.0.0.1:7890`） |
| `HTTPSProxy` | string | 空 | HTTPS 代理地址（如 `http://127.0.0.1:7890`） |

路由策略相关系统选项（通过 `PUT /api/option/` 更新）：

| Key | 类型 | 默认值 | 取值范围 | 说明 |
| --- | --- | --- | --- | --- |
| `RoutingUsageWindowHours` | int | `24` | `1 ~ 720` | 计算 `recent_usage_cost_usd` 的统计窗口（小时） |
| `RoutingBaseWeightFactor` | float | `0.2` | `0 ~ 10` | 占比贡献中的基础占比系数 |
| `RoutingValueScoreFactor` | float | `0.8` | `0 ~ 10` | 占比贡献中的性价比系数 |
| `RoutingHealthAdjustmentEnabled` | bool | `true` | `true/false` | 是否启用按健康值优先选择模型 |
| `CooldownEnabled` | bool | `true` | `true/false` | 是否启用路由冷却（失败路由临时移出候选池）；其余冷却细项见下方说明 |

占比贡献公式：

- 基础贡献：`contribution = RoutingBaseWeightFactor + normalize(value_score) * RoutingValueScoreFactor`
- 若无有效 `value_score`，回退为等概率基础贡献
- 健康优选开启时，每个渠道模型按“当前整点小时内失败次数”计算健康值：初始 `0`，每失败 1 次减 `1`
- 先按健康值从高到低排序；健康值相同的路由再按 `contribution` 做加权随机不放回

路由冷却细项（无 Web UI，通过 `PUT /api/option/` 调整，读取逻辑见 `common/route_cooldown.go:LoadRouteCooldownConfig`）：

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `CooldownBaseSeconds` | `30` | 路由级冷却基数（秒） |
| `CooldownMultiplier` | `2` | 连续失败退避倍率 |
| `CooldownMaxSeconds` | `1800` | 路由级冷却上限（秒） |
| `CooldownDecayMinutes` | `10` | 每 N 分钟连续失败计数 -1 |
| `MinConsecutiveFailures` | `1` | 触发冷却所需的最少连续失败次数 |
| `FailureWindowSeconds` | `0` | 失败计数窗口，`0` 表示不重置 |
| `CooldownJitterRatio` | `0.1` | 冷却时长抖动比例 |
| `HalfOpenMaxInFlight` | `1` | 半开状态允许的并发探测数 |
| `UnsupportedModelTTLHours` | `24` | 模型不存在/无权限的冷却时长（小时） |
| `TokenCooldownBaseSeconds` | `600` | 令牌级冷却基数（秒） |
| `TokenCooldownMaxSeconds` | `7200` | 令牌级冷却上限（秒） |

## 全量配置备份 API（Session，`RootAuth + NoTokenAuth`）

导入接口额外要求 `SameOrigin`，防止跨站触发恢复。前端入口：设置 → 备份与恢复（仅 root 可见）。

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/api/backup/export` | 导出全量配置（`data` 为备份 envelope） |
| POST | `/api/backup/import` | 从备份 envelope 恢复全量配置 |

导出文件结构：

```json
{
  "format_version": 1,
  "app_version": "v0.0.1",
  "exported_at": 1762660000,
  "sections": {
    "users": [], "options": [], "providers": [], "provider_tokens": [],
    "aggregated_tokens": [], "model_routes": [], "system_prompts": [], "model_pricings": []
  },
  "counts": { "users": 0 }
}
```

- 覆盖 8 类配置表，包含 `options` 整表（不经过 `GetOptions` 的 `Token`/`Secret` 过滤）以及各表之间的 ID 绑定。
- **敏感凭据以明文导出**：用户 Token/密码 hash、供应商 `access_token`/`api_key`、上游 `sk_key`/`refresh_token`、聚合令牌 `key`、设置中的各类 Secret。备份文件需按密钥资产保管。
- 不包含 `usage_logs` / `llm_traces`，也不包含任何磁盘文件（`cpa/config.yaml`、CPA 认证文件、`cpa/gateway-instance-id`、`SESSION_SECRET`、TLS 私钥、`upload/`）。
- 导入采用全量替换语义：在一个事务中清空上述 8 张表再按备份原样写回，**原 ID 全部保留**（`model_routes` 通过 `provider_id`/`provider_token_id`/`system_prompt_id` 引用其它表，重分配 ID 会丢失绑定）。任一步失败整体回滚。
- 备份中若没有用户，或没有任何 `role=100` 的 root 用户，导入会被拒绝，避免恢复后无法登录。
- 请求体上限 64 MiB；`format_version` 不匹配的文件会被拒绝。恢复完成后会重新加载 `common.OptionMap` 内存缓存。

## Provider 相关 API（Session，`AdminAuth + NoTokenAuth`）

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/api/provider/` | 供应商列表 |
| GET | `/api/provider/export` | 导出供应商 |
| POST | `/api/provider/import` | 导入供应商 |
| GET | `/api/provider/:id` | 供应商详情 |
| POST | `/api/provider/` | 创建供应商 |
| PUT | `/api/provider/` | 更新供应商 |
| DELETE | `/api/provider/:id` | 删除供应商 |
| POST | `/api/provider/:id/sync` | 触发单供应商同步 |
| POST | `/api/provider/:id/checkin` | 手动签到 |
| GET | `/api/provider/:id/tokens` | 获取供应商 token 列表 |
| GET | `/api/provider/:id/pricing` | 获取供应商 pricing 缓存 |
| GET | `/api/provider/:id/model-alias-mapping` | 获取模型别名手动映射 |
| PUT | `/api/provider/:id/model-alias-mapping` | 更新模型别名手动映射 |
| GET | `/api/provider/status?base_url=...` | 获取上游 `/api/status`（用于系统名称） |
| POST | `/api/provider/:id/tokens` | 在上游创建 token 并回同步 |
| PUT | `/api/provider/token/:token_id` | 更新本地 token 字段 |
| DELETE | `/api/provider/token/:token_id` | 删除 token（先删上游再删本地） |

### 供应商列表

`GET /api/provider/`

参数：

- `p`：页码（从 0 起）

说明：

- 每页固定 50 条（前后端保持一致，如需调整修改 `common.ProviderItemsPerPage` 与前端常量）。

### 更新供应商

`PUT /api/provider/`

请求体示例：

```json
{
  "id": 1,
  "name": "Provider A",
  "base_url": "https://api.example.com",
  "provider_type": "full",
  "access_token": "sk-xxxx",
  "api_key": "",
  "user_id": 0,
  "status": 1,
  "priority": 0,
  "weight": 10,
  "checkin_enabled": true,
  "remark": "备注"
}
```

说明：
- `access_token` 为空或省略时不覆盖现有值。
- `provider_type` 支持 `full`（默认）与 `key_only`。
- `api_key` 为空或省略时不覆盖现有值；`key_only` 模式要求有可用的 `api_key`。
- `key_only` 模式不支持签到，`checkin_enabled` 会强制为 `false`。
- `checkin_enabled` 支持 `true/false`，可用于启用/禁用签到。

## 聚合 Token API（Session，`UserAuth + NoTokenAuth`）

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/api/agg-token/` | 当前用户聚合 token 列表 |
| POST | `/api/agg-token/` | 创建聚合 token |
| PUT | `/api/agg-token/` | 更新聚合 token |
| DELETE | `/api/agg-token/:id` | 删除聚合 token |

`POST /api/agg-token/` 成功后 `data` 直接返回完整令牌字符串（形如 `ag-xxxx`）。

## 路由管理 API（Session，`AdminAuth + NoTokenAuth`）

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/api/route/` | 路由列表（支持 `?model=`） |
| GET | `/api/route/overview` | 路由总览（支持 `model/provider_id/enabled_only`） |
| GET | `/api/route/models` | 已接入模型列表 |
| PUT | `/api/route/:id` | 更新单条路由状态（旧版 priority/weight 字段保留兼容但不影响路由） |
| POST | `/api/route/batch-update` | 批量更新路由 |
| POST | `/api/route/rebuild` | 触发全量路由重建 |
| POST | `/api/route/:id/reset` | 重置单条路由的健康度、失败数据与冷却状态 |

### 重置单条路由状态

`POST /api/route/:id/reset` 用于把一条路由从“冷却 / 半开 / 模型不支持”等不可用状态中拉回，可立即重新参与模型路由选择：

- 健康统计基线写入 `model_routes.health_reset_at`（Unix 秒），此前落在 `usage_logs` 中的成功/失败记录不再计入该路由的健康值与成功/失败数。
- 清空该路由的内存冷却状态：路由级冷却、连续失败计数、`unsupported` 模型记录。
- 同时清空该路由所属令牌的令牌级冷却（令牌冷却按令牌生效，会影响同令牌下的其它路由）。

返回示例：

```json
{
  "success": true,
  "message": "",
  "data": { "health_reset_at": 1793000000, "token_cooldown_cleared": true }
}
```

### 路由系统提示词绑定

`PUT /api/route/:id` 和 `POST /api/route/batch-update` 的更新对象支持可空字段 `system_prompt_id`：

- 省略 `system_prompt_id`：不修改现有绑定。
- `"system_prompt_id": null`：清除现有绑定。
- `"system_prompt_id": 12`：绑定 ID 为 `12` 的系统提示词。

绑定时，系统提示词必须存在，并且其 `model_name` 必须与路由的模型名称完全相同（区分大小写，不进行别名或模糊匹配）。单条更新示例：

```http
PUT /api/route/42
Content-Type: application/json
Cookie: session=<admin-session>

{"system_prompt_id":12}
```

批量更新示例：

```http
POST /api/route/batch-update
Content-Type: application/json
Cookie: session=<admin-session>

{"items":[{"id":42,"system_prompt_id":12},{"id":43,"system_prompt_id":null}]}
```

### 系统提示词 API（Session，`AdminAuth + NoTokenAuth`）

这些接口仅供管理员使用，需要管理员 Session Cookie，不接受用户 Token 代替 Session。

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/api/system-prompt/` | 列出系统提示词；支持 `model` 和 `keyword` 筛选 |
| POST | `/api/system-prompt/` | 创建系统提示词 |
| PUT | `/api/system-prompt/:id` | 更新系统提示词 |
| DELETE | `/api/system-prompt/:id` | 删除未被引用的系统提示词 |
| DELETE | `/api/system-prompt/:id?unbind=true` | 原子清除所有路由引用后删除系统提示词 |

`GET /api/system-prompt/` 的 `model` 参数按 `model_name` 精确筛选；`keyword` 参数在名称中进行包含匹配。两个参数可以同时使用。列表项中的 `route_count` 表示引用该提示词的路由数。

创建或更新请求体：

```json
{
  "name": "Production assistant",
  "model_name": "gpt-4o",
  "content": "Answer concisely and cite uncertainty."
}
```

创建成功响应示例：

```json
{
  "success": true,
  "message": "",
  "data": {
    "id": 12,
    "name": "Production assistant",
    "model_name": "gpt-4o",
    "content": "Answer concisely and cite uncertainty.",
    "created_at": 1784073600,
    "updated_at": 1784073600,
    "route_count": 0
  }
}
```

筛选和列表响应示例：

```http
GET /api/system-prompt/?model=gpt-4o&keyword=Production
Cookie: session=<admin-session>
```

```json
{
  "success": true,
  "message": "",
  "data": [
    {
      "id": 12,
      "name": "Production assistant",
      "model_name": "gpt-4o",
      "content": "Answer concisely and cite uncertainty.",
      "created_at": 1784073600,
      "updated_at": 1784073600,
      "route_count": 2
    }
  ]
}
```

更新使用路径中的 `:id`，请求体中的 `id`（如存在）不会选择其他记录。成功响应的 `data` 是更新后的系统提示词。

删除被路由引用的提示词时，普通 `DELETE` 不会修改数据，并返回引用数：

```json
{
  "success": false,
  "message": "system prompt is in use",
  "data": {"route_count": 2}
}
```

只有显式传递 `unbind=true` 才会在同一事务中清除引用并删除提示词；成功响应中的 `unbound` 是被清除的路由绑定数：

```json
{
  "success": true,
  "message": "",
  "data": {"unbound": 2}
}
```

业务错误使用 HTTP 200 和 `success: false`。客户端可以依赖以下稳定的 `message`：

| `message` | 场景 |
| --- | --- |
| `invalid system prompt parameters` | 请求体不是有效 JSON 或字段类型错误 |
| `invalid system prompt ID` | 路径 ID 不是正整数 |
| `system prompt name, model name, and content are required` | 必填内容为空 |
| `system prompt name already exists for this model` | 同一模型下名称重复 |
| `system prompt not found` | 记录不存在 |
| `system prompt is in use` | 删除仍被引用的提示词 |
| `system prompt model does not match bound route model` | 更新会使已绑定路由的模型不再匹配 |
| `system prompt operation failed` | 未公开内部细节的服务端错误 |

### Relay 注入行为

路由绑定的系统提示词只应用于路径和方法完全匹配的 `POST /v1/chat/completions`。网关会**替换**客户端的所有 `system` 消息：先移除 `messages` 中全部 `role` 为 `system` 的消息（忽略大小写），再将绑定的系统提示词作为唯一一条 `system` 消息置于 `messages` 首位；其余消息保持原有内容和相对顺序，其他顶层字段不变。这样上游始终只收到一条 `system` 消息。未绑定路由以及其他方法或路径（包括相似路径和其他 Relay 协议）保持原有转发行为不变。

## 日志与统计 API

### 日志查询（Session）

| Method | Path | 认证 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/log/self` | UserAuth + NoTokenAuth | 当前用户日志 |
| GET | `/api/log/` | AdminAuth + NoTokenAuth | 全部日志 |

日志查询支持参数：

- `p`：页码（从 0 起）
- `page_size`：每页条数
- `keyword`：关键词（匹配模型/供应商/request_id/error/client_ip）
- `provider`：供应商名称精确筛选
- `status`：`all` / `success` / `error`
- `view`：`all` / `error`

### 仪表盘

| Method | Path | 认证 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/dashboard` | AdminAuth | 聚合统计（请求量/成功率/模型排行/趋势） |

## 常见请求示例

### 1. 登录

```bash
curl -X POST http://localhost:3030/api/user/login \
  -H "Content-Type: application/json" \
  -d '{"username":"root","password":"123456"}'
```

### 2. 创建聚合 Token（需带登录 Cookie）

```bash
curl -X POST http://localhost:3030/api/agg-token/ \
  -H "Content-Type: application/json" \
  -b 'session=<your-session-cookie>' \
  -d '{"name":"demo","expired_time":-1}'
```

### 3. 触发供应商同步（需管理员 Session）

```bash
curl -X POST http://localhost:3030/api/provider/1/sync \
  -b 'session=<your-session-cookie>'
```

### 4. Relay 调用

```bash
curl http://localhost:3030/v1/chat/completions \
  -H "Authorization: Bearer ag-your-token" \
  -H "Content-Type: application/json" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}'
```

## Relay 常见错误码

| HTTP | type | code | 说明 |
| --- | --- | --- | --- |
| 401 | `authentication_error` | `invalid_api_key` | 聚合 token 缺失/无效/过期 |
| 403 | `permission_error` | `ip_not_allowed` | IP 不在白名单 |
| 403 | `permission_error` | `model_not_allowed` | 模型不在白名单 |
| 503 | `server_error` | `service_unavailable` | 无可用路由或上游不可用 |
| 502 | `server_error` | - | 上游请求失败 |

## 相关文档

- 架构说明：[ARCHITECTURE.md](./ARCHITECTURE.md)
- 开发指南：[DEVELOPMENT.md](./DEVELOPMENT.md)
- 配置说明：[CONFIGURATION.md](./CONFIGURATION.md)
- 模型别名专题：[model-alias-manual-mapping.md](./model-alias-manual-mapping.md)
