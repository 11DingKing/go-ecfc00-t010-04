# 祁连山华隆保护站巡护协同平台

面向站长、片区调度员、巡护员三类角色的巡护协同后端，围绕**巡护网格、巡护任务单、巡护终端、异常事件**四个领域对象展开协作，覆盖派发、认领、打卡、轨迹回传、异常上报、复核处置闭环、月底考核，以及失联改派、断网补传等失败恢复能力。

## 技术栈

- Go 1.26，仅依赖标准库（`net/http` Go 1.22 路由模式），无外部服务、无外部数据库。
- 分层架构：HTTP 接入 → 应用编排 → 领域状态 → 持久化 → 后台任务。
- 线程安全内存仓储 + JSON 快照，进程重启可恢复状态。

## 目录结构

```
cmd/server/main.go        进程入口，信号优雅关闭、关闭前快照
internal/config           配置加载（JSON 文件 + 环境变量覆盖）
internal/domain           领域模型与状态机（grid/task/event/terminal/geo/notification）
internal/store            线程安全持久化层，原子 claim/dedup、幂等补传、快照恢复
internal/service          应用编排，状态流、并发边界、超时恢复、考核报表
internal/httpapi          JSON REST 接入层
internal/scheduler        后台定时扫描（超时改派/逾期标记）与定时快照
```

## 启动方式

```bash
go run ./cmd/server
# 默认监听 :58538，读取同目录 config.json，可用环境变量覆盖
```

主要环境变量：`PORT`/`PATROL_PORT`、`PATROL_SNAPSHOT_PATH`、`PATROL_SWEEP_INTERVAL`、`PATROL_SNAPSHOT_INTERVAL_SEC`。

## 主要接口

| 方法   | 路径                              | 说明                       |
|--------|-----------------------------------|----------------------------|
| GET    | /api/health                       | 健康检查                   |
| POST   | /api/grids                        | 创建巡护网格               |
| GET    | /api/grids                        | 列出网格                   |
| POST   | /api/tasks                        | 派发任务单（按网格）       |
| POST   | /api/tasks/{id}/confirm           | 巡护员认领确认（2h 内）    |
| POST   | /api/tasks/{id}/start             | 开始巡护                   |
| POST   | /api/tasks/{id}/complete          | 完成巡护                   |
| POST   | /api/terminals?id=                | 注册终端                   |
| POST   | /api/terminals/{id}/heartbeat     | 终端心跳                   |
| POST   | /api/terminals/{id}/checkin       | 到点打卡                   |
| POST   | /api/terminals/{id}/track         | 实时轨迹上传               |
| POST   | /api/terminals/{id}/replay        | 断网补传（时间戳顺序）     |
| POST   | /api/events                       | 上报异常事件（自动去重）   |
| GET    | /api/events                       | 列出事件                   |
| POST   | /api/events/{id}/review           | 站长复核（30min 内）       |
| POST   | /api/events/{id}/assign           | 指派处置人                 |
| POST   | /api/events/{id}/resolve          | 闭环销号（4h 内）          |
| POST   | /api/sweep                        | 手动触发超时扫描           |
| GET    | /api/notifications                | 站长通知列表               |
| GET    | /api/reports/assessment           | 月度考核报表（?year=&month=）|

### 快速验证示例

```bash
curl -s localhost:58538/api/health
curl -s -XPOST localhost:58538/api/grids \
  -H 'content-type: application/json' \
  -d '{"name":"北沟","center_lat":38.0,"center_lng":100.0,"radius_meters":1000}'
```

## 业务规则实现

- **同一网格同时段仅一名巡护员**：派发时校验网格无活动任务；认领通过仓储原子 `ClaimGrid` 先到先得锁定，后到者回退。
- **任务单 2h 内确认**：超时由后台扫描自动改派并通知站长。
- **异常事件 30min 复核、4h 处置**：超时自动标记逾期并通知站长。
- **轨迹连续离线不超 1h**：轨迹点时间间隔大于 1h 标记离线违规。
- **超出网格半径 500m**：定位点自动标记 `pending_verify`。
- **并发去重**：两名巡护员同时上报同坐标同类型事件，按 200m 半径合并为一条。
- **断网补传**：终端本地缓存，恢复后按时间戳顺序补传，相同时间戳以服务端首次成功记录为准（幂等丢弃）。
- **失联改派**：终端失联超 1h，后台扫描自动改派任务、释放网格并通知站长。

## 测试方法

```bash
go fmt ./...
go mod tidy
go mod verify
go list -mod=readonly -m all
go build ./...
go test -timeout=120s -count=1 ./...
```

测试覆盖正常路径、错误路径、状态迁移、并发认领/去重、取消（超时改派）与失败恢复（断网补传、快照恢复），均不依赖外部服务。

## Docker

```bash
# 构建（amd64 / arm64 任选）
docker build -t patrol:latest .
docker run --rm -p 58538:58538 patrol:latest

# 多架构构建
docker buildx build --platform linux/amd64,linux/arm64 -t patrol:latest --push .
```

默认监听端口 `58538`，最终镜像仅保留可执行文件与 `config.json`。
