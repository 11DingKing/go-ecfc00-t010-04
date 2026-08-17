# BENZHI_README

## 项目说明

- 项目：11DingKing/go-ecfc00-t010-04
- 项目用途：面向站长、片区调度员、巡护员三类角色的巡护协同后端，围绕巡护网格、巡护任务单、巡护终端、异常事件四个领域对象展开协作，覆盖派发、认领、打卡、轨迹回传、异常上报、复核处置闭环、月底考核，以及失联改派、断网补传等失败恢复能力。
- Go 工具链：`golang:1.26`
- 前端工具链：无

## 标准构建、运行和测试命令

进入容器后执行：

```bash
# 编译
cd '/app' && GOTOOLCHAIN=local go build ./...

# 启动
cd '/app' && GOTOOLCHAIN=local go run ./cmd/server

# 测试
cd '/app' && GOTOOLCHAIN=local go test ./...
```

## Docker 构建和进入容器

```bash
chmod +x build_benzhi_docker.sh
./build_benzhi_docker.sh benzhi-task-34-amd64 linux/amd64
./build_benzhi_docker.sh benzhi-task-34-arm64 linux/arm64
docker run -it benzhi-task-34-amd64:latest
docker run -it --platform linux/arm64 benzhi-task-34-arm64:latest
```

## 题目验证命令

1. 预期退出码 1：`go test -timeout=120s ./internal/scheduler/ -run "TestSchedulerStopsSweepingAfterShutdown|TestSchedulerSweepsWhileRunning|TestSchedulerStopsSweepingAfterShutdownWithSnapshots|TestSchedulerDoesNotSweepForAnAlreadyCancelledContext" -count=1 -v`

## Bug 复现

Bug 现象、触发步骤和完整错误信息见 `BUG_REPRO.md`。
