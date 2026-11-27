package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"time"
)

const peers = 3
const tick = 50

type logEntry struct {
	Term  int    `json:"term"`
	Value string `json:"value"`
}

type Node struct {
	Phase         string     `json:"phase,omitempty"`
	Prepares      int        `json:"prepares"`
	Commits       int        `json:"commits"`
	Byzantine     bool       `json:"byzantine,omitempty"`
	Log           []logEntry `json:"log"`
	Commit        int        `json:"commit"`
	ID            int        `json:"id"`
	Online        bool       `json:"online"`
	Role          string     `json:"role"`
	Term          int        `json:"term"`
	Timeout       int        `json:"timeout"`
	Remaining     int        `json:"remaining"`
	Votes         int        `json:"votes"`
	VotedFor      int        `json:"votedFor"`
	HeartbeatAt   *int       `json:"heartbeatAt,omitempty"`
	Prepared      bool       `json:"prepared,omitempty"`
	Promised      int        `json:"promised"`
	AcceptedRound int        `json:"acceptedRound"`
	Value         string     `json:"value"`
}
type Check struct {
	Label string `json:"label"`
	Pass  bool   `json:"pass"`
}
type Message struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Kind    string `json:"kind"`
	Detail  string `json:"detail"`
	Outcome string `json:"outcome,omitempty"`
}
type Frame struct {
	Phase    string    `json:"phase,omitempty"`
	Round    int       `json:"round,omitempty"`
	Proposal string    `json:"proposal,omitempty"`
	Messages []Message `json:"messages,omitempty"`
	Time     int       `json:"time"`
	Nodes    []Node    `json:"nodes"`
	Events   []string  `json:"events"`
	Result   string    `json:"result"`
	Checks   []Check   `json:"checks,omitempty"`
}

func nodeName(index int) string {
	return fmt.Sprintf("节点 %d", index+1)
}

func raftTimeout(base, jitter int) int {
	// 设置选举超时：返回每个节点倒计时使用的整数毫秒数。
	// 实现要点（补写 1 行 Go 代码，return 已给出）
	// 1. 使用参数 base（当前为 300 ms）算出新的下界 800 ms。
	// 2. 将 jitter（已抽取的 0–300 ms 偏移）按比例映射到 0–400 ms。
	//    计算偏移时先乘后除，避免 Go 整数除法过早丢掉小数。
	// 3. 将新下界和映射后的偏移相加。jitter 为 0、150、300 时，
	//    结果应分别为 800、1000、1200 ms。
	// 运行观察：用相同随机种子比较倒计时和首次选举时间。Term 是任期编号。
	// 根据以上要点，在下方补全选举超时的返回值。
	return /*TIMEOUT*/ base + jitter /*END*/
}

func raftQuorum(votes, total int) bool {
	// 判断候选者能否当选：本任期获得严格多数票时返回 true。
	// 实现要点（补写 1 行 Go 代码，return 已给出）
	// 1. 使用 votes 作为当前候选者的票数，它已经包含候选者自己的一票。
	// 2. 使用 total 作为配置的集群总节点数，即使部分节点离线也用这个值。
	// 3. 将 votes 与总数的一半比较。票数必须超过一半，等于一半则失败。
	//    Go 整数除法会舍掉小数。3 节点需要 2 票，4 节点需要 3 票。
	// 运行观察：比较正常场景与「仅一个节点可用」时的角色和票数。
	// 根据以上要点，在下方补全候选者当选的判断。
	return /*VOTES*/ votes > total/2 /*END*/
}

func paxosQuorum(replies, total int) bool {
	// 判断 Paxos 阶段能否继续：当前阶段收到严格多数应答时返回 true。
	// 实现要点（补写 1 行 Go 代码，return 已给出）
	// 1. replies 是本轮、本阶段的有效应答数，total 是配置的接收者总数。
	// 2. 比较 replies 与 total 的一半。同一份应答的去重由框架负责。
	//    3 节点时 1 份失败、2 份通过。4 节点时 2 份失败、3 份通过。
	// 3. Prepare 通过后才能发送 Accept。Accept 通过后才能宣布值被选定。
	//    使用同一个多数派门槛，可保证两组通过的接收者至少重叠一个节点。
	// 运行观察：仅一个节点可用时，检查时间线是否在 Promise 阶段停止。
	// 根据以上要点，在下方补全应答数是否达到多数派的判断。
	return /*QUORUM*/ replies > total/2 /*END*/
}

func paxosAdopt(acceptedRound, highestRound int) bool {
	// 选择要继承的旧提案：决定当前 Promise 中的旧值能否替换候选值。
	// 实现要点（补写 1 行 Go 代码，return 已给出）
	// 1. acceptedRound 是这条回复曾接受的提案编号。
	//    highestRound 是本轮已经见到的最高旧编号，初始为 0。
	// 2. 只有当前编号更大才返回 true。编号相同或更小时继续保留原值。
	//    对 (3, 2)、(3, 3)、(2, 3) 应分别返回 true、false、false。
	// 3. 调用处已经跳过从未接受过提案的回复，并负责一起更新编号和值。
	// 运行观察：第二轮原本提议 B，读取旧提案后应改为提议 A。
	// 根据以上要点，在下方补全是否继承当前回复的判断。
	return /*ADOPT*/ acceptedRound > highestRound /*END*/
}
func nodes(role string) (out [peers]Node) {
	for i := range out {
		out[i] = Node{ID: i + 1, Online: true, Role: role}
	}
	return out
}

func logAtLeastAsNew(candidate, voter []logEntry) bool {
	lastTerm := func(entries []logEntry) int {
		if len(entries) == 0 {
			return 0
		}
		return entries[len(entries)-1].Term
	}
	candidateTerm, voterTerm := lastTerm(candidate), lastTerm(voter)
	return candidateTerm > voterTerm || (candidateTerm == voterTerm && len(candidate) >= len(voter))
}

// Each call models AppendEntries including backtracking to the last matching index.
func replicate(leader, follower *Node) {
	prefix := 0
	for prefix < min(len(leader.Log), len(follower.Log)) && leader.Log[prefix] == follower.Log[prefix] {
		prefix++
	}
	if prefix < len(leader.Log) {
		follower.Log = append(follower.Log[:prefix:prefix], leader.Log[prefix:]...)
	}
	follower.Commit = max(follower.Commit, min(leader.Commit, len(leader.Log)))
}

// Discrete 50 ms ticks. Messages are delivered within a tick to reachable nodes.
func raft(scenario string, seed int64, pacing bool, emit func(Frame)) {
	rng := rand.New(rand.NewSource(seed))
	n := nodes("Follower")
	var voted [peers]int
	reset := func(i int) {
		duration := raftTimeout(300, rng.Intn(301))
		if duration < 150 || duration > 2000 {
			panic("选举超时必须在 150–2000 ms 之间")
		}
		n[i].Timeout, n[i].Remaining = duration, duration
	}
	for i := range n {
		reset(i)
	}
	leaderAt, stopped := -1, -1
	maxLeaders := 0
	leadersByTerm := make(map[int]int)
	safe := true
	firstElection := -1
	clientValue := "SET x=1"
	firstCommit := -1
	for now := 0; now <= 4800; now += tick {
		var events []string
		var messages []Message
		if scenario == "recovery" && now == 2200 && leaderAt >= 0 {
			stopped = leaderAt
			n[stopped].Online = false
			leaderAt = -1
			events = append(events, fmt.Sprintf("节点 %d 停机", stopped+1))
		}
		if scenario == "minority" && now == 0 {
			n[1].Online, n[2].Online = false, false
		}
		for i := range n {
			if !n[i].Online {
				continue
			}
			if now > 0 && n[i].Role != "Leader" {
				n[i].Remaining -= tick
			}
			if n[i].Role == "Leader" && now%100 == 0 {
				if len(n[i].Log) == 0 {
					n[i].Log = append(n[i].Log, logEntry{n[i].Term, clientValue})
				}
				replicated := 1
				for j := range n {
					if i == j || !n[j].Online || n[j].Term > n[i].Term {
						continue
					}
					if n[j].Term < n[i].Term {
						voted[j] = 0
					}
					n[j].Term, n[j].Role = n[i].Term, "Follower"
					reset(j)
					kind := "Heartbeat"
					if len(n[j].Log) != len(n[i].Log) || n[j].Commit != n[i].Commit {
						kind = "AppendEntries"
					}
					messages = append(messages, Message{nodeName(i), nodeName(j), kind,
						fmt.Sprintf("Term %d · Leader 日志 %d 条 · 提交索引 %d", n[i].Term, len(n[i].Log), n[i].Commit), "已接收"})
					n[j].HeartbeatAt = new(int)
					*n[j].HeartbeatAt = now
					replicate(&n[i], &n[j])
					replicated++
				}
				last := len(n[i].Log)
				if replicated > peers/2 && last > n[i].Commit && n[i].Log[last-1].Term == n[i].Term {
					n[i].Commit = last
					if firstCommit == -1 {
						firstCommit = now
					}
					events = append(events, fmt.Sprintf("节点 %d 将提交索引推进到 %d（%d/%d 副本）", i+1, last, replicated, peers))
				}
			}
			if n[i].Role == "Leader" || n[i].Remaining > 0 {
				continue
			}
			n[i].Term++
			n[i].Role, n[i].Votes, voted[i] = "Candidate", 1, i+1
			reset(i)
			if firstElection == -1 {
				firstElection = now
			}
			events = append(events, fmt.Sprintf("节点 %d 发起 Term %d 选举", i+1, n[i].Term))
			for j := range n {
				if i == j || !n[j].Online || n[j].Term > n[i].Term {
					continue
				}
				if n[j].Term < n[i].Term {
					n[j].Term, n[j].Role, voted[j] = n[i].Term, "Follower", 0
				}
				messages = append(messages, Message{nodeName(i), nodeName(j), "RequestVote", fmt.Sprintf("请求 Term %d 的选票", n[i].Term), "已接收"})
				granted := (voted[j] == 0 || voted[j] == i+1) && logAtLeastAsNew(n[i].Log, n[j].Log)
				outcome := "拒绝"
				if granted {
					outcome = "同意"
				}
				messages = append(messages, Message{nodeName(j), nodeName(i), "Vote", fmt.Sprintf("Term %d", n[i].Term), outcome})
				if granted {
					voted[j] = i + 1
					n[i].Votes++
					reset(j)
				}
			}
			if raftQuorum(n[i].Votes, peers) {
				n[i].Role, leaderAt = "Leader", i
				if len(n[i].Log) > 0 {
					n[i].Log = append(n[i].Log, logEntry{n[i].Term, "NO-OP"})
				}
				if prev := leadersByTerm[n[i].Term]; prev != 0 && prev != i+1 {
					safe = false
				}
				leadersByTerm[n[i].Term] = i + 1
				events = append(events, fmt.Sprintf("节点 %d 以 %d/%d 票当选", i+1, n[i].Votes, peers))
			} else {
				events = append(events, fmt.Sprintf("节点 %d 获得 %d/%d 票，继续等待", i+1, n[i].Votes, peers))
			}
		}
		count := 0
		for _, node := range n {
			if node.Online && node.Role == "Leader" {
				count++
			}
		}
		maxLeaders = max(maxLeaders, count)
		result := "等待选举"
		if firstElection >= 0 {
			result = fmt.Sprintf("首次发起选举：%d ms", firstElection)
		}
		if firstCommit >= 0 {
			result += fmt.Sprintf(" · 首次日志提交：%d ms", firstCommit)
		}
		for i := range n {
			n[i].VotedFor = voted[i]
		}
		frame := Frame{Time: now, Nodes: n[:], Events: events, Result: result, Messages: messages}
		if now == 4800 {
			expectation := leaderAt >= 0
			if scenario == "minority" {
				expectation = leaderAt == -1
			}
			if scenario == "recovery" {
				expectation = stopped >= 0 && leaderAt >= 0 && leaderAt != stopped
			}
			frame.Checks = []Check{
				{"同一任期最多一位 Leader", safe && maxLeaders <= 1},
				{"符合本场景的选举预期", expectation},
				{"符合本场景的日志提交预期", raftCommitExpected(n, scenario, clientValue)},
				{"三节点与四节点的多数派边界正确", !raftQuorum(1, 3) && raftQuorum(2, 3) && !raftQuorum(2, 4) && raftQuorum(3, 4)},
			}
		}
		emit(frame)
		if pacing && now < 4800 {
			time.Sleep(tick * time.Millisecond)
		}
	}
}

func raftCommitExpected(nodes [peers]Node, scenario, value string) bool {
	for _, node := range nodes {
		if scenario == "minority" {
			if node.Commit != 0 {
				return false
			}
		} else if node.Online && (node.Commit == 0 || len(node.Log) < node.Commit || node.Log[0].Value != value) {
			return false
		}
	}
	return true
}

// Single-decree Paxos. Two proposers contact overlapping acceptor sets.
func paxos(scenario string, _ int64, pacing bool, emit func(Frame)) {
	n := nodes("Acceptor")
	decided := ""
	safe := true
	successes := 0
	var targets []int
	var promised []int
	value, acknowledgments := "", 0
	round := 0
	for step := 0; step < 8; step++ {
		phase := step % 4
		var events []string
		var messages []Message
		stage := []string{"Prepare", "Promise", "Accept", "选定检查"}[phase]
		proposer := fmt.Sprintf("提议者 %d", step/4+1)
		switch phase {
		case 0:
			round++
			value = []string{"A", "B"}[round-1]
			if round == 1 {
				targets = []int{0, 1}
			} else {
				targets = []int{1, 2}
			}
			if scenario == "minority" {
				targets = []int{round - 1}
			}
			for i := range n {
				n[i].Online = scenario != "minority" || i == targets[0]
				if scenario == "recovery" && round == 2 && i == 0 {
					n[i].Online = false
				}
			}
			promised = nil
			acknowledgments = 0
			for _, i := range targets {
				messages = append(messages, Message{proposer, nodeName(i), "Prepare", fmt.Sprintf("提案编号 %d", round), "已发出"})
			}
			events = append(events, fmt.Sprintf("提议者 %d 发送 Prepare，初始值 %s", round, value))
		case 1:
			highest := 0
			for _, i := range targets {
				if round <= n[i].Promised {
					continue
				}
				n[i].Promised = round
				promised = append(promised, i)
				detail := fmt.Sprintf("承诺编号 %d，尚无已接受提案", round)
				if n[i].AcceptedRound > 0 {
					detail = fmt.Sprintf("承诺编号 %d，已接受 (%d, %s)", round, n[i].AcceptedRound, n[i].Value)
				}
				messages = append(messages, Message{nodeName(i), proposer, "Promise", detail, "已应答"})
				if n[i].AcceptedRound > 0 && paxosAdopt(n[i].AcceptedRound, highest) {
					highest, value = n[i].AcceptedRound, n[i].Value
				}
			}
			events = append(events, fmt.Sprintf("收到 %d/%d 个 Promise，当前提议值 %s", len(promised), peers, value))
		case 2:
			if !paxosQuorum(len(promised), peers) {
				stage = "等待多数 Promise"
				events = append(events, "Promise 未达到门槛，暂停本轮")
				break
			}
			for _, i := range promised {
				if round < n[i].Promised {
					continue
				}
				detail := fmt.Sprintf("提案 (%d, %s)", round, value)
				messages = append(messages, Message{proposer, nodeName(i), "Accept", detail, "已接收"}, Message{nodeName(i), proposer, "Accepted", detail, "已接受"})
				n[i].Promised, n[i].AcceptedRound, n[i].Value = round, round, value
				acknowledgments++
			}
			events = append(events, fmt.Sprintf("Accept(%d, %s) 收到 %d/%d 个应答", round, value, acknowledgments, peers))
		case 3:
			if acknowledgments > 0 && paxosQuorum(acknowledgments, peers) {
				if decided != "" && decided != value {
					safe = false
				}
				decided = value
				successes++
				events = append(events, "本轮选定值 "+value)
			} else {
				events = append(events, "本轮未选定值")
			}
		}
		result := "尚未选定"
		if decided != "" {
			result = "最近一次选定：" + decided
		}
		if !safe {
			result = "违反一致性：出现两个选定值"
		}
		frame := Frame{Time: step * 450, Nodes: n[:], Events: events, Result: result, Messages: messages, Phase: stage, Round: round, Proposal: value}
		if step == 7 {
			expected := successes == 2 && decided == "A"
			if scenario == "minority" {
				expected = successes == 0
			}
			frame.Checks = []Check{
				{"三节点与四节点的多数派边界正确", !paxosQuorum(1, 3) && paxosQuorum(2, 3) && !paxosQuorum(2, 4) && paxosQuorum(3, 4)},
				{"同一实例只有唯一选定值", safe},
				{"只继承编号更高的旧提案", paxosAdopt(3, 2) && !paxosAdopt(3, 3) && !paxosAdopt(2, 3)},
				{"符合本场景的选值预期", expected},
			}
		}
		emit(frame)
		if pacing && step < 7 {
			time.Sleep(450 * time.Millisecond)
		}
	}
}

// PBFT models one request slot in a fixed view. Sender indices represent authenticated
// identities. The view and slot are fixed, so matching the value represents matching its digest.
type pbftVote struct {
	from  int
	value string
}

func matchingVotes(votes []pbftVote, value string, receiver int, kind string, messages *[]Message) int {
	seen := make(map[int]bool)
	count := 0
	for _, vote := range votes {
		matches, duplicate := vote.value == value, seen[vote.from]
		counts := pbftCountVote(matches, duplicate)
		outcome := "未计入"
		if counts {
			outcome = "已计入"
		}
		detail := vote.value
		if !matches {
			detail += " · 与本地提案冲突"
		}
		if duplicate {
			detail += " · 来源已计票"
		}
		*messages = append(*messages, Message{nodeName(vote.from), nodeName(receiver), kind, detail, outcome})
		if counts {
			seen[vote.from] = true
			count++
		}
	}
	return count
}

func pbftCountVote(matches, alreadySeen bool) bool {
	// 筛选有效投票：决定一条 Prepare 或 Commit 是否可以计入票数。
	// 实现要点（补写 1 行 Go 代码，return 已给出）
	// 1. 检查 matches。它表示消息是否对应本副本正在处理的提案。
	//    本实验的视图和槽位固定，消息是否匹配由调用处比较提案值确定。
	// 2. 检查 alreadySeen。它为 true 时，表示该发送者已有一票计入同一提案。
	// 3. 只有内容匹配且发送者尚未计票时才返回 true。
	//    用 (true, false)、(true, true)、(false, false) 检查结果是否为真、假、假。
	// 运行观察：备份节点发送冲突消息时，检查正常副本的匹配票数。
	// 根据以上要点，在下方补全是否接收本票的判断。
	return /*PBFTFILTER*/ matches && !alreadySeen /*END*/
}

func pbftCommitQuorum(votes, faults int) bool {
	// 判断副本能否提交：达到 Commit 门槛时返回 true。
	// 实现要点（补写 1 行 Go 代码，return 已给出）
	// 1. 使用 faults 表示允许的拜占庭故障数 f，votes 是匹配且已去重的 Commit 票数。
	//    调用处已经判断副本是否 Prepared，本函数只检查 Commit。
	// 2. 从 3f+1 个副本中扣除最多 f 个故障副本，算出所需的票数。
	// 3. 比较 votes 与该门槛。恰好达到门槛时即可提交。
	//    f 为 1 时 2 票失败、3 票通过。f 为 2 时 4 票失败、5 票通过。
	// 运行观察：主节点发出不同提案时，部分副本达到 Prepared，仍凑不齐 Commit。
	// 根据以上要点，在下方补全是否达到提交门槛的判断。
	return /*PBFTCOMMIT*/ votes >= 2*faults+1 /*END*/
}

func pbft(scenario string, _ int64, pacing bool, emit func(Frame)) {
	const replicas, faults = 4, 1
	const primary = 0
	const command = "SET x=1"
	var cluster [replicas]Node
	for i := range cluster {
		cluster[i] = Node{ID: i + 1, Online: true, Role: "Backup", Phase: "等待提案"}
	}
	cluster[primary].Role = "Primary"
	switch scenario {
	case "badbackup":
		cluster[3].Byzantine = true
	case "badprimary":
		cluster[primary].Byzantine = true
	}
	var prepares, commits []pbftVote
	var prepared [replicas]bool
	var messages []Message
	write := func(step int, result string, events []string, checks []Check) {
		phase := []string{"Pre-prepare", "Prepare", "Commit", "提交检查"}[step]
		emit(Frame{Time: step * 700, Nodes: cluster[:], Result: result, Events: events, Checks: checks, Phase: phase, Messages: messages})
		messages = nil
		if pacing && step < 3 {
			time.Sleep(700 * time.Millisecond)
		}
	}
	var events []string
	for i := range cluster {
		cluster[i].Value, cluster[i].Phase = command, "Pre-prepare"
	}
	if cluster[primary].Byzantine {
		cluster[3].Value = "SET x=9"
		events = append(events, "主节点向节点 2、3 发送 SET x=1，向节点 4 发送不同的请求 SET x=9")
	} else {
		events = append(events, "主节点广播 Pre-prepare：SET x=1")
	}
	for i := 1; i < replicas; i++ {
		messages = append(messages, Message{nodeName(primary), nodeName(i), "Pre-prepare", cluster[i].Value, "已接收"})
	}
	write(0, "Pre-prepare · 分发请求", events, nil)

	events = nil
	for i := 1; i < replicas; i++ {
		value := cluster[i].Value
		if cluster[i].Byzantine {
			value = "SET x=9"
			events = append(events, "节点 4 发送与提案不匹配的 Prepare")
		}
		prepares = append(prepares, pbftVote{i, value})
	}
	for i := range cluster {
		cluster[i].Prepares = matchingVotes(prepares, cluster[i].Value, i, "Prepare", &messages)
		prepared[i] = cluster[i].Prepares >= 2*faults
		cluster[i].Prepared = prepared[i]
		cluster[i].Phase = "等待 Prepare"
		if prepared[i] {
			cluster[i].Phase = "Prepared"
		}
	}
	events = append(events, "各副本统计 Prepare，节点详情显示当前筛选结果")
	write(1, "Prepare · 等待 "+strconv.Itoa(2*faults)+" 份匹配应答", events, nil)

	events = nil
	for i, node := range cluster {
		if node.Byzantine {
			if i != primary {
				commits = append(commits, pbftVote{i, "SET x=9"}, pbftVote{i, "SET x=9"})
				events = append(events, "节点 4 重复发送冲突的 Commit")
			} else {
				events = append(events, "发送冲突提案的主节点不发送 Commit")
			}
			continue
		}
		if prepared[i] {
			commits = append(commits, pbftVote{i, node.Value})
			cluster[i].Phase = "Commit"
		}
	}
	for i := range cluster {
		cluster[i].Commits = matchingVotes(commits, cluster[i].Value, i, "Commit", &messages)
	}
	events = append(events, "各副本统计 Commit，节点详情显示当前筛选结果")
	write(2, "Commit · 收集匹配应答", events, nil)

	events = nil
	committed := 0
	honest := 0
	firstValue := ""
	agreement := true
	for i := range cluster {
		if cluster[i].Byzantine {
			continue
		}
		honest++
		if prepared[i] && pbftCommitQuorum(cluster[i].Commits, faults) {
			cluster[i].Phase = "已提交"
			committed++
			agreement = agreement && (firstValue == "" || firstValue == cluster[i].Value)
			firstValue = cluster[i].Value
			events = append(events, fmt.Sprintf("节点 %d 提交 %s，收到 %d 份匹配 Commit", i+1, firstValue, cluster[i].Commits))
		} else {
			cluster[i].Phase = "未提交"
		}
	}
	result := "本视图没有副本提交"
	expected := committed == 0
	if scenario != "badprimary" {
		expected = committed == honest && firstValue == command
	}
	if committed > 0 {
		result = fmt.Sprintf("%d/%d 个正常副本已提交", committed, honest)
	}
	if len(events) == 0 {
		events = append(events, "未满足提交条件，当前视图停在等待状态")
	}
	write(3, result, events, []Check{
		{"提交门槛通过 f=1 和 f=2 的边界检查", !pbftCommitQuorum(2, 1) && pbftCommitQuorum(3, 1) && !pbftCommitQuorum(4, 2) && pbftCommitQuorum(5, 2)},
		{"仅统计首次到达且匹配的票", pbftCountVote(true, false) && !pbftCountVote(true, true) && !pbftCountVote(false, false) && !pbftCountVote(false, true)},
		{"正常副本没有提交相互冲突的值", agreement},
		{"符合本场景的提交预期", expected},
	})
}
func main() {
	seed, err := strconv.ParseInt(os.Args[3], 10, 64)
	if err != nil {
		panic(err)
	}
	run := raft
	switch os.Args[1] {
	case "paxos":
		run = paxos
	case "pbft":
		run = pbft
	}
	enc := json.NewEncoder(os.Stdout)
	run(os.Args[2], seed, os.Args[4] == "live", func(frame Frame) {
		if len(frame.Checks) > 0 && os.Args[5] == "timeout" {
			valid := raftTimeout(300, 0) == 800 && raftTimeout(300, 150) == 1000 && raftTimeout(300, 300) == 1200
			previous := raftTimeout(300, 0)
			for jitter := 1; jitter <= 300; jitter++ {
				duration := raftTimeout(300, jitter)
				valid = valid && duration > previous
				previous = duration
			}
			frame.Checks = append(frame.Checks, Check{"选举超时通过端点、中点和递增检查", valid})
		}
		if err := enc.Encode(frame); err != nil {
			os.Exit(1)
		}
	})
}
