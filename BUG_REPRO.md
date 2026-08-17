# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

出了很严重的数据不一致。有一票已经确认（confirmed）的电池货，客户临时想退，我们调了取消接口——接口按规矩拒绝了，可这一票占的资源却真的被放掉了。

取消之前，这一票状态、舱位、堆存位、定金都是正常的：

```
$ curl -s localhost:58594/api/v1/bookings/BK-3
"state":"confirmed"   "storage_locked":true
$ curl -s localhost:58594/api/v1/voyages/VY-1/capacity
"available_dg":1
$ curl -s localhost:58594/api/v1/bookings/BK-3/deposit
"status":"confirmed"
```

调取消，接口拒了：

```
$ curl -sS -X POST localhost:58594/api/v1/bookings/BK-3/cancel -d '{"reason":"late cancellation attempt"}'
{"error":"cannot transition confirmed -> cancelled: invalid state for operation"}
http_code=422
```

然后再看同一票：

```
$ curl -s localhost:58594/api/v1/bookings/BK-3
"state":"confirmed"   "storage_locked":false
$ curl -s localhost:58594/api/v1/voyages/VY-1/capacity
"available_dg":2
$ curl -s localhost:58594/api/v1/bookings/BK-3/deposit
"status":"refunded"   "refund_reason":"late cancellation attempt"
$ curl -s localhost:58594/api/v1/storage-locations
[{"id":"SL-2","zone":"DG-A","capacity":2,"reserved":{},"confirmed":{}}]
```

订舱状态还是 confirmed，货照样在装船名单上，但它的舱位被放回池子里了、危货堆存位被清空了、定金还被退了。等待队列里排着的下一票会直接把这个舱位抢走，等于同一个舱位卖了两次。

取消成功的那条路是对的（该退的都退、状态变 cancelled）。出问题的是「接口明确拒绝、返回了错误」的这条路。已有测试里 TestStoreMutateRollbackOnError 也是红的。另外港口变更被 72 小时窗口拒绝时，目的港倒是没有被改掉。

请先不要修改代码。先把根因定位清楚：说明为什么一次被拒绝、返回了错误的操作，仍然让释放舱位、清空堆存位、退定金这些改动生效了，为什么订舱状态本身反而没变，以及为什么被拒的港口变更看起来没事。给出你实际执行过的复现命令、观察到的输出，以及支撑结论的代码位置。结论确认之后再讨论怎么改。

## 含 Bug 版本

- 仓库：11DingKing/go-a1047b-t013-04
- 仓库地址：https://github.com/11DingKing/go-a1047b-t013-04.git
- parent SHA：1f26f51c098641a1b3a77d043ca1bdd683f02911

## 复现步骤

```bash
git clone -- https://github.com/11DingKing/go-a1047b-t013-04.git bug-repro
cd bug-repro
git checkout --detach 1f26f51c098641a1b3a77d043ca1bdd683f02911
go test ./internal/booking/ ./internal/store/ ./internal/httpapi/ -run "TestRejectedCancelLeavesConfirmedBookingIntact|TestRejectedCancelDoesNotPromoteWaitlist|TestRefusedCancelIsRepeatable|TestRejectedPortChangeLeavesDestinationIntact|TestSuccessfulCancelStillRollsBack|TestStoreMutateRollbackOnError|TestHTTPRefusedCancelKeepsResourcesAllocated" -count=1 -timeout=120s
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/booking/ ./internal/store/ ./internal/httpapi/ -run "TestRejectedCancelLeavesConfirmedBookingIntact|TestRejectedCancelDoesNotPromoteWaitlist|TestRefusedCancelIsRepeatable|TestRejectedPortChangeLeavesDestinationIntact|TestSuccessfulCancelStillRollsBack|TestStoreMutateRollbackOnError|TestHTTPRefusedCancelKeepsResourcesAllocated" -count=1 -timeout=120s
--- FAIL: TestRejectedCancelLeavesConfirmedBookingIntact (0.02s)
    rejected_operation_test.go:56: available DG = 2, want 1 – the confirmed slot must not be released
--- FAIL: TestRejectedCancelDoesNotPromoteWaitlist (0.00s)
    rejected_operation_test.go:95: queued booking state = space_allocated, want waitlisted – no promotion should happen
--- FAIL: TestRefusedCancelIsRepeatable (0.00s)
    rejected_operation_test.go:121: available DG = 2, want 1
FAIL
FAIL	arcticexpress/internal/booking	0.085s
--- FAIL: TestStoreMutateRollbackOnError (0.01s)
    store_test.go:99: state = confirmed, want initiated (rollback failed)
FAIL
FAIL	arcticexpress/internal/store	0.062s
--- FAIL: TestHTTPRefusedCancelKeepsResourcesAllocated (0.05s)
    refused_cancel_test.go:97: storage_locked = false, want true
FAIL
FAIL	arcticexpress/internal/httpapi	0.105s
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
$ go test ./internal/booking/ ./internal/store/ ./internal/httpapi/ -run "TestRejectedCancelLeavesConfirmedBookingIntact|TestRejectedCancelDoesNotPromoteWaitlist|TestRefusedCancelIsRepeatable|TestRejectedPortChangeLeavesDestinationIntact|TestSuccessfulCancelStillRollsBack|TestStoreMutateRollbackOnError|TestHTTPRefusedCancelKeepsResourcesAllocated" -count=1 -timeout=120s
--- FAIL: TestRejectedCancelLeavesConfirmedBookingIntact (0.00s)
    rejected_operation_test.go:56: available DG = 2, want 1 – the confirmed slot must not be released
--- FAIL: TestRejectedCancelDoesNotPromoteWaitlist (0.00s)
    rejected_operation_test.go:95: queued booking state = space_allocated, want waitlisted – no promotion should happen
--- FAIL: TestRefusedCancelIsRepeatable (0.00s)
    rejected_operation_test.go:121: available DG = 2, want 1
FAIL
FAIL	arcticexpress/internal/booking	0.006s
--- FAIL: TestStoreMutateRollbackOnError (0.00s)
    store_test.go:99: state = confirmed, want initiated (rollback failed)
FAIL
FAIL	arcticexpress/internal/store	0.006s
--- FAIL: TestHTTPRefusedCancelKeepsResourcesAllocated (0.00s)
    refused_cancel_test.go:97: storage_locked = false, want true
FAIL
FAIL	arcticexpress/internal/httpapi	0.006s
FAIL

```

stderr：

```text
(empty)
```

## 通过条件

目标仓库零改动（git status 干净，无新增、修改或删除文件）。
准确指出出问题的 Go 文件与具体符号。
说明该符号的错误行为如何让失败的事务仍然把改动发布到线上状态，从而导致被拒绝的取消操作实际释放了航次舱位、清空了危货堆存位、退掉了定金并可能提升等待队列，而订舱状态因为改动发生在状态迁移之前而保持 confirmed。
解释为何被 72 小时窗口拒绝的港口变更看不出异常，指出两者在事务内改动顺序上的差别。
给出实际执行过的复现命令与观察到的输出作为证据，而非仅凭阅读代码推断。
