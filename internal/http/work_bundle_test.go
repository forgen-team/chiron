package httpapi

import (
	"fmt"
	"net/http"
	"testing"
)

func TestWorkAPIBundleAndHolidays(t *testing.T) {
	h := workRouter(t)
	a := mustCreate(t, h, "/v1/members", `{"displayName":"민수","principlesAck":true,"jobFamily":"dev"}`)["id"].(string)
	b := mustCreate(t, h, "/v1/members", `{"displayName":"하늘","principlesAck":true,"jobFamily":"dev"}`)["id"].(string)
	typ := mustCreate(t, h, "/v1/work/types", `{"label":"백엔드 기능"}`)["key"].(string)

	body := fmt.Sprintf(`{"tasks":[{"title":"웹훅","typeKey":%[1]q,"estimateHours":12},{"title":"환불","typeKey":%[1]q,"estimateHours":8}],
		"options":[[%[2]q,%[2]q],[%[2]q,%[3]q]],"start":"2026-12-01","seed":42}`, typ, a, b)
	rec, plan := call(t, h, http.MethodPost, "/v1/work/bundle/simulate", body)
	if rec.Code != http.StatusOK || len(plan["options"].([]any)) != 2 {
		t.Fatalf("bundle simulate %d %v", rec.Code, plan)
	}
	optA := plan["options"].([]any)[0].(map[string]any)
	if optA["label"] != "A" || optA["teamP90Date"] == "" {
		t.Fatalf("option A %v", optA)
	}

	fix := body[:len(body)-1] + `,"option":"B"}`
	rec, fixed := call(t, h, http.MethodPost, "/v1/work/bundle/fix", fix)
	if rec.Code != http.StatusCreated || len(fixed["forecasts"].([]any)) != 2 {
		t.Fatalf("bundle fix %d %v", rec.Code, fixed)
	}
	if rec, out := call(t, h, http.MethodPost, "/v1/work/bundle/fix", body); rec.Code != http.StatusBadRequest {
		t.Fatalf("fix without option: %d %v", rec.Code, out)
	}

	added := mustCreate(t, h, "/v1/work/holidays", `{"date":"2026-12-02","name":"창립기념일"}`)
	if hs := added["holidays"].([]any); len(hs) != 1 || hs[0].(map[string]any)["name"] != "창립기념일" {
		t.Fatalf("holidays %v", added)
	}
	if rec, out := call(t, h, http.MethodPost, "/v1/work/holidays", `{"date":"내일"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad date: %d %v", rec.Code, out)
	}
	if rec, _ := call(t, h, http.MethodDelete, "/v1/work/holidays/2026-12-02", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodDelete, "/v1/work/holidays/2026-12-02", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("delete twice: %d", rec.Code)
	}
}

// 일마다 시작일(startOn): 늦은 시작은 그 일의 끝나는 날을 늦추고, 없으면 예전 요청과 같고, 형식이 틀리면 400.
func TestWorkAPIPerTaskStartOn(t *testing.T) {
	h := workRouter(t)
	a := mustCreate(t, h, "/v1/members", `{"displayName":"민수","principlesAck":true,"jobFamily":"dev"}`)["id"].(string)
	typ := mustCreate(t, h, "/v1/work/types", `{"label":"백엔드 기능"}`)["key"].(string)
	bundle := func(second string) string {
		return fmt.Sprintf(`{"tasks":[{"title":"웹훅","typeKey":%[1]q,"estimateHours":12},{"title":"환불","typeKey":%[1]q,"estimateHours":8%[3]s}],
			"options":[[%[2]q,%[2]q],[%[2]q,%[2]q]],"start":"2026-12-01","seed":42}`, typ, a, second)
	}
	lastP90 := func(plan map[string]any) string {
		rows := plan["options"].([]any)[0].(map[string]any)["rows"].([]any)
		tasks := rows[0].(map[string]any)["tasks"].([]any)
		return tasks[len(tasks)-1].(map[string]any)["p90Date"].(string)
	}
	rec, plain := call(t, h, http.MethodPost, "/v1/work/bundle/simulate", bundle(""))
	if rec.Code != http.StatusOK {
		t.Fatalf("plain %d %v", rec.Code, plain)
	}
	rec, late := call(t, h, http.MethodPost, "/v1/work/bundle/simulate", bundle(`,"startOn":"2027-02-01"`))
	if rec.Code != http.StatusOK || lastP90(late) <= lastP90(plain) || lastP90(late) < "2027-02-01" {
		t.Fatalf("a later start must end later: %s → %s (%d)", lastP90(plain), lastP90(late), rec.Code)
	}
	if got := late["tasks"].([]any)[1].(map[string]any)["startOn"]; got != "2027-02-01" {
		t.Fatalf("the screen echoes the task's start: %v", got)
	}
	rec, early := call(t, h, http.MethodPost, "/v1/work/bundle/simulate", bundle(`,"startOn":"2026-11-01"`))
	if rec.Code != http.StatusOK || lastP90(early) != lastP90(plain) {
		t.Fatalf("a start before the bundle's changes nothing: %s vs %s", lastP90(early), lastP90(plain))
	}
	fix := bundle(`,"startOn":"2027-02-01"`)
	fix = fix[:len(fix)-1] + `,"option":"A"}`
	if rec, out := call(t, h, http.MethodPost, "/v1/work/bundle/fix", fix); rec.Code != http.StatusCreated {
		t.Fatalf("fix %d %v", rec.Code, out)
	}
	if rec, out := call(t, h, http.MethodPost, "/v1/work/bundle/simulate", bundle(`,"startOn":"내일"`)); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad startOn: %d %v", rec.Code, out)
	}

	single := fmt.Sprintf(`{"title":"웹훅","typeKey":%q,"estimateHours":12,"start":"2026-12-01","startOn":"2027-02-01","candidates":[%q],"seed":42}`, typ, a)
	rec, one := call(t, h, http.MethodPost, "/v1/work/simulate", single)
	if rec.Code != http.StatusOK || one["rows"].([]any)[0].(map[string]any)["p50Date"].(string) < "2027-02-01" {
		t.Fatalf("single with startOn %d %v", rec.Code, one)
	}
	if rec, out := call(t, h, http.MethodPost, "/v1/work/simulate", fmt.Sprintf(`{"title":"웹훅","typeKey":%q,"estimateHours":12,"startOn":"x","candidates":[%q]}`, typ, a)); rec.Code != http.StatusBadRequest {
		t.Fatalf("single bad startOn: %d %v", rec.Code, out)
	}
}
