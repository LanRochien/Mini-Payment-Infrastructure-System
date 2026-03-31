# MiniFinance

一个用于演示支付、冻结、结算与幂等能力的资金系统（Go + Gin）。

## 1. 快速启动

### 1.1 启动后端服务

```powershell
go mod tidy
go run ./cmd/server
```

默认监听地址：`http://localhost:8080`

可选：使用 `.env.example` 里的参数配置环境变量（如 `STORE_BACKEND`、`MYSQL_DSN`、`REDIS_ADDR`）。

### 1.2 验证服务可用

```powershell
Invoke-WebRequest -UseBasicParsing http://localhost:8080/health
```

### 1.3 打开前端页面

浏览器访问：`http://localhost:8080/frontend/`

### 1.4 接入 MySQL + Redis + MQ（RabbitMQ）

一键启动基础设施并使用三件套运行后端：

```powershell
.\scripts\start_full_stack.cmd
```

该命令会执行：
- `docker compose up -d mysql redis rabbitmq`
- 设置运行环境变量：`STORE_BACKEND=mysql`、`REDIS_ADDR`、`ENABLE_RABBITMQ=true`
- 启动后端：`go run ./cmd/server`

默认连接参数：
- MySQL: `127.0.0.1:3307`（库名 `minifinance`，账号 `app/app`）
- Redis: `127.0.0.1:6379`
- RabbitMQ: `127.0.0.1:5672`（管理台 `http://127.0.0.1:15672`）

如需自定义参数：

```powershell
.\scripts\start_full_stack.cmd -MySQLDsn "app:app@tcp(127.0.0.1:3307)/minifinance?charset=utf8mb4&parseTime=True&loc=Local" -RedisAddr "127.0.0.1:6379" -RabbitUrl "amqp://guest:guest@127.0.0.1:5672/"
```

---

## 2. 压测（一键执行 + 自动报告）

### 2.1 一键压测（推荐）

确保服务已启动后，直接执行：

```powershell
.\scripts\run_stress_test.cmd
```

该命令会自动调用 `scripts/load_test.ps1`，并在压测完成后自动生成报告。

### 2.2 自定义压测参数

```powershell
.\scripts\run_stress_test.cmd -BaseUrl http://127.0.0.1:8080 -TotalRequests 1000 -Concurrency 100 -Amount 100
```

### 2.2.1 梯度压测（按规划推荐）

按并发阶梯自动执行（默认：`50 -> 100 -> 200 -> 500`，每轮 300 秒）：

```powershell
.\scripts\run_gradient_stress.cmd
```

自定义并发阶梯与轮次时长：

```powershell
.\scripts\run_gradient_stress.cmd -Concurrencies 50,100,200,500 -DurationSecondsPerRound 300
```

该脚本会自动：
- 逐轮执行压测（baseline -> load -> stress）
- 每轮生成单独报告
- 汇总生成一份梯度总报告（含每轮成功率、RPS、P95、失败数、总体结论）

### 2.3 报告命名规则

默认文件名格式：

`PaymentSystem_stress_report_round1_yyyyMMdd_HHmmss.md`

梯度汇总报告格式：

`PaymentSystem_stress_suite_yyyyMMdd_HHmmss.md`

示例：

`PaymentSystem_stress_report_round1_20260401_153045.md`

说明：
- 报告名使用英文。
- 通过时间戳（到秒）区分，同一天可多次执行并生成不同报告文件。

### 2.5 压测参数建议（实践参考）

- 功能验证：并发 `10-50`
- 小型系统评估：并发 `50-200`
- 中型系统：并发 `200-1000`
- 极限测试：逐步递增直到出现明显错误率上升或响应时间失控

推荐阶梯：`50 -> 100 -> 200 -> 500`

建议重点关注：
- 是否采用梯度测试而不是单轮单点
- P95/P99 延迟是否随并发出现拐点
- 错误率是否在某一并发后显著抬升
- 是否识别并记录系统瓶颈（DB、MQ、限流回退等）

### 2.4 报告输出目录

`doc/test-results/stress/`

---

## 3. 常用命令

### 3.1 全量测试

```powershell
go test ./... -count=1
```

### 3.2 验收并发测试

```powershell
go test ./tests/acceptance -run TestAcceptance_ConcurrentDebit1000 -count=1 -v
```

---

## 4. 相关文档

- 运行与验证：`doc/run_guide.md`
- 技能管理：`.github/skills/SKILLS_MANAGEMENT.md`
- 压测报告输出：`doc/test-results/stress/`
- 三件套一键启动脚本：`scripts/start_full_stack.ps1`
- 梯度压测脚本：`scripts/run_gradient_stress.ps1`
