# API 接入与模型能力测试

[返回 README](../README.md#api-调用与范围) · [国内 21 个模型普通与流式实测](superpowers/verification/2026-12-18-cn-models.md) · [各模型支持情况](superpowers/verification/all-model-capability-table-20261011.md)

**我常用的 AI 工具能接入吗？**

先看它是否支持自定义服务地址，以及所需功能是否与下表匹配。工具由客户端执行，模型是否调用工具、理解媒体或返回推理内容取决于所选模型与上游。接口名称不代表完整 OpenAI、Anthropic 或 Claude Code 兼容；更多客户端的接入效果欢迎反馈实测结果。

## API 调用与范围

OpenAI SDK 的 Base URL 使用 `http://127.0.0.1:7863/v1`；Anthropic SDK 使用站点根地址 `http://127.0.0.1:7863`。使用 `/v1/models` 返回的完整模型 ID；curl 示例见 [README](../README.md#api-调用与范围)。

国内账号授权完成后，控制台会自动读取模型目录，无需再点刷新。后续对话可以直接使用已获得的模型 ID。控制台与公共 `/v1/models` 共享国内目录。首次成功后按账号、签发域和租户缓存到服务数据目录。同一账号刷新页面、续期、重新授权或重启服务时复用现有目录。账号暂时限流时仍可读取已缓存的目录，对话须等待冷却结束。移除账号会清理对应缓存。若磁盘写入失败，本次运行仍可使用内存缓存。首次获取失败时显示内置候选，5 分钟后可重试。模型是否可调用以实际对话为准。

国内聊天在输出前遇到上游网关 401 时，服务会核对账号资料。若资料接口也明确拒绝当前访问令牌，且本次调用尚未续期，服务会尝试续期一次。新凭据保存成功后重试一次对话。已开始输出的请求不会重放。

上游返回业务码 `14003` 时，只有本次使用的账号和模型组合进入冷却。同一账号可以立即切换到其他模型。当前请求不会自动换号重试，新请求仍可使用其他可用账号。`/v1/chat/completions` 返回 HTTP 429、错误码 `model_busy` 和 `Retry-After`（剩余秒数）。冷却时长优先取上游 `Retry-After`，其次取响应体中的 `retry_after` 秒数，均无效时默认 2 分钟，受服务端软限流时长上限约束。

对于 Chat Completions，`502 upstream_auth_rejected` 表示上游网关拒绝认证，`502 upstream_reauth_required` 表示续期也被拒绝，请在账号管理中重新授权同一账号。`500 credential_save_failed` 表示新凭据未能保存，请先检查账号目录写入权限。本地 API Key 错误仍返回 401。

| 端点                                              | 当前能力与限制                                                                                                                                                                                                      |
| ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /v1/models`、`POST /v1/chat/completions` | 现有模型列表、对话和 SSE 流式调用                                                                                                                                                                                   |
| `POST /v1/responses`                            | 无状态创建；文本/完整历史、function/custom 工具及结果回填、库可转换的图片/内联文件、明文 reasoning summary、JSON/SSE；`text.format` JSON 模式/JSON Schema 传递至上游，不校验或修复生成结果                        |
| `POST /v1/messages`（Beta）                     | 文本/历史、模型自主选择的工具及结果回填、HTTP(S) 图片或 PNG/JPEG/GIF/WebP base64、内联 text/plain 或 base64 PDF、无签名明文 thinking、JSON/SSE；`thinking.budget_tokens` 转为 effort，不能保证精确推理 token 预算 |

内联文件解析支持有界的 base64 text/JSON/PDF；不下载远程文件 URL。Claude 工具参数实时传送；工具开始后穿插的文本/思考会暂存到参数完整，再按顺序输出，避免丢失后续工具片段。

Responses 不提供 response 存储/检索/删除、后台执行、WebSocket 或 Files API。`previous_response_id`、`conversation`、模板 `prompt`、`context_management`、`store:true`、`background:true` 返回 400；多轮请发送完整历史。文件仓库引用、加密推理及无法转换的关键字段也会明确拒绝。

Messages 支持 `x-api-key: <API Key>` 或 `Authorization: Bearer <API Key>`，两种认证都可搭配 `anthropic-version: 2023-06-01` 或 `2026-10-21`。请只发送一个版本头。重复认证头、无效密钥或两种认证使用不同密钥会返回 401。版本头缺失、重复或值不受支持会返回 400。

`2026-10-21` 不接受 `temperature`、`top_p`、`top_k` 和 assistant 消息中的 document 块。两个版本均不接受 `anthropic-beta`、查询参数或压缩请求体。显式 `tool_choice`、工具 `strict`/服务端工具字段、cache/citations 元数据、非空 thinking 签名/redacted thinking、`thinking.display`、`output_format` 及服务端状态字段返回带路径的 400；`output_config` 仅支持 effort。`tool_result.is_error: true` 在对应工具消息正文前加上 `Tool execution failed.`，保留调用 ID 和错误详情。工具 input_schema 会传递，但 Messages 不提供 schema 输出约束。未知用量保持 `null`，不会估算或补零。

## 逐项测试模型能力

以下命令均从仓库根目录执行。

`scripts/probe_model_capabilities.py` 使用 Python 标准库，按模型名称和 `/v1/models` 中的完整 ID 测试 Responses / Messages。它会发起真实请求并消耗额度；串行运行、不自动重试、不实际执行工具。先将 API Key 放入当前终端的 `WB2A_API_KEY` 环境变量，再执行：

```bash
python scripts/probe_model_capabilities.py \
  --base-url http://127.0.0.1:7863/v1 \
  --model "DeepSeek=cn:deepseek-v4.1-flash" \
  --model "GLM=cn:glm-5.3" \
  --output docs/superpowers/verification/my-model-probe.json
```

国际区也复用此脚本，例如 `--model "GPT=global:gpt-5.6-sol"`；需要已登录对应国际账号。测试时使用 `/v1/models` 返回的完整 ID，保留国内 `cn:` 与国际 `global:` 前缀，避免混淆同名模型。

也可用 `--key-file 路径` 读取包含 `api_key` 的本地 JSON，密钥不会写进报告。`--output` 必须使用 `.json` 扩展名，结果同时保存 JSON 请求/响应证据与同名 Markdown 表格；任一报告已存在时默认拒绝覆盖，显式 `--overwrite` 才可覆盖两者。`--checks text stream history tools schema image inline_file` 可选择测试项，`--timeout` 和 `--max-output-tokens` 控制单次请求预算。PowerShell 可将示例写在一行执行。

文本基线未通过（包括完成但输出为空或标记不匹配）时会跳过该协议的后续调用，并用原 Chat 接口对每个模型最多做一次诊断，区分入口故障和模型可用性。`pass` / `fail` 是该用例的断言结果，`error` 表示 HTTP/传输/解析错误或 SSE 错误事件，`not_observed` 表示未观察到，不能直接推断“不支持”；`skipped` 会附原因。Schema 用例以冲突提示检查约束是否实际生效，一次通过也不保证严格遵守。Messages 的输出 Schema 当前由网关明确不支持，脚本标记跳过，不归因于模型。出现 `fail` 或 `error` 时脚本退出码为 1。
