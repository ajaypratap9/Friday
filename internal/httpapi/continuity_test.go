package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/httpapi"
	"github.com/ajay/friday/internal/tasks"
)

func TestDeskLiveDispatch(t *testing.T) {
	t.Setenv("FRIDAY_PROJECT_HOMES", "")
	srv, clk, db := setupHTTPTest(t)
	var launched []httpapi.TaskLaunchRequest
	srv.SetTaskLauncher(func(req httpapi.TaskLaunchRequest) { launched = append(launched, req) })
	post := func(path string, payload map[string]any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(payload)
		out := httptest.NewRecorder()
		srv.ServeHTTP(out, authedReq("POST", path, b))
		if out.Code != 200 {
			t.Fatalf("%s %d %s", path, out.Code, out.Body.String())
		}
		var r map[string]any
		if err := json.Unmarshal(out.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	chat := func(key, prompt string) map[string]any {
		return post("/v1/chat/dispatch", map[string]any{"thread_id": "original", "request_id": key, "prompt": prompt, "purpose": "task_dispatch"})
	}
	for i, prompt := range []string{"browser mat kholo", "Don't open the browser", "‘browser kholo’", "browser kaise kholte hain?", "what does open browser mean?"} {
		chat(fmt.Sprint("n", i), prompt)
	}
	if len(launched) != 0 {
		t.Fatal("negation launched", launched)
	}
	prompt := "BeUnwrapd ka homepage 360, 390 aur 1440 pixels par check karo. Overflow mile toh screenshot aur cause dikhao. Deploy mat karna."
	id := chat("layout", prompt)["task_id"]
	if id == nil || chat("layout", prompt)["task_id"] != id || len(launched) != 1 || launched[0].Prompt != prompt || launched[0].URL != "https://www.beunwrapd.in/" {
		t.Fatal("duplicate or wrong dispatch", launched)
	}
	ctx := t.Context()
	l, e := srv.LeaseLaunch(ctx, launched[0])
	if e != nil {
		t.Fatal(e)
	}
	if _, e = srv.LeaseLaunch(ctx, launched[0]); e == nil {
		t.Fatal("double lease")
	}
	check := func(op string, index, width int) map[string]any {
		proof := fmt.Sprintf(`{"widthPx":%d,"innerWidth":%d,"scrollWidth":%d,"overflowPx":0}`, width, width, width)
		return post("/v1/tasks/"+l.TaskID+"/checkpoint", map[string]any{"worker": l.Worker, "generation": l.Generation, "op": op, "action": "viewport", "index": index, "evidence": proof, "receipt": "verified measurements"})
	}
	check("measure", 1, 360)
	check("measure", 2, 390)
	clk.AdvanceMS(121000)
	for range 2 {
		if r := chat("again", "390 wala dobara karo, phir continue."); r["task_id"] != id || len(launched) != 1 {
			t.Fatal("duplicate revision", r, launched)
		}
	}
	l, e = srv.LeaseLaunch(ctx, launched[0])
	if e != nil {
		t.Fatal(e)
	}
	if r := check("read", 0, 0); r["repeat_width"] != float64(390) || r["cursor"] != float64(2) {
		t.Fatal(r)
	}
	check("measure", 3, 390)
	check("measure", 4, 1440)
	check("succeeded", 4, 1440)
	graph, e := tasks.NewGraphService(db).GetWorkGraph(ctx, l.Owner, l.TaskID)
	if e != nil || graph.Status != "completed" || len(graph.Nodes) != 4 || graph.Nodes[2].RetryCount != 1 {
		t.Fatal(graph, e)
	}
	selectTask := func(display string) string {
		r := post("/v1/desk/reference", map[string]any{"op": "select", "display_revision": display, "window": "win1", "thread_id": "original", "selected": id})
		return r["token"].(string)
	}
	token := selectTask("A")
	post("/v1/desk/reference", map[string]any{"op": "save", "thread_id": "original", "name": "flat", "token": token})
	ask := func(key, token string) string {
		r := post("/v1/chat/dispatch", map[string]any{"request_id": key, "thread_id": "original", "prompt": "iska second version dikhao", "selection_token": token})
		return r["reply_text"].(string)
	}
	if !strings.Contains(ask("valid", token), "390") {
		t.Fatal("no saved result")
	}
	fresh := selectTask("B")
	if !strings.Contains(ask("stale", token), "dobara") {
		t.Fatal("changed monitor accepted")
	}
	clk.AdvanceMS(31000)
	if !strings.Contains(ask("expired", fresh), "dobara") || len(launched) != 1 {
		t.Fatal("expired reference accepted")
	}
	if r := post("/v1/desk/reference", map[string]any{"op": "get", "thread_id": "original", "name": "flat"}); r["selected"] != id || r["token"] != "" {
		t.Fatal(r)
	}
}
