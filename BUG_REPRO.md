# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

分代回收的记忆集一直是空的。场景很简单：registry 提升到老年代、payload 留在新生代，然后把 payload 存进 registry 的字段 0，再把 payload 自己那个根去掉、跑一次 minor。报告里 write barrier hits 是 0、remembered set 是空的（那一列 rem 一直是 0），而 missing barriers 却指着 #0，也就是 registry —— 工具自己都说这个老年代对象指向新生代却没有记忆集条目，reclaimer run 因此返回退出码 2。反过来的情况更离谱：把两个对象都提升到老年代，再做一次老年代到老年代的存储，记忆集里偏偏多出来一条，barrier hits 变成 1。这两个方向刚好都不对。走 major 或者手动重建记忆集之后一切正常，所以只有经过存储路径的那一步在出问题；把引用先存好再提升 holder，也同样记不上。我们靠记忆集判断 minor 阶段要额外扫哪些老年代对象，现在这条信息完全不可信。请修复写屏障记录的跨代方向，同时保持存 nil 与新生代持有者不触发记录、barrier 检查计数按每次存储递增、提升时对已持有字段的补记、记忆集在边消失后被裁剪、major 之后整体重建、minor 把记忆集当作额外扫描源等既有行为不变，并保证全量测试通过。

## 含 Bug 版本

- 仓库：zhanglei10281852-gif/gogo-91
- 仓库地址：https://github.com/zhanglei10281852-gif/gogo-91.git
- parent SHA：64dd9500e67d6083a44022b5519397c27d1690be

## 复现步骤

```bash
git clone -- https://github.com/zhanglei10281852-gif/gogo-91.git bug-repro
cd bug-repro
git checkout --detach 64dd9500e67d6083a44022b5519397c27d1690be
go test ./internal/generational -run "^TestStoringAYoungReferenceIntoAnOldObjectIsRemembered$" -count=1 -v
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/generational -run "^TestStoringAYoungReferenceIntoAnOldObjectIsRemembered$" -count=1 -v
=== RUN   TestStoringAYoungReferenceIntoAnOldObjectIsRemembered
    barrier_test.go:32: remembered = [], want the old object that now holds a young reference
--- FAIL: TestStoringAYoungReferenceIntoAnOldObjectIsRemembered (0.00s)
FAIL
FAIL	Reclaimer/internal/generational	0.003s
FAIL

```

stderr：

```text
warning: internal/generational/barrier_test.go has type 100755, expected 100644
warning: internal/generational/barrier_test.go has type 100755, expected 100644

```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/generational -run "^TestStoringAYoungReferenceIntoAnOldObjectIsRemembered$" -count=1 -v
=== RUN   TestStoringAYoungReferenceIntoAnOldObjectIsRemembered
    barrier_test.go:32: remembered = [], want the old object that now holds a young reference
--- FAIL: TestStoringAYoungReferenceIntoAnOldObjectIsRemembered (0.01s)
FAIL
FAIL	Reclaimer/internal/generational	0.139s
FAIL

```

stderr：

```text
warning: internal/generational/barrier_test.go has type 100755, expected 100644
warning: internal/generational/barrier_test.go has type 100755, expected 100644

```

## 通过条件

把新生代对象存入已提升的老年代对象后，Remembered() 恰好包含该老年代槽位、BarrierHits() 为 1、MissingBarriers() 为空；把两个老年代对象之间做一次存储后 Remembered() 为空且 BarrierHits() 为 0；先在新生代阶段存好引用再 Promote 持有者时，Remembered() 包含该持有者且随后的 minor 不回收任何目标；老年代持有者被记录后，去掉新生代对象自身的根再跑 minor 时该对象仍然存活、堆保持一致、Verify 通过，而在持有者置 nil 后的下一次 minor 中它被回收；存 nil 与新生代持有者不产生记录、每次存储都递增屏障检查计数、RebuildRemembered 找齐全部跨代边、绕过收集器的直接写入被 MissingBarriers 报出、记忆集裁剪、minor 不触碰老年代、按年龄提升、major 跨代清扫并重建记忆集等既有行为不回归；定向测试、全量 go test ./... -count=1 与 go build ./... && go vet ./... 全部通过；校准与远端复跑均在 golang:1.22 linux/amd64 单架构完成。
