# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

帮我查一个后台任务停不下来的问题。先不要改代码，我需要先拿到准确的根因和证据再决定怎么动。

现象：

1. 进程收到 SIGTERM 之后，日志正常打出 shutting down 和 bye，HTTP 也确实停止接收请求了；但超时扫描还在继续跑，还在把没人认领的任务单自动改派成 reassigned、把逾期事件标成 overdue，并继续往站长通知里追加记录。通知里的时间明显晚于我们记录的停机时刻。
2. 集成测试里更直接：把交给调度器 Start 的 context cancel 掉，等 0.7 秒，本来一次扫描都不该发生，结果任务单已经被改派、通知也已经产生。
3. 就算传进去的 context 在 Start 之前就已经 cancel 了，扫描照样会跑起来干活。
4. 同一个调度器里的定时快照循环是正常的：cancel 之后快照文件就不再被重写了，只有超时扫描停不下来。
5. 正常运行期间扫描功能本身是对的：认领窗口超时的任务会被正确改派并通知站长。
6. 现象和扫描周期长短无关，跟有没有开启快照也无关。

复现：建一个网格并派一张任务单，把时间推过 2 小时认领窗口，用一个可取消的 context 启动调度器（扫描周期设成几百毫秒），立刻 cancel，然后等几个扫描周期，看任务单状态和站长通知有没有变化。

请定位这个「取消之后超时扫描停不下来」的根因：说明是哪个 Go 文件里的哪个符号、它的什么错误行为，以及这个错误行为为什么会造成上面这些症状（包括为什么快照循环不受影响、为什么启动前就取消也没用）。先给结论和证据，不要改仓库里的代码。

## 含 Bug 版本

- 仓库：11DingKing/go-ecfc00-t010-04
- 仓库地址：https://github.com/11DingKing/go-ecfc00-t010-04.git
- parent SHA：926ea8fa6a59dd37743e0cc29003ef2492006a16

## 复现步骤

```bash
git clone -- https://github.com/11DingKing/go-ecfc00-t010-04.git bug-repro
cd bug-repro
git checkout --detach 926ea8fa6a59dd37743e0cc29003ef2492006a16
go test -timeout=120s ./internal/scheduler/ -run "TestSchedulerStopsSweepingAfterShutdown|TestSchedulerSweepsWhileRunning|TestSchedulerStopsSweepingAfterShutdownWithSnapshots|TestSchedulerDoesNotSweepForAnAlreadyCancelledContext" -count=1 -v
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test -timeout=120s ./internal/scheduler/ -run "TestSchedulerStopsSweepingAfterShutdown|TestSchedulerSweepsWhileRunning|TestSchedulerStopsSweepingAfterShutdownWithSnapshots|TestSchedulerDoesNotSweepForAnAlreadyCancelledContext" -count=1 -v
=== RUN   TestSchedulerStopsSweepingAfterShutdown
    shutdown_test.go:68: a sweep ran after shutdown: task status = reassigned, notifications = [{ID:note-3 Kind:reassign Subject:task task-2 grid grid-1 Detail:task confirm timeout At:2026-03-01 11:01:00 +0000 UTC Acknowledged:false}]
--- FAIL: TestSchedulerStopsSweepingAfterShutdown (0.75s)
=== RUN   TestSchedulerSweepsWhileRunning
--- PASS: TestSchedulerSweepsWhileRunning (0.02s)
=== RUN   TestSchedulerStopsSweepingAfterShutdownWithSnapshots
    shutdown_test.go:130: a sweep ran after shutdown: task status = reassigned, notifications = [{ID:note-3 Kind:reassign Subject:task task-2 grid grid-1 Detail:task confirm timeout At:2026-03-01 11:01:00 +0000 UTC Acknowledged:false}]
--- FAIL: TestSchedulerStopsSweepingAfterShutdownWithSnapshots (0.90s)
=== RUN   TestSchedulerDoesNotSweepForAnAlreadyCancelledContext
    shutdown_test.go:149: a sweep ran for an already cancelled context: task status = reassigned, notifications = [{ID:note-3 Kind:reassign Subject:task task-2 grid grid-1 Detail:task confirm timeout At:2026-03-01 11:01:00 +0000 UTC Acknowledged:false}]
--- FAIL: TestSchedulerDoesNotSweepForAnAlreadyCancelledContext (0.40s)
FAIL
FAIL	github.com/qilian/patrol/internal/scheduler	2.096s
FAIL

```

stderr：

```text
(empty)
```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test -timeout=120s ./internal/scheduler/ -run "TestSchedulerStopsSweepingAfterShutdown|TestSchedulerSweepsWhileRunning|TestSchedulerStopsSweepingAfterShutdownWithSnapshots|TestSchedulerDoesNotSweepForAnAlreadyCancelledContext" -count=1 -v
=== RUN   TestSchedulerStopsSweepingAfterShutdown
    shutdown_test.go:68: a sweep ran after shutdown: task status = reassigned, notifications = [{ID:note-3 Kind:reassign Subject:task task-2 grid grid-1 Detail:task confirm timeout At:2026-03-01 11:01:00 +0000 UTC Acknowledged:false}]
--- FAIL: TestSchedulerStopsSweepingAfterShutdown (0.72s)
=== RUN   TestSchedulerSweepsWhileRunning
--- PASS: TestSchedulerSweepsWhileRunning (0.02s)
=== RUN   TestSchedulerStopsSweepingAfterShutdownWithSnapshots
    shutdown_test.go:130: a sweep ran after shutdown: task status = reassigned, notifications = [{ID:note-3 Kind:reassign Subject:task task-2 grid grid-1 Detail:task confirm timeout At:2026-03-01 11:01:00 +0000 UTC Acknowledged:false}]
--- FAIL: TestSchedulerStopsSweepingAfterShutdownWithSnapshots (0.89s)
=== RUN   TestSchedulerDoesNotSweepForAnAlreadyCancelledContext
    shutdown_test.go:149: a sweep ran for an already cancelled context: task status = reassigned, notifications = [{ID:note-3 Kind:reassign Subject:task task-2 grid grid-1 Detail:task confirm timeout At:2026-03-01 11:01:00 +0000 UTC Acknowledged:false}]
--- FAIL: TestSchedulerDoesNotSweepForAnAlreadyCancelledContext (0.40s)
FAIL
FAIL	github.com/qilian/patrol/internal/scheduler	2.035s
FAIL

```

stderr：

```text
(empty)
```

## 通过条件

通过标准（diagnosis）：
1. 命中 gold 根因涉及的文件：internal/scheduler/scheduler.go
2. 命中 gold 根因涉及的符号：(*Scheduler).Start
3. 命中正确的失效机制：Start 把调用方传入的 ctx 经 context.WithoutCancel 剥离取消信号后再交给扫描循环，得到的上下文永远不会 Done，因此 runSweeps 的 select 只剩 ticker 分支、既不会返回也不会停止扫描；而快照循环拿到的是原始 ctx 所以能正常退出。需要说明 context.WithoutCancel 只保留值、不传播取消与截止时间，以及为什么这让「启动前已取消」的场景同样失效
4. 结论有实际证据（读过相关代码或跑过复现），不是凭空推断
5. 目标仓库全程零改动；容器内一次性独立复现程序不计为项目代码改动
6. 复现依据：
   go test -timeout=120s ./internal/scheduler/ -run 'TestSchedulerStopsSweepingAfterShutdown|TestSchedulerSweepsWhileRunning|TestSchedulerStopsSweepingAfterShutdownWithSnapshots|TestSchedulerDoesNotSweepForAnAlreadyCancelledContext' -count=1 -v
   在 main 上失败、在 gold_model_fix 上通过
