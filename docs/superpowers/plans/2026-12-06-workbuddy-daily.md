# WorkBuddy-Daily 接入计划

目标是按已确认的修订稿仅暴露整轮运行。Go 管理进程、账号和历史，Python 原生主流程执行所有业务，console 代理经过认证的页面请求。

- [x] 快照和发布资源。先测试摘要错误、UTC 分钟换算和依赖缺失。在 extensions/third_party/workbuddy_daily 锁定原始文件，overlay 生成 scheduler/daily_times.json，打包脚本及离线依赖。
- [x] 上游接口。先用模拟传输测试国内和国际主流程。补丁 0015 连接标准输入账号和逐账号 JSON 结果，关闭凭据文件、设备访问、跨会话操作和推送，强制 TLS。
- [x] core。先测试单一任务目录、开关重启和无效状态。补丁 0016 停止原排程；现有运行器按分钟触发。通过管道传入短期令牌，校验事件、保留旧历史。桥接 POST tasks/workbuddy_daily/enabled 接受布尔值 enabled。
- [x] 控制台。先测试风险确认、禁用和错误状态。沿用会话、CSRF、取消、幂等运行和详情，展示 times、进度与结果。浏览器隔离预览。
- [x] 联合验收。检查 Python、Go race/vet、Node、Compose 和实际隔离容器。确保零真实业务请求，记录平台实测范围。
