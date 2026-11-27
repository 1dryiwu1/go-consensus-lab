# 实验 3 · Go 共识算法实验室

本项目是 [PrairieLearn Community Edition](https://github.com/PrairieLearn/PrairieLearn) 的课程与工作空间扩展。由 PrairieLearn 提供课程、学生工作空间、提交和教师评分界面。共识模拟、Go 编译服务和实时面板在本目录。亦可在教师电脑上独立运行，课堂中的学生只需浏览器。

## GitHub Pages 浏览器版

[打开共识算法实验测试](https://1dryiwu1.github.io/go-consensus-lab/)。学生只需浏览器。首次运行会下载约 18 MiB 的压缩 Go 工具链。其后由浏览器 Worker 中的 Go 编译器和链接器把补全后的程序生成 WebAssembly，再运行原有 Go 仿真。草稿存在当前浏览器。测试、节点消息、运行回放与 JSON 导出使用同一套前端。

GitHub Actions 使用仓库中的 Go 工具链构建静态资源，并发布到 Pages。可在本机用 Go 1.26 和 Node.js 22 或以上执行 `node pages/build.mjs`，随后用任意静态服务器打开生成的 `dist/`。Docker 和 PrairieLearn 保留服务器运行方式。

## 本机预览

在本目录执行，要求主机安装 Go 1.23 或以上。

```powershell
go run . -drafts "classroom.drafts.json"
```

打开 [http://127.0.0.1:8088](http://127.0.0.1:8088)。监听端口可用 `-addr 127.0.0.1:8089` 修改。此模式的草稿与运行状态属于同一个本机工作空间。

## 实验内容

| 协议 | 补全题 | 面板观察项 |
| --- | --- | --- |
| Raft | 选举超时、候选者当选门槛 | 超时和倒计时、任期编号、角色、票数、日志和提交索引 |
| Paxos | 多数派应答门槛、继承最高编号的已接受值 | Prepare、Promise、Accept、各接收者的承诺与接受记录、选定结果 |
| PBFT | 有效投票筛选、Commit 提交门槛 | 四副本拓扑、Pre-prepare、Prepare、Commit、匹配票数及拜占庭节点 |

页面下方的「Go 实验源码」展示包含 Raft、Paxos 和 PBFT 的完整实验文件。题目栏提前标注补写行数。每个补全点前有编号实现步骤、参数说明、边界自检和场景观察提示。每题补写一行，框架已提供 return。当前题的返回表达式可在源码行内编辑，「查看注释与补全处」可跳回本题。其余补全项可切换题目编辑，每次编译以当前题答案配合教师预置框架运行。Go 服务把表达式填入模板后调用工具链编译。子进程按真实运行进度发送状态快照，浏览器每 150 ms 拉取新增快照。Raft 的模拟步长是 50 ms。Raft 和 Paxos 可运行正常、仅一节点可用和节点停机恢复三个场景。PBFT 可运行正常、备份节点发送冲突消息、主节点发送不同提案三个场景。Paxos 的恢复场景指一个接收者停机后由剩余节点继续共识。测试结果及节点数据可导出为 JSON，草稿自动保存。

网络拓扑按节点状态绘制圆点和连线。点击圆点或左侧列表可查看节点详情，断开的虚线表示连线至少有一个端点已停机。布局参考 [Simewu Blockchain Simulator](https://simewu.com/blockchain-simulator/)。单场景运行后可查看 Go 仿真记录的协议消息，并按选中的节点筛选。亮线表示当前帧在两个展示节点之间有消息，Paxos 的提议者只出现在消息表中。回放支持拖动到任意帧或按事件跳转，节点详情、拓扑和消息随回放位置更新。
 
教师验收可使用同一个随机种子，先用初始范围运行 Raft 超时题，再把范围调整到题目要求。比较每个节点 **选举超时** 和事件时间线的首次选举。**任期 Term** 是整数编号，节点发起新一轮选举时递增。Raft 的日志验证检查多数节点存活时能提交、只剩一节点时无法提交。Paxos 可在值继承题输入错误条件，对照两轮选定结果。

模型包括三节点 Raft 选主与一条示例命令的复制、三节点单值 Paxos 两轮提议，以及四副本 PBFT 的单视图单请求流程。PBFT 的发送者身份由模拟器保证，固定视图内按请求值匹配消息；课堂版未实现视图切换。协议细节参考 [Castro 与 Liskov 的论文](https://www.usenix.org/conference/osdi-99/practical-byzantine-fault-tolerance)。持久化、多机通信、生产集群运维和节点间 TLS 均超出本版本的模型范围。

## 接入 PrairieLearn

1. 在部署主机从此目录构建镜像 `docker build -t consensus-go-workspace:v1 .`。本地试验可用 `docker run --rm -p 127.0.0.1:8088:8088 consensus-go-workspace:v1` 独立检查镜像。
2. 根据 [PrairieLearn 官方工作空间安装说明](https://docs.prairielearn.com/installing/#support-for-external-graders-and-workspaces)，把本目录的 `prairielearn/` 作为 PrairieLearn 课程目录，并启用工作空间。可先用以下 Bash 命令在本地 Docker 主机试跑。在 Windows 上使用安装说明要求的 WSL 2 环境。

   ```bash
   mkdir -p "$PWD/.pl-jobs"
   docker run --rm -it -p 127.0.0.1:3000:3000 \
     -v "$PWD/prairielearn:/course" \
     -v "$PWD/.pl-jobs:/jobs" \
     -e HOST_JOBS_DIR="$PWD/.pl-jobs" \
     -v /var/run/docker.sock:/var/run/docker.sock \
     --add-host=host.docker.internal:172.17.0.1 \
     prairielearn/prairielearn
   ```

3. 打开 [http://localhost:3000/pl](http://localhost:3000/pl)，同步课程，进入 **区块链实验班 → 实验 3 → Open workspace**。若学校的工作空间运行在其他主机上，由管理员把镜像放到工作空间主机可拉取的镜像仓库，按实际镜像名称更新 `prairielearn/questions/consensus-go/info.json`。
4. 学生逐题运行全部测试并导出六份 JSON。返回课程页上传文件并提交观察与分析。题内测试即时反馈，PrairieLearn 成绩由教师根据提交评定。

多人授课使用 PrairieLearn 的认证入口和每生工作空间。容器以 UID 1001 运行，课程题目禁用工作空间对外联网。编辑框限制为题目参数及有限的整数和布尔表达式。运行时限制请求体长度、单工作空间并发和执行时长。部署时只通过 PrairieLearn 代理访问工作空间，不单独发布实验容器端口。

## 验证范围

本机 Go 构建及 HTTP 运行已验证。PrairieLearn 课程和镜像配置按上游格式准备。当前开发机没有 Docker，PrairieLearn 容器启动、师生账号隔离和提交评分流程仍需在学校部署环境验收。






## 公网演示部署

仓库根目录的 `render.yaml` 配置了免费的 Docker Web Service。容器监听 8088，健康检查使用 `/api/exercises`。公网模式按浏览器会话隔离草稿和运行结果，可同时运行两项实验。草稿和运行记录保存在服务进程内存中，重启、休眠或会话逐出后需重新填写。可使用「导出 JSON」保留实验结果。公网浏览器使用 HTTPS。

