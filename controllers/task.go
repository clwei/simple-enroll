package controllers

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/360EntSecGroup-Skylar/excelize"
	"github.com/clwei/simple-enroll/models"
	"github.com/flosch/pongo2"
	"github.com/labstack/echo/v5"
)

// TaskController 選課任務
type TaskController struct {
	ControllInterface
}

// RegisterRoutes ...
func (t *TaskController) RegisterRoutes(prefix string) {
	g := e.Group(prefix)
	g.AddRoute(echo.Route{Method: http.MethodGet, Path: "", Name: "taskList", Handler: t.taskList})
	g.GET("create/", t.taskForm, requireStaff)
	g.POST("create/", t.taskFormSubmit, requireStaff)
	gt := g.Group(":tid/", requireValidTaskID)
	gt.GET("", t.taskLogin, requireValidTime)
	gt.POST("", t.taskSubmit, requireValidTime)
	gt.GET("edit/", t.taskForm, requireStaff)
	gt.POST("edit/", t.taskFormSubmit, requireStaff)
	gt.GET("delete/", t.taskDelete, requireStaff)
	gt.POST("delete/", t.taskDelete, requireStaff)
	gt.GET("view/", t.taskView, requireStaff)
	gt.GET("view/enroll/", t.taskViewEnroll, requireStaff)
	gt.AddRoute(echo.Route{Method: http.MethodGet, Path: "view/enroll/:username/", Name: "taskViewEnrollUser", Handler: t.taskViewEnrollUser, Middlewares: []echo.MiddlewareFunc{requireStaff}})
	gt.AddRoute(echo.Route{Method: http.MethodPost, Path: "view/enroll/:username/", Name: "taskViewEnrollUser", Handler: t.taskViewEnrollUser, Middlewares: []echo.MiddlewareFunc{requireStaff}})
	gt.AddRoute(echo.Route{Method: http.MethodGet, Path: "view/dispatch/", Name: "dispatchList", Handler: t.taskViewDispatch, Middlewares: []echo.MiddlewareFunc{requireStaff}})
	gt.POST("view/dispatch/", t.taskViewDispatch, requireStaff)
	gt.GET("view/dispatch/:did/", t.taskViewDispatchItem, requireStaff)
	gt.GET("view/dispatch/:did/delete/", t.taskViewDispatchItemDelete, requireStaff)
	gt.POST("view/dispatch/:did/delete/", t.taskViewDispatchItemDelete, requireStaff)
	gt.GET("view/dispatch/:did/download/", t.taskViewDispatchItemDownload, requireStaff)
}

func (t *TaskController) taskList(c *echo.Context) error {
	tasks := []models.Task{}
	user := getCurrUser(c)
	sql := "SELECT * FROM task"
	if !user.IsStaff && !user.IsAdmin {
		sql += " WHERE tstart <= now() AND now() <= tend"
	}
	sql += " ORDER BY tstart desc"
	if err := db.Select(&tasks, sql); err != nil {
		fmt.Println(sql, err)
	}
	data := pongo2.Context{
		"tasks": tasks,
	}
	return c.Render(http.StatusOK, "task/index.html", data)
}

func (t *TaskController) getTaskByParam(c *echo.Context, param string) (task models.Task) {
	tidParam := c.Param(param)
	if tid, err := strconv.Atoi(tidParam); err != nil {
		// fmt.Println("tidParam =", tidParam)
		if tidParam != "" {
			addAlertFlash(c, AlertDanger, "參數型態錯誤！")
		}
	} else if err = db.Get(&task, fmt.Sprintf("SELECT * FROM task WHERE id=%d", tid)); err != nil {
		addAlertFlash(c, AlertDanger, "無此選課任務！！")
	}
	return task
}

func (t *TaskController) taskLogin(c *echo.Context) error {
	task := c.Get("task").(models.Task)
	data := pongo2.Context{
		"task": task,
	}
	return c.Render(http.StatusOK, "task/login.html", data)
}

// TaskCourse ...
type TaskCourse struct {
	Name       string `json:"Name"`
	lowerbound int    `json:"lowerbound"`
	upperbound int    `json:"upperbound"`
}

// getTaskCourseList 取得選課任務的課程清單
//
//	task: 選課任務
//	filter: 要過濾掉的課程名稱
func getTaskCourseList(task models.Task, filter []string) (courses []TaskCourse) {
	smap := map[string]bool{}
	for _, course := range filter {
		smap[course] = true
	}
	// courses: 學生可選課程(去除已選課程)
	lines := strings.Split(task.Courses, "\r\n")
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if _, ok := smap[fields[0]]; !ok {
			lowerbound, _ := strconv.Atoi(fields[1])
			upperbound, _ := strconv.Atoi(fields[2])
			courses = append(courses, TaskCourse{fields[0], lowerbound, upperbound})
		}
	}
	return courses
}

func (t *TaskController) taskSubmit(c *echo.Context) error {
	task := c.Get("task").(models.Task)
	username := strings.TrimSpace(c.FormValue("username"))
	selection := strings.TrimSpace(c.FormValue("selection"))
	// 學生送出選課結果
	if selection != "" {
		enrollment := models.Enrollment{
			Tid:       task.ID,
			Sid:       username,
			Selection: selection,
		}
		sql := `INSERT INTO public.enrollment(tid, sid, selection)
                    VALUES(:tid, :sid, :selection)
                    ON CONFLICT(tid, sid) DO UPDATE
                    SET selection = EXCLUDED.selection`
		if _, err := db.NamedExec(sql, enrollment); err != nil {
			fmt.Println("\n\n** taskSubmit ** insert error =", err)
		}
		return c.Redirect(http.StatusSeeOther, "/task/")
	}
	// 學生登入
	data := pongo2.Context{
		"task": task,
	}
	passwd := strings.TrimSpace(c.FormValue("passwd"))
	stumap := parseStudent(task.Students)
	forbid := parseStudent(task.Forbidden)
	if stu, ok := stumap[username]; ok && passwd == stu.IDno {
		// 是否在禁止選課名單中？
		if fstu, ok := forbid[username]; ok {
			addAlertFlash(c, AlertDanger, "抱歉！您被禁止參與此項選課/選社任務，禁止原因為「"+fstu.IDno+"」")
			return c.Render(http.StatusOK, "task/login.html", data)
		}
		// 通過帳號密碼驗設證
		enrollment := models.Enrollment{}
		if err := db.Get(&enrollment, "SELECT * FROM enrollment WHERE tid = $1 AND sid = $2", task.ID, username); err != nil {
		}
		// scourses: 學生已選課程
		var scourses []string
		if enrollment.Selection != "" {
			scourses = strings.Split(enrollment.Selection, ",")
		}
		courses := getTaskCourseList(task, scourses)
		data["courses"] = courses
		data["stu"] = stu
		data["username"] = username
		data["selection"] = enrollment.Selection
		data["scourses"] = scourses
		return c.Render(http.StatusOK, "task/enroll.html", data)
	}
	// 登入失敗!!
	addAlertFlash(c, AlertDanger, "學號或身分證號有誤！請重新登入！")
	return c.Render(http.StatusOK, "task/login.html", data)
}

// ---------------------------------------------------------------------------
// 以下需行政人員或管理員權限
// ---------------------------------------------------------------------------
func (t *TaskController) taskForm(c *echo.Context) error {
	task := c.Get("task").(models.Task)
	opTitle := "新增選課任務"
	if task.ID > 0 {
		opTitle = "修改選課任務"
	} else {
		// task.ID == 0 => 新增選課任務，預先填入選課起迄時間
		task.Tstart = time.Now()
		task.Tend = task.Tstart.AddDate(0, 0, 7)
	}
	data := pongo2.Context{
		"title": opTitle,
		"task":  task,
	}
	return c.Render(http.StatusOK, "task/form.html", data)
}

func trimHeaderAndSpace(src string, headerPrefix string) (dst string) {
	dst = strings.TrimSpace(src)
	lines := strings.Split(dst, "\r\n")
	if strings.HasPrefix(lines[0], headerPrefix) {
		dst = strings.Join(lines[1:], "\n")
	}
	return dst
}

func (t *TaskController) taskFormSubmit(c *echo.Context) (err error) {
	task := c.Get("task").(models.Task)
	c.Bind(&task)
	task.Tstart, _ = time.Parse("2006-01-02 15:04-0700", c.FormValue("tstart")+"+0800")
	task.Tend, _ = time.Parse("2006-01-02 15:04-0700", c.FormValue("tend")+"+0800")
	task.Students = trimHeaderAndSpace(task.Students, "學號")
	task.Courses = trimHeaderAndSpace(task.Courses, "課程名稱")
	task.Forbidden = trimHeaderAndSpace(task.Forbidden, "學號")

	var sql string
	if task.ID > 0 {
		sql = `UPDATE task SET (title, vnum, tstart, tend, description, students, courses, forbidden) = (:title, :vnum, :tstart, :tend, :description, :students, :courses, :forbidden) WHERE id=:id`
	} else {
		sql = `INSERT INTO task(title, vnum, tstart, tend, description, students, courses, forbidden) VALUES(:title, :vnum, :tstart, :tend, :description, :students, :courses, :forbidden)`
	}
	if _, err := db.NamedExec(sql, task); err != nil {
		//
	}
	return c.Redirect(http.StatusSeeOther, "/task/")
}

func (t *TaskController) taskDelete(c *echo.Context) (err error) {
	task := c.Get("task").(models.Task)
	if c.Request().Method == http.MethodPost {
		db.NamedExec(`DELETE FROM task WHERE id = :id`, task)
		db.NamedExec(`DELETE FROM enrollment WHERE tid = :id`, task)
		db.NamedExec(`DELETE FROM dispatch WHERE tid = :tid`, task)
		return c.Redirect(http.StatusSeeOther, "/task/")
	}
	data := pongo2.Context{
		"task": task,
	}
	return c.Render(http.StatusOK, "task/confirm_delete.html", data)
}

// Student ...
type Student struct {
	Sid    string // 學號
	Cno    string // 班級
	Seat   string // 座號
	Name   string // 姓名
	IDno   string // 身分證號
	VIndex int    // 選課分發志願
}

// StuMap ...
type StuMap map[string]*Student

func parseStudent(raw string) StuMap {
	smap := StuMap{}
	lines := strings.Split(raw, "\r\n")
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) > 1 {
			stu := Student{fields[0], fields[1], fields[2], fields[3], fields[4], 0}
			smap[stu.Sid] = &stu
		}
	}
	return smap
}

// StudentEnroll ...
type StudentEnroll struct {
	Student
	Selection []string
}

func getStudentEnrollments(task models.Task) (pool []StudentEnroll, estu []Student) {
	enrollments := []models.Enrollment{}
	db.Select(&enrollments, `SELECT * FROM enrollment WHERE tid = $1`, task.ID)
	smap := parseStudent(task.Students)
	forbid := parseStudent(task.Forbidden)
	for sid := range forbid {
		delete(smap, sid)
	}
	for _, enroll := range enrollments {
		// 選課資料的人員若不在學生名單裡，則略過其選課資料
		if _, ok := smap[enroll.Sid]; !ok {
			continue
		}
		// 若已先選課，事後被排入排除名單，則略過其選課資料
		if _, ok := forbid[enroll.Sid]; ok {
			continue
		}
		selection := strings.Split(enroll.Selection, ",")
		if len(selection) > task.Vnum {
			selection = selection[:task.Vnum]
		}
		pool = append(pool, StudentEnroll{*smap[enroll.Sid], selection})
		delete(smap, enroll.Sid)
	}
	for _, stu := range smap {
		estu = append(estu, *stu)
	}
	sort.SliceStable(estu, func(i, j int) bool {
		if estu[i].Cno == estu[j].Cno {
			return estu[i].Seat < estu[j].Seat
		}
		return estu[i].Cno < estu[j].Cno
	})
	return pool, estu
}

func (t *TaskController) taskView(c *echo.Context) (err error) {
	task := c.Get("task").(models.Task)
	pool, _ := getStudentEnrollments(task)
	courses := getTaskCourseList(task, []string{})
	courseStat := map[string][]int{}
	for _, c := range courses {
		courseStat[c.Name] = make([]int, task.Vnum)
	}
	for _, e := range pool {
		for i, c := range e.Selection {
			if i < task.Vnum {
				if _, ok := courseStat[c]; ok {
					courseStat[c][i]++
				} else {
					fmt.Println(e)
					fmt.Println("\t", i, c)
				}
			}
		}
	}
	seq := make([]int, task.Vnum)
	for i := 0; i < task.Vnum; i++ {
		seq[i] = i + 1
	}
	data := pongo2.Context{
		"task":       task,
		"seq":        seq,
		"courseStat": courseStat,
	}
	return c.Render(http.StatusOK, "task/view.html", data)
}

func (t *TaskController) taskViewEnroll(c *echo.Context) (err error) {
	task := c.Get("task").(models.Task)
	course_definition := getTaskCourseList(task, []string{})
	courses := []string{}
	for _, c := range course_definition {
		courses = append(courses, c.Name)
	}
	pool, estu := getStudentEnrollments(task)
	sort.SliceStable(pool, func(i, j int) bool {
		if pool[i].Cno == pool[j].Cno {
			return pool[i].Seat < pool[j].Seat
		}
		return pool[i].Cno < pool[j].Cno
	})
	total := len(pool) + len(estu)
	seq := make([]int, task.Vnum)
	for i := 0; i < task.Vnum; i++ {
		seq[i] = i + 1
	}
	data := pongo2.Context{
		"task":    task,
		"seq":     seq,
		"courses": courses,
		"pool":    pool,
		"estu":    estu,
		"total":   total,
	}
	return c.Render(http.StatusOK, "task/view_enroll.html", data)
}

func (t *TaskController) taskViewEnrollUser(c *echo.Context) (err error) {
	task := c.Get("task").(models.Task)
	username := c.Param("username")
	selection := strings.TrimSpace(c.FormValue("selection"))
	// 學生送出選課結果
	if selection != "" {
		enrollment := models.Enrollment{
			Tid:       task.ID,
			Sid:       username,
			Selection: selection,
		}
		sql := `INSERT INTO public.enrollment(tid, sid, selection)
                    VALUES(:tid, :sid, :selection)
                    ON CONFLICT(tid, sid) DO UPDATE
                    SET selection = EXCLUDED.selection`
		if _, err := db.NamedExec(sql, enrollment); err != nil {
			fmt.Println("\n\n** taskSubmit ** insert error =", err)
		}
		return c.Redirect(http.StatusSeeOther, "/task/")
	}
	data := pongo2.Context{
		"task": task,
	}
	stumap := parseStudent(task.Students)
	if stu, ok := stumap[username]; ok {
		// 通過帳號密碼驗設證
		enrollment := models.Enrollment{}
		if err := db.Get(&enrollment, "SELECT * FROM enrollment WHERE tid = $1 AND sid = $2", task.ID, username); err != nil {
		}
		// scourses: 學生已選課程
		var scourses []string
		if enrollment.Selection != "" {
			scourses = strings.Split(enrollment.Selection, ",")
		}
		courses := getTaskCourseList(task, scourses)
		data["courses"] = courses
		data["stu"] = stu
		data["username"] = username
		data["selection"] = enrollment.Selection
		data["scourses"] = scourses
		return c.Render(http.StatusOK, "task/enroll.html", data)
	}
	addAlertFlash(c, AlertDanger, "學號有誤！")
	return c.Redirect(http.StatusSeeOther, "/task/")
}

//---------------------------------------------------------------------------
// 選課分發（最小費用最大流 Min-Cost Max-Flow 演算法）
//---------------------------------------------------------------------------

// CourseDispatchNode ...
type CourseDispatchNode struct {
	TaskCourse
	Fixed      []Student // 確認選修名單
	Susp       []Student // 考慮選修名單（保留欄位以相容既有 JSON 格式與 template）
	EmptySlots int       // 剩餘空缺
}

// EVScore ...
type EVScore struct {
	Count    []int   // 每個志願的分發人數
	Score    int     // 總分發志願權重(志願序*分發人數的加總)
	AvgScore float32 // 平均分發志願序
	Success  int     // 成功分發人數
	Failed   int     // 分發失敗人數
}

// CourseDispatchResult ...
type CourseDispatchResult struct {
	ev      EVScore
	result  []CourseDispatchNode
	waiting []StudentEnroll
}

// mcmfEdge 最小費用最大流的邊
type mcmfEdge struct {
	to   int
	rev  int
	cap  int
	cost int
}

// mcmfGraph 最小費用最大流圖結構（使用 SPFA 尋找最短增廣路徑）
type mcmfGraph struct {
	n   int
	adj [][]mcmfEdge
}

func newMCMFGraph(n int) *mcmfGraph {
	return &mcmfGraph{
		n:   n,
		adj: make([][]mcmfEdge, n),
	}
}

func (g *mcmfGraph) addEdge(from, to, cap, cost int) {
	g.adj[from] = append(g.adj[from], mcmfEdge{to: to, rev: len(g.adj[to]), cap: cap, cost: cost})
	g.adj[to] = append(g.adj[to], mcmfEdge{to: from, rev: len(g.adj[from]) - 1, cap: 0, cost: -cost})
}

func (g *mcmfGraph) minCostMaxFlow(s, t int) (int, int) {
	const inf = int(1e15)
	flow := 0
	cost := 0
	dist := make([]int, g.n)
	inQueue := make([]bool, g.n)
	prevNode := make([]int, g.n)
	prevEdge := make([]int, g.n)

	for {
		for i := 0; i < g.n; i++ {
			dist[i] = inf
			inQueue[i] = false
		}
		dist[s] = 0
		queue := []int{s}
		inQueue[s] = true

		for len(queue) > 0 {
			u := queue[0]
			queue = queue[1:]
			inQueue[u] = false
			for i, e := range g.adj[u] {
				if e.cap > 0 && dist[u]+e.cost < dist[e.to] {
					dist[e.to] = dist[u] + e.cost
					prevNode[e.to] = u
					prevEdge[e.to] = i
					if !inQueue[e.to] {
						queue = append(queue, e.to)
						inQueue[e.to] = true
					}
				}
			}
		}

		if dist[t] == inf {
			break
		}

		// 計算這條增廣路徑的最大可增流量
		push := inf
		for v := t; v != s; v = prevNode[v] {
			e := g.adj[prevNode[v]][prevEdge[v]]
			if e.cap < push {
				push = e.cap
			}
		}

		// 更新殘留網路
		for v := t; v != s; v = prevNode[v] {
			u := prevNode[v]
			ei := prevEdge[v]
			g.adj[u][ei].cap -= push
			rev := g.adj[u][ei].rev
			g.adj[v][rev].cap += push
		}

		flow += push
		cost += push * dist[t]
	}

	return flow, cost
}

// _taskDispatch 使用最小費用最大流 (Min-Cost Max-Flow) 進行全域最佳化分發
//   - lowerAvg == true : 使用平方懲罰權重 (k^2)，優先避免學生掉到後段志願
//   - lowerAvg == false: 使用線性志願權重 (k)，追求平均志願序最低
func _taskDispatch(task models.Task, forcedDispatch bool, lowerAvg bool) CourseDispatchResult {
	courses := getTaskCourseList(task, []string{})
	enrolls, _ := getStudentEnrollments(task)
	smap := parseStudent(task.Students)
	forbid := parseStudent(task.Forbidden)

	// 排除禁止選修名單
	for sid := range forbid {
		delete(smap, sid)
	}

	// 建立所有有效學生的清單與志願表
	enrollMap := map[string]StudentEnroll{}
	for sid, stu := range smap {
		enrollMap[sid] = StudentEnroll{*stu, []string{}}
	}
	for _, enroll := range enrolls {
		enrollMap[enroll.Sid] = enroll
	}

	stuList := make([]StudentEnroll, 0, len(enrollMap))
	for _, e := range enrollMap {
		stuList = append(stuList, e)
	}
	// 隨機打亂學生順序，確保同分平手時具有隨機公平性
	rand.Shuffle(len(stuList), func(i, j int) {
		stuList[i], stuList[j] = stuList[j], stuList[i]
	})

	// 初始化課程分發節點
	cdm := map[string]*CourseDispatchNode{}
	courseIdxMap := map[string]int{}
	for i, course := range courses {
		cdm[course.Name] = &CourseDispatchNode{course, []Student{}, []Student{}, course.upperbound}
		courseIdxMap[course.Name] = i
	}

	// 建立流網路節點索引
	// 0: 源點 S
	// 1 .. numStudents: 學生節點
	// 1+numStudents .. numStudents+numCourses: 課程節點
	// 1+numStudents+numCourses: 匯點 T
	numStudents := len(stuList)
	numCourses := len(courses)
	src := 0
	stuOffset := 1
	courseOffset := stuOffset + numStudents
	sink := courseOffset + numCourses
	g := newMCMFGraph(sink + 1)

	// 記錄「學生 -> 課程」邊的資訊以便分發後還原結果
	type stuEdgeRef struct {
		stuNodeIdx int
		edgeIdx    int
		courseName string
		vIndex     int // 1-based 志願序
	}
	edgeRefs := []stuEdgeRef{}

	for i, enroll := range stuList {
		stuNode := stuOffset + i
		// S -> 學生，容量 1，費用 0
		g.addEdge(src, stuNode, 1, 0)

		seen := map[string]bool{}
		for vi, cname := range enroll.Selection {
			if vi >= task.Vnum {
				break
			}
			cidx, ok := courseIdxMap[cname]
			if !ok || seen[cname] {
				continue
			}
			seen[cname] = true

			k := vi + 1
			// 費用函數：lowerAvg 啟用時用平方懲罰 (k*k) 減少後段志願；否則用線性 (k)
			w := k
			if lowerAvg {
				w = k * k
			}

			courseNode := courseOffset + cidx
			edgeIdx := len(g.adj[stuNode])
			g.addEdge(stuNode, courseNode, 1, w)
			edgeRefs = append(edgeRefs, stuEdgeRef{
				stuNodeIdx: stuNode,
				edgeIdx:    edgeIdx,
				courseName: cname,
				vIndex:     k,
			})
		}
	}

	// 課程 -> T，拆成 lowerbound 與 upperbound-lowerbound 兩條邊
	// 未達開課下限的名額給予微幅優惠 (-1)，在不影響學生最大分發人數與主要志願排序的前提下，優先誘導補足開課人數
	for i, course := range courses {
		courseNode := courseOffset + i
		lb := course.lowerbound
		ub := course.upperbound
		if lb < 0 {
			lb = 0
		}
		if lb > ub {
			lb = ub
		}
		if lb > 0 {
			g.addEdge(courseNode, sink, lb, -1)
		}
		if ub-lb > 0 {
			g.addEdge(courseNode, sink, ub-lb, 0)
		}
	}

	// 執行最小費用最大流，一次求出全域最佳解
	g.minCostMaxFlow(src, sink)

	// 還原分發結果
	waitingQueue := map[string]StudentEnroll{}
	for sid, e := range enrollMap {
		waitingQueue[sid] = e
	}

	for _, ref := range edgeRefs {
		e := g.adj[ref.stuNodeIdx][ref.edgeIdx]
		if e.cap == 0 {
			// 這條邊有流過 => 該生成功分發至該課程
			enroll := stuList[ref.stuNodeIdx-stuOffset]
			stu := enroll.Student
			stu.VIndex = ref.vIndex
			cdm[ref.courseName].Fixed = append(cdm[ref.courseName].Fixed, stu)
			delete(waitingQueue, stu.Sid)
		}
	}

	// 啟用強制分發：將尚未分發的人優先分發至未達開課下限或尚有空缺的課程
	if forcedDispatch {
		availableCourses := []string{}
		for _, cdn := range cdm {
			if len(cdn.Fixed) < cdn.upperbound {
				availableCourses = append(availableCourses, cdn.Name)
			}
		}
		for sid := range waitingQueue {
			if len(availableCourses) == 0 {
				break
			}
			// 每處理完一人，重新排序課程（未額滿優先，其次離 lowerbound 缺口最大者優先）
			sort.SliceStable(availableCourses, func(i, j int) bool {
				ni, nj := cdm[availableCourses[i]], cdm[availableCourses[j]]
				if (len(ni.Fixed) < ni.upperbound) != (len(nj.Fixed) < nj.upperbound) {
					return len(ni.Fixed) < ni.upperbound
				}
				return len(ni.Fixed)-ni.lowerbound < len(nj.Fixed)-nj.lowerbound
			})
			target := availableCourses[0]
			if len(cdm[target].Fixed) >= cdm[target].upperbound {
				break
			}
			stu := *smap[sid]
			stu.VIndex = task.Vnum + 1
			cdm[target].Fixed = append(cdm[target].Fixed, stu)
			delete(waitingQueue, sid)
		}
	}

	// 統計評估分數與課程剩餘空缺
	ev := EVScore{}
	ev.Count = make([]int, task.Vnum+1)
	for _, cdn := range cdm {
		cdn.EmptySlots = cdn.upperbound - len(cdn.Fixed)
		if cdn.EmptySlots < 0 {
			cdn.EmptySlots = 0
		}
		for _, stu := range cdn.Fixed {
			ev.Score += stu.VIndex
			if stu.VIndex-1 >= 0 && stu.VIndex-1 < len(ev.Count) {
				ev.Count[stu.VIndex-1]++
			}
		}
		ev.Success += len(cdn.Fixed)
	}

	ev.Failed = len(waitingQueue)
	if ev.Success > 0 {
		ev.AvgScore = float32(ev.Score) / float32(ev.Success)
	}

	// 將 map 轉為 slice 以便在 template 中使用
	result := []CourseDispatchNode{}
	for _, p := range cdm {
		result = append(result, *p)
	}
	// 未分發名單 map 轉 slice
	waiting := []StudentEnroll{}
	for _, wq := range waitingQueue {
		waiting = append(waiting, wq)
	}
	return CourseDispatchResult{ev, result, waiting}
}

type TmpDispatch struct {
	models.Dispatch
	LowerAvg bool `form:"loweravg"`
}

func (t *TaskController) taskViewDispatch(c *echo.Context) (err error) {
	task := c.Get("task").(models.Task)
	if c.Request().Method == http.MethodPost {
		var dispatch TmpDispatch
		c.Bind(&dispatch)

		// 使用最小費用最大流 (MCMF) 一次即可求得全域最佳解
		bestDispatch := _taskDispatch(task, dispatch.Forced, dispatch.LowerAvg)
		waiting := bestDispatch.waiting
		ev := bestDispatch.ev

		// 將課程選修名單依班級座號排序，以方便 Template 顯示
		result := []CourseDispatchNode{}
		for _, p := range bestDispatch.result {
			sort.SliceStable(p.Fixed, func(i, j int) bool {
				return (p.Fixed[i].Cno < p.Fixed[j].Cno) || ((p.Fixed[i].Cno == p.Fixed[j].Cno) && p.Fixed[i].Seat < p.Fixed[j].Seat)
			})
			result = append(result, p)
		}

		sort.SliceStable(waiting, func(i, j int) bool {
			return (waiting[i].Cno < waiting[j].Cno) || ((waiting[i].Cno == waiting[j].Cno) && (waiting[i].Seat < waiting[j].Seat))
		})

		// 將結果轉為 JSON 字串，以便儲存在資料庫中
		dt := map[string]interface{}{
			"waiting": waiting,
			"result":  result,
			"ev":      ev,
		}
		dd, _ := json.Marshal(dt)
		dispatch.Tid = task.ID
		dispatch.Data = string(dd)
		sql := `INSERT INTO dispatch(tid, data, forced) VALUES (:tid, :data, :forced)`
		if _, err := db.NamedExec(sql, dispatch); err != nil {
			fmt.Println("Result insert error = ", err)
		}
	}
	// 取出分發紀錄列表
	dispatches := []models.Dispatch{}
	if err := db.Select(&dispatches, `SELECT * FROM dispatch WHERE tid = $1 ORDER BY created DESC`, task.ID); err != nil {
		fmt.Println(err)
	}
	result := []map[string]interface{}{}
	// 將紀錄中的 JSON 字串轉回資料結構
	for _, di := range dispatches {
		ee := map[string]interface{}{}
		json.Unmarshal([]byte(di.Data), &ee)
		ee["ID"] = di.ID
		ee["Created"] = di.Created
		ee["Forced"] = di.Forced
		result = append(result, ee)
	}

	seq := make([]int, task.Vnum)
	for i := 0; i < task.Vnum; i++ {
		seq[i] = i + 1
	}

	data := pongo2.Context{
		"task":   task,
		"seq":    seq,
		"result": result,
	}
	return c.Render(http.StatusOK, "task/view_dispatch.html", data)
}

func (t *TaskController) taskViewDispatchItem(c *echo.Context) (err error) {
	task := c.Get("task")
	didParam := c.Param("did")
	dispatch := models.Dispatch{}
	if did, err := strconv.Atoi(didParam); err != nil {
		addAlertFlash(c, AlertDanger, "參數型態錯誤！")
	} else if err = db.Get(&dispatch, `SELECT * FROM dispatch WHERE id = $1`, did); err != nil {
		addAlertFlash(c, AlertDanger, "無此分發結果！！")
	}
	result := map[string]interface{}{}
	json.Unmarshal([]byte(dispatch.Data), &result)
	result["Created"] = dispatch.Created
	data := pongo2.Context{
		"task":    task,
		"result":  result,
		"created": dispatch.Created,
	}
	return c.Render(http.StatusOK, "task/view_dispatch_item.html", data)
}

func (t *TaskController) taskViewDispatchItemDownload(c *echo.Context) (err error) {
	task := c.Get("task").(models.Task)
	didParam := c.Param("did")
	dispatch := models.Dispatch{}
	if did, err := strconv.Atoi(didParam); err != nil {
		addAlertFlash(c, AlertDanger, "參數型態錯誤！")
	} else if err = db.Get(&dispatch, `SELECT * FROM dispatch WHERE id = $1`, did); err != nil {
		addAlertFlash(c, AlertDanger, "無此分發結果！！")
	}
	result := map[string]interface{}{}
	json.Unmarshal([]byte(dispatch.Data), &result)
	tmp, _ := json.Marshal(result["result"])
	r := []CourseDispatchNode{}
	json.Unmarshal(tmp, &r)
	tmp, _ = json.Marshal(result["waiting"])
	w := []StudentEnroll{}
	json.Unmarshal(tmp, &w)
	f := excelize.NewFile()
	failSheet := "分發失敗名單"
	f.SetSheetName(f.GetSheetName(1), failSheet)
	f.SetSheetRow(failSheet, "A1", &[]string{"班級", "座號", "學號", "姓名"})
	for rid, stu := range w {
		f.SetSheetRow(failSheet, fmt.Sprintf("A%d", rid+2), &[]interface{}{stu.Cno, stu.Seat, stu.Sid, stu.Name})
	}
	for _, cr := range r {
		f.NewSheet(cr.Name)
		f.SetSheetRow(cr.Name, "A1", &[]string{"班級", "座號", "學號", "姓名", "分發志願序"})
		for di, stu := range cr.Fixed {
			f.SetSheetRow(cr.Name, fmt.Sprintf("A%d", di+2), &[]interface{}{stu.Cno, stu.Seat, stu.Sid, stu.Name, stu.VIndex})
		}
	}
	fname := fmt.Sprintf("%s@%s.xlsx", task.Title, dispatch.Created.Format("2006-01-02_15-04"))
	f.SaveAs("static/" + fname)
	err = c.Attachment("static/"+fname, fname)
	os.Remove("static/" + fname)
	return err
}

func (t *TaskController) taskViewDispatchItemDelete(c *echo.Context) (err error) {
	task := c.Get("task").(models.Task)
	didParam := c.Param("did")
	dispatch := models.Dispatch{}
	if did, err := strconv.Atoi(didParam); err != nil {
		addAlertFlash(c, AlertDanger, "參數型態錯誤！")
	} else if err = db.Get(&dispatch, `SELECT * FROM dispatch WHERE id = $1`, did); err != nil {
		addAlertFlash(c, AlertDanger, "無此分發結果！！")
	} else {
		if c.Request().Method == http.MethodPost {
			db.NamedExec(`DELETE FROM dispatch WHERE id = :id`, dispatch)
			url, _ := e.Router().Routes().Reverse("dispatchList", task.ID, dispatch.ID)
			return c.Redirect(http.StatusSeeOther, url)
		}
		data := pongo2.Context{
			"task":     task,
			"dispatch": dispatch,
		}
		return c.Render(http.StatusOK, "task/confirm_dispatch_delete.html", data)
	}
	return c.Render(http.StatusNotFound, "base.html", pongo2.Context{})
}
