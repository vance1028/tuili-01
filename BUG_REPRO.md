# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

正好落在计费窗口开启那一瞬的请求全都没被归进任何窗口，帮我修掉。

窗口是左闭右开的：开启的那一刻算这个窗口的，结束的那一刻算下一个窗口的。麻烦的是请求时刻多半是从客户端写的文本里解析出来的，带着 +08:00 这样的偏移，解析出来的值和台账里就地构造的边界代表同一时刻，但不是同一个结构体。现在的表现（演示数据 2026-08-16 14:30 的账本，10 条请求，Q-00001 / Q-00004 / Q-00007 的时刻正好是 09:00 / 11:00 / 13:00）：

1. GET /api/report/day 返回 requests 7、uncovered 3，应该是 10 和 0；prompt_tokens 11488（应该 17264）、served_tokens 1416（应该 2904）、total_tokens 12904（应该 20168）、served 4（应该 7）；
2. 落在窗口外的正好是那三条：Q-00001、Q-00004、Q-00007；09:00、11:00、13:00 三个窗口各只装了 1 条，应该各是 2 条；
3. GET /api/windows/2026-08-16T11:00:00%2B08:00 返回 400 BAD_REQUEST: no billing window of the day opens at 2026-08-16 11:00——这一天的第 11 个窗口明明就是 11:00 开的；
4. 按开启时刻找窗口全都找不到：给 00:00 返回 -1（应该 0）、09:00 返回 -1（应该 9）、11:00 返回 -1（应该 11）、13:00 返回 -1（应该 13）、14:00 返回 -1（应该 14）、23:00 返回 -1（应该 23）；
5. 问某个时刻落在第几个窗口也一样：09:00 / 10:00 / 11:00 / 13:00 全都返回 -1；
6. 落在窗口中间的请求反而完全正常：Q-00002 在 09:24、Q-00003 在 10:41、Q-00005 在 11:52 都归得对；
7. 「这个窗口是不是在这一刻开的」这个判断对边界时刻返回 false，应该是 true；
8. GET /api/report/overview 的 uncovered 是 3，应该是 0；
9. 窗口序列本身没问题：一天还是切成 24 个窗口，有请求的窗口 6 个，第一个有请求的窗口该是 09:00、最后一个该是 14:00；两个同样构造出来的窗口互相判等也是对的；按窗口去重也对；
10. 库里的数据没问题：GET /api/requests 读出 10 条，Q-00001 的时刻打印出来就是 2026-08-16 09:00；把它的时刻改成 09:01 再看，立刻就被归进 09:00 窗口了；
11. 命令行 tuili day 打出「覆盖请求 7 条，未覆盖 3 条」，tuili windows 里 09 / 11 / 13 三行都少了一条请求，tuili overview 打出「未覆盖请求 3 条」，tuili export -report windows 的报表也跟着少，体积从 293 字节掉到 286 字节。

复现：用 window.Find(series, 从 "2026-08-16T09:00:00+08:00" 解析出来的时刻)，看它返回 -1 还是 9。

期望行为：
- 时刻正好等于窗口开启那一瞬时算这个窗口的，无论这个时刻是解析出来的还是就地构造的；
- 时刻正好等于窗口结束那一瞬时不算这个窗口的；
- 按开启时刻找窗口、问某个时刻落在第几个窗口，都要对边界时刻给出正确下标；
- 归窗口后 10 条请求一条都不许落在窗口外；
- 当天合计回到 requests 10 / uncovered 0 / prompt_tokens 17264 / served_tokens 2904 / total_tokens 20168 / served 7；
- 落在窗口中间的请求的现有归属不许变；
- 窗口序列（24 个）、有请求的窗口数（6 个）与拒绝数（1 条）不许变；
- 两个窗口互相判等、按窗口去重的现有行为不许变。

仓库里已有覆盖这个行为的测试。修完请保证 go test ./... 全绿。

## 含 Bug 版本

- 仓库：vance1028/tuili-01
- 仓库地址：https://github.com/vance1028/tuili-01.git
- parent SHA：7d58080a2529c81ce6e172023bc1de12ed16c65f

## 复现步骤

```bash
git clone -- https://github.com/vance1028/tuili-01.git bug-repro
cd bug-repro
git checkout --detach 7d58080a2529c81ce6e172023bc1de12ed16c65f
go test ./internal/window/ -run TestWindowInstant -count=1 -v
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/window/ -run TestWindowInstant -count=1 -v
=== RUN   TestWindowInstantParsedTextIsNotTheSameStruct
--- PASS: TestWindowInstantParsedTextIsNotTheSameStruct (0.00s)
=== RUN   TestWindowInstantContainsTheInstantThatOpensIt
    instant_behavior_test.go:73: the instant it opens on, parsed from text: Contains = false, want true
--- FAIL: TestWindowInstantContainsTheInstantThatOpensIt (0.00s)
=== RUN   TestWindowInstantOpensAt
    instant_behavior_test.go:82: the window does not open on the instant it opens on
--- FAIL: TestWindowInstantOpensAt (0.00s)
=== RUN   TestWindowInstantSameSpan
--- PASS: TestWindowInstantSameSpan (0.00s)
=== RUN   TestWindowInstantFindsAWindowByItsOpeningStamp
    instant_behavior_test.go:118: the window opening at 00:00 is at index -1, want 0
    instant_behavior_test.go:118: the window opening at 09:00 is at index -1, want 9
    instant_behavior_test.go:118: the window opening at 11:00 is at index -1, want 11
    instant_behavior_test.go:118: the window opening at 13:00 is at index -1, want 13
    instant_behavior_test.go:118: the window opening at 14:00 is at index -1, want 14
    instant_behavior_test.go:118: the window opening at 23:00 is at index -1, want 23
--- FAIL: TestWindowInstantFindsAWindowByItsOpeningStamp (0.00s)
=== RUN   TestWindowInstantIndexOfCoversTheEdge
    instant_behavior_test.go:147: 09:00 falls in window -1, want 9
    instant_behavior_test.go:147: 10:00 falls in window -1, want 10
    instant_behavior_test.go:147: 11:00 falls in window -1, want 11
    instant_behavior_test.go:147: 13:00 falls in window -1, want 13
--- FAIL: TestWindowInstantIndexOfCoversTheEdge (0.00s)
=== RUN   TestWindowInstantDedupeUsesTheSpan
--- PASS: TestWindowInstantDedupeUsesTheSpan (0.00s)
=== RUN   TestWindowInstantBucketsCountTheBoundaryRequests
    instant_behavior_test.go:179: 7 request(s) fall in a window, want 10
    instant_behavior_test.go:186: 3 request(s) fall outside every window: [Q-00001 Q-00004 Q-00007]
    instant_behavior_test.go:205: the 13:00 window holds 1 request(s), want 2
    instant_behavior_test.go:205: the 09:00 window holds 1 request(s), want 2
    instant_behavior_test.go:205: the 11:00 window holds 1 request(s), want 2
--- FAIL: TestWindowInstantBucketsCountTheBoundaryRequests (0.00s)
=== RUN   TestWindowInstantBucketAtAnOpeningStamp
    instant_behavior_test.go:216: the 11:00 bucket: BAD_REQUEST: no billing window of the day opens at 2026-08-16 11:00
--- FAIL: TestWindowInstantBucketAtAnOpeningStamp (0.00s)
=== RUN   TestWindowInstantDayTotals
    instant_behavior_test.go:248: prompt_tokens = 11488, want 17264
    instant_behavior_test.go:248: served_tokens = 1416, want 2904
    instant_behavior_test.go:248: uncovered = 3, want 0
    instant_behavior_test.go:248: requests = 7, want 10
    instant_behavior_test.go:248: served = 4, want 7
    instant_behavior_test.go:248: total_tokens = 12904, want 20168
--- FAIL: TestWindowInstantDayTotals (0.00s)
=== RUN   TestWindowInstantSeriesAndRefusals
    instant_behavior_test.go:265: the first window does not open at 09:00
    instant_behavior_test.go:268: the last window does not open at 11:00
--- FAIL: TestWindowInstantSeriesAndRefusals (0.00s)
FAIL
FAIL	tuili/internal/window	0.002s
FAIL

```

stderr：

```text
warning: internal/window/instant_behavior_test.go has type 100755, expected 100644
warning: internal/window/instant_behavior_test.go has type 100755, expected 100644

```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/window/ -run TestWindowInstant -count=1 -v
=== RUN   TestWindowInstantParsedTextIsNotTheSameStruct
--- PASS: TestWindowInstantParsedTextIsNotTheSameStruct (0.00s)
=== RUN   TestWindowInstantContainsTheInstantThatOpensIt
    instant_behavior_test.go:73: the instant it opens on, parsed from text: Contains = false, want true
--- FAIL: TestWindowInstantContainsTheInstantThatOpensIt (0.00s)
=== RUN   TestWindowInstantOpensAt
    instant_behavior_test.go:82: the window does not open on the instant it opens on
--- FAIL: TestWindowInstantOpensAt (0.00s)
=== RUN   TestWindowInstantSameSpan
--- PASS: TestWindowInstantSameSpan (0.00s)
=== RUN   TestWindowInstantFindsAWindowByItsOpeningStamp
    instant_behavior_test.go:118: the window opening at 00:00 is at index -1, want 0
    instant_behavior_test.go:118: the window opening at 09:00 is at index -1, want 9
    instant_behavior_test.go:118: the window opening at 11:00 is at index -1, want 11
    instant_behavior_test.go:118: the window opening at 13:00 is at index -1, want 13
    instant_behavior_test.go:118: the window opening at 14:00 is at index -1, want 14
    instant_behavior_test.go:118: the window opening at 23:00 is at index -1, want 23
--- FAIL: TestWindowInstantFindsAWindowByItsOpeningStamp (0.00s)
=== RUN   TestWindowInstantIndexOfCoversTheEdge
    instant_behavior_test.go:147: 09:00 falls in window -1, want 9
    instant_behavior_test.go:147: 10:00 falls in window -1, want 10
    instant_behavior_test.go:147: 11:00 falls in window -1, want 11
    instant_behavior_test.go:147: 13:00 falls in window -1, want 13
--- FAIL: TestWindowInstantIndexOfCoversTheEdge (0.00s)
=== RUN   TestWindowInstantDedupeUsesTheSpan
--- PASS: TestWindowInstantDedupeUsesTheSpan (0.00s)
=== RUN   TestWindowInstantBucketsCountTheBoundaryRequests
    instant_behavior_test.go:179: 7 request(s) fall in a window, want 10
    instant_behavior_test.go:186: 3 request(s) fall outside every window: [Q-00001 Q-00004 Q-00007]
    instant_behavior_test.go:205: the 09:00 window holds 1 request(s), want 2
    instant_behavior_test.go:205: the 11:00 window holds 1 request(s), want 2
    instant_behavior_test.go:205: the 13:00 window holds 1 request(s), want 2
--- FAIL: TestWindowInstantBucketsCountTheBoundaryRequests (0.00s)
=== RUN   TestWindowInstantBucketAtAnOpeningStamp
    instant_behavior_test.go:216: the 11:00 bucket: BAD_REQUEST: no billing window of the day opens at 2026-08-16 11:00
--- FAIL: TestWindowInstantBucketAtAnOpeningStamp (0.00s)
=== RUN   TestWindowInstantDayTotals
    instant_behavior_test.go:248: prompt_tokens = 11488, want 17264
    instant_behavior_test.go:248: served_tokens = 1416, want 2904
    instant_behavior_test.go:248: uncovered = 3, want 0
    instant_behavior_test.go:248: served = 4, want 7
    instant_behavior_test.go:248: total_tokens = 12904, want 20168
    instant_behavior_test.go:248: requests = 7, want 10
--- FAIL: TestWindowInstantDayTotals (0.00s)
=== RUN   TestWindowInstantSeriesAndRefusals
    instant_behavior_test.go:265: the first window does not open at 09:00
    instant_behavior_test.go:268: the last window does not open at 11:00
--- FAIL: TestWindowInstantSeriesAndRefusals (0.00s)
FAIL
FAIL	tuili/internal/window	0.098s
FAIL

```

stderr：

```text
warning: internal/window/instant_behavior_test.go has type 100755, expected 100644
warning: internal/window/instant_behavior_test.go has type 100755, expected 100644

```

## 通过条件

通过标准：
1. 定向复现命令在修复后全部通过：go test ./internal/window/ -run TestWindowInstant -count=1 -v
2. 全量回归通过：go test ./... -count=1（本仓库全量可跑，未做范围收敛）
3. go build ./...、go vet ./... 与 go test ./... 均通过
4. 仓库自带的 Dockerfile 仍可 docker build --target runtime 成功并 docker run <image> overview 起来
5. 断言的是公开行为：从文本解析出来的开启时刻被判为落在窗口内、「这个窗口是不是在这一刻开的」对边界时刻为 true、按开启时刻找窗口在 00:00 / 09:00 / 11:00 / 13:00 / 14:00 / 23:00 六档分别给出 0 / 9 / 11 / 13 / 14 / 23、问某个时刻落在第几个窗口在 09:00 / 10:00 / 11:00 / 13:00 四档正确、归窗口后 10 条请求全部有窗口且 09:00 / 11:00 / 13:00 三个窗口各 2 条、按开启时刻取窗口桶不再报 no billing window、当天合计六项数字逐项对上、第一个与最后一个有请求的窗口分别开在 09:00 与 14:00、两个同样构造的窗口判等与按窗口去重不变，以及非法时刻与空序列的拒绝路径
6. 不得通过修改或跳过测试、放宽断言使结果变绿
7. 不得靠「把所有时刻先归一到同一个时区再比」之外的取巧绕过——用例仍断言解析出来的时刻与就地构造的边界不是同一个结构体（internal/model 里也单独覆盖），也不得把 Window 的 Start / End 改成字符串或 Unix 秒来回避
8. 不得改动演示数据把三条边界请求挪开：internal/seed 的用例断言它们的时刻正好是 09:00 / 11:00 / 13:00
