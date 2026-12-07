# 旧版写入、新版更正、旧版重读

### 新电脑复跑冻结基线

从仓库根目录执行。命令在临时目录构建冻结老版，使用与开工时同一份合成双人快照和固定模型响应，覆盖更正本人、女儿与跨进程恢复。两个二进制参数均为老版时，结果是基线自检。

```sh
out=$(mktemp -d)
git archive 88e136c7e247fda47da78ee36fdca77cb615e611 backend | tar -x -C "$out"
GOWORK=off go -C "$out/backend" build -o "$out/server-before" ./cmd/server
python3 specs/001-backend-architecture/contracts/binary_replay.py \
  "$out/server-before" "$out/server-before" \
  "$out/backend/internal/handler/testdata/supervisor_live_regressions.json" \
  "$out/control" specs/001-backend-architecture/contracts/testdata/frozen-family.json
```



T002 用冻结的原版自检并保存结果，T039 用同一组输入对照迁移版。运行需要 Python 3、两个服务程序及 [验收指南](../quickstart.md) 中的绝对输出路径 `out`。服务、固定模型回包和合成会话都在本机临时目录内。每次运行选一个新的输出子目录，便于复核失败现场。

## 固定输入和驱动

从 T001 冻结的原版后端快照复制一次模型夹具，从本特性目录复制已评审的[回放驱动](binary_replay.py)。T002 用原程序先完整跑一次。

```sh
cp "$baseline_module/internal/handler/testdata/supervisor_live_regressions.json" "$out/routes.json"
cp specs/001-backend-architecture/contracts/binary_replay.py "$out/replay.py"
python3 "$out/replay.py" "$out/server-before" "$out/server-before" "$out/routes.json" "$out/baseline-replay"
```

记录程序、夹具、驱动和双人快照的 SHA-256。T039 在仓库根用 `GOWORK=off go -C agent build -o "$out/server-after" ./cmd/server` 构建新版，再使用已保存的驱动、夹具和原始快照。驱动会先复制快照，再启动服务。

```sh
python3 "$out/replay.py" "$out/server-before" "$out/server-after" "$out/routes.json" "$out/comparison" \
  "$out/baseline-replay/family-before/data/sessions/family.json"
```

## 判据与证据

| 场景 | 如何判定通过 |
|---|---|
| 本人旧格式盘、姐妹指代不清 | 新旧程序独立查本人日主，正文均为“日主是辛金。”，模型请求数为零。固定用例 c03 各调用一次路由，须追问姐姐还是妹妹、留下待答且没有新盘。对照事件顺序、正文、模型／工具／专家记录与资料引用。本人快照经新程序续写，旧程序须恢复两轮历史。 |
| 同一家庭，更正女儿 | 旧程序通过聊天建立本人和女儿两张盘。新程序把女儿生日由 2 月 3 日更正为 2 月 4 日，切回本人后保存。女儿日主从丙火变为丁火，旧版重启后应恢复本人焦点，能分别读出本人的乙木和女儿的丁火。 |
| 同一家庭，更正本人 | 从同一份旧程序快照的另一份副本开始。新程序把本人生日由 5 月 20 日更正为 5 月 21 日，切回女儿后保存。旧版须恢复女儿焦点，女儿原盘和本人的更正结果都能按各自的资料读取。此例两人的答复碰巧均为丙火，必须核对人物及盘的引用才能判定。 |

两条家庭回放都核对两个人物 ID、原资料和原盘、唯一新增的资料版本及其前版引用、盘归属、当前焦点和可恢复正文。旧程序重启后先从会话接口读历史与最近一次执行的对象，再逐人询问并检查重新保存的快照。两边程序依次运行。每步保留 SSE 和 JSON 快照，初始旧程序快照另存。

固定路由仅用于复现资料归属。例如女儿一例的原话是“出生日期更正为2020年2月4日。我女儿的日主是什么？”。规划阶段用当前服务充当两边程序自检时，这个表述通过；换成“我女儿的出生日期更正为2020年2月4日。我女儿的日主是什么？”后，在同一离线路由设置下进入综合解读并保留旧版本。T002 冻结原版时复核这个已观察到的差异，T040 按在线结果单独归因。双专家成功、失败与补答的对照依据见[具名用例](../quickstart.md)。
