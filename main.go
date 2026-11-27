package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web/* worker/main.go
var assets embed.FS

type exercise struct {
	ID       string `json:"id"`
	Protocol string `json:"protocol"`
	Title    string `json:"title"`
	Prompt   string `json:"prompt"`
	Function string `json:"function"`
	Marker   string `json:"-"`
}

var exercises = []exercise{
	{"pbftfilter", "pbft", "筛选有效投票", "先检查消息内容，再排除同一发送者的重复票。按源码注释完成判断。", "func pbftCountVote(matches, alreadySeen bool) bool", "PBFTFILTER"},
	{"pbftcommit", "pbft", "提交门槛", "votes 是来自不同副本且匹配同一提案的 Commit 数，faults 是可容忍的拜占庭故障数。补全通过条件。默认有 4 个副本，最多容忍 1 个拜占庭副本。", "func pbftCommitQuorum(votes, faults int) bool", "PBFTCOMMIT"},
	{"timeout", "raft", "选举超时", "base 固定为 300，jitter 是 0–300 的整数。补全返回值，把选举超时设为 800–1200 ms。允许四舍五入后的整数范围。", "func electionTimeout(base, jitter int) int", "TIMEOUT"},
	{"votes", "raft", "投票门槛", "votes 是当前候选者获票数，total 是集群总节点数。补全当选条件，在少数节点存活时观察选举。", "func hasMajority(votes, total int) bool", "VOTES"},
	{"quorum", "paxos", "多数派应答", "replies 是收到的应答数，total 是配置的接收者总数。补全 Prepare 与 Accept 两阶段共用的多数派条件。", "func hasMajority(replies, total int) bool", "QUORUM"},
	{"adopt", "paxos", "继承已接受的提案", "已过滤从未接受提案的应答。acceptedRound 是当前应答的编号，highestRound 是此前见过的最高编号。决定何时继承当前应答附带的值。", "func shouldAdopt(acceptedRound, highestRound int) bool", "ADOPT"},
}
var variables = map[string][2]string{"PBFTFILTER": {"matches", "alreadySeen"}, "PBFTCOMMIT": {"votes", "faults"}, "TIMEOUT": {"base", "jitter"}, "VOTES": {"votes", "total"}, "QUORUM": {"replies", "total"}, "ADOPT": {"acceptedRound", "highestRound"}}

// The editable hole accepts a single Go expression over the two scalar parameters.
// Reprinting the parsed expression discards comments and prevents source injection.
func expression(code string, names [2]string) (string, error) {
	if len(code) == 0 || len(code) > 256 {
		return "", errors.New("请填写 1–256 字符的 Go 表达式")
	}
	tree, err := parser.ParseExpr(code)
	if err != nil {
		return "", err
	}
	var render func(ast.Expr) (string, error)
	render = func(node ast.Expr) (string, error) {
		switch n := node.(type) {
		case *ast.Ident:
			if n.Name == names[0] || n.Name == names[1] || n.Name == "true" || n.Name == "false" {
				return n.Name, nil
			}
		case *ast.BasicLit:
			if n.Kind == token.INT && len(n.Value) <= 8 {
				return n.Value, nil
			}
		case *ast.ParenExpr:
			return render(n.X)
		case *ast.UnaryExpr:
			switch n.Op {
			case token.ADD, token.SUB, token.NOT:
				operand, err := render(n.X)
				if err != nil {
					return "", err
				}
				return "(" + n.Op.String() + " " + operand + ")", nil
			}
		case *ast.BinaryExpr:
			switch n.Op {
			case token.ADD, token.SUB, token.MUL, token.QUO, token.REM, token.EQL, token.NEQ, token.LSS, token.GTR, token.LEQ, token.GEQ, token.LAND, token.LOR:
				left, err := render(n.X)
				if err != nil {
					return "", err
				}
				right, err := render(n.Y)
				if err != nil {
					return "", err
				}
				return "(" + left + " " + n.Op.String() + " " + right + ")", nil
			}
		}
		return "", errors.New("只可使用题目参数、整数/布尔字面量和算术、比较或布尔运算符")
	}
	return render(tree)
}

type request struct {
	Exercise string `json:"exercise"`
	Code     string `json:"code"`
	Scenario string `json:"scenario"`
	Seed     int64  `json:"seed"`
	Test     bool   `json:"test"`
}
type runState struct {
	ID     uint64            `json:"id"`
	Status string            `json:"status"`
	Error  string            `json:"error,omitempty"`
	Frames []json.RawMessage `json:"frames"`
}
type server struct {
	mu           sync.Mutex
	current      runState
	draftFile    string
	workerSource string
	draftData    json.RawMessage
	slots        chan struct{}
}

func reply(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
func bad(w http.ResponseWriter, status int, err error) {
	reply(w, status, map[string]string{"error": err.Error()})
}
func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	if r.Header.Get("X-Consensus-Lab") != "1" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return errors.New("请求来源无效")
	}
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(v)
}

func (s *server) drafts(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method == http.MethodGet {
		if s.draftFile == "" {
			if len(s.draftData) == 0 {
				reply(w, 200, map[string]string{})
				return
			}
			reply(w, 200, s.draftData)
			return
		}
		data, err := os.ReadFile(s.draftFile)
		if errors.Is(err, os.ErrNotExist) {
			reply(w, 200, map[string]string{})
			return
		}
		if err != nil {
			bad(w, 500, errors.New("无法读取草稿"))
			return
		}
		reply(w, 200, json.RawMessage(data))
		return
	}
	var values map[string]string
	if err := readJSON(w, r, &values); err != nil {
		bad(w, 400, err)
		return
	}
	if len(values) > len(exercises) {
		bad(w, 400, errors.New("草稿数量无效"))
		return
	}
	for _, value := range values {
		if len(value) > 256 {
			bad(w, 400, errors.New("草稿太长"))
			return
		}
	}
	data, _ := json.Marshal(values)
	if s.draftFile == "" {
		s.draftData = data
		reply(w, 200, map[string]bool{"saved": true})
		return
	}
	if err := os.WriteFile(s.draftFile+".tmp", data, 0600); err != nil {
		bad(w, 500, errors.New("无法保存草稿"))
		return
	}
	if err := os.Rename(s.draftFile+".tmp", s.draftFile); err != nil {
		bad(w, 500, errors.New("无法替换草稿"))
		return
	}
	reply(w, 200, map[string]bool{"saved": true})
}
func scenariosFor(protocol string) []string {
	if protocol == "pbft" {
		return []string{"normal", "badbackup", "badprimary"}
	}
	return []string{"normal", "minority", "recovery"}
}

func (s *server) start(w http.ResponseWriter, r *http.Request) {
	var req request
	if err := readJSON(w, r, &req); err != nil {
		bad(w, 400, err)
		return
	}
	var chosen exercise
	for _, item := range exercises {
		if item.ID == req.Exercise {
			chosen = item
			break
		}
	}
	if chosen.ID == "" || !slices.Contains(scenariosFor(chosen.Protocol), req.Scenario) {
		bad(w, 400, errors.New("题目或场景无效"))
		return
	}
	code, err := expression(req.Code, variables[chosen.Marker])
	if err != nil {
		bad(w, 400, err)
		return
	}
	s.mu.Lock()
	if s.current.Status == "compiling" || s.current.Status == "running" {
		s.mu.Unlock()
		bad(w, 409, errors.New("工作空间已有运行任务"))
		return
	}
	if s.slots != nil {
		select {
		case s.slots <- struct{}{}:
		default:
			s.mu.Unlock()
			bad(w, 503, errors.New("服务器正在编译其他实验，请稍后重试"))
			return
		}
	}
	id := s.current.ID + 1
	s.current = runState{ID: id, Status: "compiling"}
	s.mu.Unlock()
	go s.run(chosen, req, code)
	reply(w, 202, map[string]uint64{"id": id})
}
func (s *server) state(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.URL.Query().Get("id") != strconv.FormatUint(s.current.ID, 10) {
		bad(w, 404, errors.New("运行记录已被替换"))
		return
	}
	from, err := strconv.Atoi(r.URL.Query().Get("from"))
	if err != nil || from < 0 || from > len(s.current.Frames) {
		bad(w, 400, errors.New("记录位置无效"))
		return
	}
	result := s.current
	result.Frames = result.Frames[from:]
	reply(w, 200, result)
}
func (s *server) status(status, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current.Status, s.current.Error = status, message
}
func (s *server) add(frame json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current.Frames = append(s.current.Frames, frame)
}

func (s *server) run(ex exercise, req request, code string) {
	if s.slots != nil {
		defer func() { <-s.slots }()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := s.execute(ctx, ex, req, code); err != nil {
		s.status("error", err.Error())
		return
	}
	s.status("done", "")
}
func fillHole(source, marker, replacement string) (string, bool) {
	prefix, tail, found := strings.Cut(source, "/*"+marker+"*/")
	if !found {
		return "", false
	}
	_, suffix, closed := strings.Cut(tail, "/*END*/")
	if !closed {
		return "", false
	}
	return prefix + replacement + suffix, true
}

func displaySource(source string) (string, error) {
	for _, item := range exercises {
		var ok bool
		source, ok = fillHole(source, item.Marker, "/* TODO:"+item.ID+" */")
		if !ok {
			return "", errors.New("找不到实验模板中的补全位置")
		}
	}
	return source, nil
}

func (s *server) source(w http.ResponseWriter, r *http.Request) {
	source, err := displaySource(s.workerSource)
	if err != nil {
		bad(w, 500, err)
		return
	}
	reply(w, 200, map[string]string{"source": source, "file": "worker/main.go"})
}

func writePagesMetadata(template string) error {
	source, err := displaySource(template)
	if err != nil {
		return err
	}
	tasks := make(map[string]any)
	for _, item := range exercises {
		tasks[item.ID] = map[string]any{"marker": item.Marker, "variables": variables[item.Marker], "scenarios": scenariosFor(item.Protocol)}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"exercises": exercises, "source": source, "file": "worker/main.go", "template": template, "tasks": tasks,
	})
}
func (s *server) execute(ctx context.Context, ex exercise, req request, code string) error {
	dir, err := os.MkdirTemp("", "consensus-go-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	source, ok := fillHole(s.workerSource, ex.Marker, code)
	if !ok {
		return errors.New("找不到实验模板中的补全位置")
	}
	src, exe := filepath.Join(dir, "main.go"), filepath.Join(dir, "simulation.exe")
	if err := os.WriteFile(src, []byte(source), 0600); err != nil {
		return err
	}
	build := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", exe, src)
	build.Dir = dir
	build.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0")
	if output, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("Go 编译失败\n%s\n%w", strings.ReplaceAll(string(output), dir, "实验代码"), err)
	}
	s.status("running", "")
	scenarios := []string{req.Scenario}
	mode := "live"
	if req.Test {
		scenarios = scenariosFor(ex.Protocol)
		mode = "test"
	}
	for _, scenario := range scenarios {
		if err := s.simulate(ctx, exe, ex, scenario, strconv.FormatInt(req.Seed, 10), mode); err != nil {
			return err
		}
	}
	return nil
}

func (s *server) simulate(ctx context.Context, exe string, ex exercise, scenario, seed, mode string) error {
	cmd := exec.CommandContext(ctx, exe, ex.Protocol, scenario, seed, mode, ex.ID)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(stdout)
	var final json.RawMessage
	for scanner.Scan() {
		frame := json.RawMessage(append([]byte(nil), scanner.Bytes()...))
		if mode == "live" {
			s.add(frame)
		}
		final = frame
	}
	if scanner.Err() != nil {
		_, _ = io.Copy(io.Discard, stdout)
	}
	if err = cmd.Wait(); err != nil {
		message, _, _ := strings.Cut(stderr.String(), "\n")
		return fmt.Errorf("Go 仿真进程退出：%s (%w)", message, err)
	}
	if err = scanner.Err(); err != nil {
		return err
	}
	if mode == "test" {
		var body map[string]json.RawMessage
		if err = json.Unmarshal(final, &body); err != nil {
			return err
		}
		body["scenario"], _ = json.Marshal(scenario)
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		s.add(data)
	}
	return nil
}

type browserSession struct {
	lab      *server
	lastUsed time.Time
}

func publicWorkspaces(source string) func(http.ResponseWriter, *http.Request, func(*server, http.ResponseWriter, *http.Request)) {
	const cookieName = "consensus_workspace"
	const capacity = 128
	const retention = 2 * time.Hour
	var mu sync.Mutex
	sessions := make(map[string]browserSession)
	slots := make(chan struct{}, 2)
	return func(w http.ResponseWriter, r *http.Request, action func(*server, http.ResponseWriter, *http.Request)) {
		mu.Lock()
		now := time.Now()
		if cookie, err := r.Cookie(cookieName); err == nil {
			if entry, ok := sessions[cookie.Value]; ok && now.Sub(entry.lastUsed) <= retention {
				entry.lastUsed = now
				sessions[cookie.Value] = entry
				mu.Unlock()
				action(entry.lab, w, r)
				return
			}
		}
		if r.Method != http.MethodGet || r.URL.Path != "/api/drafts" {
			mu.Unlock()
			bad(w, 404, errors.New("浏览器工作空间已过期，请刷新页面"))
			return
		}

		var oldest string
		var oldestTime time.Time
		for id, entry := range sessions {
			entry.lab.mu.Lock()
			active := entry.lab.current.Status == "compiling" || entry.lab.current.Status == "running"
			entry.lab.mu.Unlock()
			if active {
				continue
			}
			if now.Sub(entry.lastUsed) > retention {
				delete(sessions, id)
				continue
			}
			if oldest == "" || entry.lastUsed.Before(oldestTime) {
				oldest, oldestTime = id, entry.lastUsed
			}
		}
		if len(sessions) == capacity && oldest != "" {
			delete(sessions, oldest)
		}
		var token [32]byte
		if _, err := rand.Read(token[:]); err != nil {
			mu.Unlock()
			bad(w, 500, errors.New("无法创建浏览器工作空间"))
			return
		}
		id := hex.EncodeToString(token[:])
		lab := &server{workerSource: source, slots: slots}
		sessions[id] = browserSession{lab: lab, lastUsed: now}
		mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: id, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
		action(lab, w, r)
	}
}
func main() {
	addr := flag.String("addr", "127.0.0.1:8088", "HTTP listening address")
	drafts := flag.String("drafts", "", "workspace draft file")
	public := flag.Bool("public", os.Getenv("CONSENSUS_PUBLIC") == "1", "isolate public browser workspaces")
	pages := flag.Bool("pages-metadata", false, "write the browser lab metadata to stdout")
	flag.Parse()
	if !*public && *drafts == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Fatal(err)
		}
		*drafts = filepath.Join(home, ".consensus-lab-drafts.json")
	}
	source, err := assets.ReadFile("worker/main.go")
	if err != nil {
		log.Fatal(err)
	}
	if *pages {
		if err := writePagesMetadata(string(source)); err != nil {
			log.Fatal(err)
		}
		return
	}
	web, err := fs.Sub(assets, "web")
	if err != nil {
		log.Fatal(err)
	}
	s := server{draftFile: *drafts, workerSource: string(source)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/exercises", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, exercises) })
	mux.HandleFunc("GET /api/source", s.source)
	bind := func(action func(*server, http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { action(&s, w, r) }
	}
	if *public {
		workspace := publicWorkspaces(string(source))
		bind = func(action func(*server, http.ResponseWriter, *http.Request)) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { workspace(w, r, action) }
		}
	}
	mux.HandleFunc("POST /api/run", bind((*server).start))
	mux.HandleFunc("GET /api/run", bind((*server).state))
	mux.HandleFunc("GET /api/drafts", bind((*server).drafts))
	mux.HandleFunc("PUT /api/drafts", bind((*server).drafts))
	mux.Handle("/", http.FileServer(http.FS(web)))
	httpServer := &http.Server{Addr: *addr, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'self'; form-action 'none'")
		mux.ServeHTTP(w, r)
	})}
	log.Printf("Go 共识实验启动于 %s", *addr)
	log.Fatal(httpServer.ListenAndServe())
}
