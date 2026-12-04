package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestDataSources(t *testing.T) {
	s := openPublicTestService(t)
	ctx := context.Background()
	state := func() string {
		v, err := s.Dispatch(ctx, "public", "list", Input{})
		if err != nil {
			t.Fatal(err)
		}
		return v.(ListResult).State
	}
	write := func(path, text string) {
		t.Helper()
		if _, err := s.Dispatch(ctx, "public", "write", Input{Path: path, Text: &text, IfInState: state()}); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	// Notes sharing fields, filed form copies, a CSV, pages that share only
	// a title, a folder with one note, and a CSV in a dot folder.
	write("service/jobs/fix-pump.md", "---\ntitle: Fix pump\nstate: open\ntype: Repair\ndue: 2026-11-10\nhours: 3\n---\nNotes.\n")
	write("service/jobs/paint.md", "---\ntitle: Paint\nstate: done\ntype: Repair\ntags: [inside, quick]\nhours: 2.5\n---\n")
	write("service/jobs/README.md", "About the jobs.\n")
	write("service/leave/public-pat-leave-2026-11-17T0900Z.md", "---\nform: leave\ntitle: \"Leave\"\nsubmittedBy: \"pat\"\nsubmittedAt: 2026-11-17T09:00:00Z\nstatus: complete\nanswers:\n  from: \"2026-12-01\"\n  days: \"3\"\n  paid: \"yes\"\n---\nbody\n")
	write("service/leave/public-sam-leave-2026-11-18T0900Z.md", "---\nform: leave\ntitle: \"Leave\"\nsubmittedBy: \"sam\"\nsubmittedAt: 2026-11-18T09:00:00Z\nstatus: complete\nanswers:\n  from: \"2026-12-24\"\n  days: \"1\"\n  paid: \"no\"\n---\nbody\n")
	write("Sales 2026.csv", "month,region,amount,start\n2026-09,North,100,08:30\n2026-10,South,50,9:00\n")
	write("guides/one.md", "---\ntitle: One\n---\nText.\n")
	write("guides/two.md", "---\ntitle: Two\ndescription: More\n---\nText.\n")
	write("lonely/only.md", "---\nstate: open\n---\n")
	write(".hidden/secret.csv", "a,b\n1,2\n")
	write("service/sales-2026.csv", "month,amount\n2026-09,1\n")
	write("service/sales_2026.csv", "month,amount\n2026-09,2\n")

	r := s.repos["public"]
	got, err := s.listDataSources(ctx, r, "public", "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, src := range got.Sources {
		names = append(names, src.Name+"="+src.Kind+":"+src.Path)
	}
	want := "sales_2026=csv:Sales 2026.csv service_jobs=notes:service/jobs/ service_leave=forms:service/leave/ service_sales_2026=csv:service/sales-2026.csv service_sales_2026_2=csv:service/sales_2026.csv"
	if strings.Join(names, " ") != want {
		t.Fatalf("sources:\n got %s\nwant %s", strings.Join(names, " "), want)
	}
	if leave := got.Sources[2]; len(leave.Forms) != 1 || leave.Forms[0] != "leave" || !strings.Contains(leave.Description, "leave") || leave.Capabilities[0] != "query" {
		t.Fatalf("leave: %+v", leave)
	}
	// A prefix keeps to a folder.
	if got, err := s.listDataSources(ctx, r, "public", "service/leave/"); err != nil || len(got.Sources) != 1 || got.Sources[0].Name != "service_leave" {
		t.Fatalf("prefix: %+v %v", got, err)
	}
	if _, err := s.listDataSources(ctx, r, "public", "service"); err == nil {
		t.Fatal("prefix without / accepted")
	}

	field := func(res DataSchemaResult, name string) DataField {
		t.Helper()
		for _, f := range res.Fields {
			if f.Name == name {
				return f
			}
		}
		t.Fatalf("no field %s in %+v", name, res.Fields)
		return DataField{}
	}
	// By name: a CSV's types.
	sales, err := s.dataSchema(ctx, r, "public", "", "sales_2026")
	if err != nil {
		t.Fatal(err)
	}
	if sales.Rows != 2 || sales.Source.Path != "Sales 2026.csv" || field(sales, "amount").Type != "number" || field(sales, "start").Type != "time" || field(sales, "region").Type != "text" || field(sales, "month").Type != "text" {
		t.Fatalf("sales: %+v", sales)
	}
	if ex := field(sales, "region").Examples; len(ex) != 2 || ex[0] != "North" {
		t.Fatalf("examples: %v", ex)
	}
	// A forms folder: answers are fields.
	leave, err := s.dataSchema(ctx, r, "public", "", "service_leave")
	if err != nil {
		t.Fatal(err)
	}
	if leave.Rows != 2 || field(leave, "from").Type != "date" || field(leave, "days").Type != "number" || field(leave, "paid").Type != "boolean" || field(leave, "file").Examples != nil {
		t.Fatalf("leave: %+v", leave)
	}
	// By path, including a folder that is not listed, and a list field.
	jobs, err := s.dataSchema(ctx, r, "public", "", "/service/jobs/")
	if err != nil {
		t.Fatal(err)
	}
	if jobs.Source.Name != "service_jobs" || jobs.Rows != 3 || field(jobs, "tags").Type != "list" || field(jobs, "hours").Filled != 2 {
		t.Fatalf("jobs: %+v", jobs)
	}
	if g, err := s.dataSchema(ctx, r, "public", "", "guides/"); err != nil || g.Source.Kind != "folder" || g.Rows != 2 {
		t.Fatalf("guides: %+v %v", g, err)
	}
	for source, code := range map[string]string{"nothing": "not_found", "guides/one.md": "invalid_request", ".hidden/secret.csv": "not_found", "../x.csv": "not_found", "missing.csv": "not_found"} {
		if _, err := s.dataSchema(ctx, r, "public", "", source); err == nil || err.(*Error).Code != code {
			t.Errorf("%s: %v, want %s", source, err, code)
		}
	}
	// Scoped to a folder: names outside it and paths that climb out are
	// not found; paths are from the scope.
	if _, err := s.dataSchema(ctx, r, "public", "service/leave/", "sales_2026"); err == nil || err.(*Error).Code != "not_found" {
		t.Errorf("scoped name: %v", err)
	}
	if _, err := s.dataSchema(ctx, r, "public", "service/leave/", "../jobs/"); err == nil || err.(*Error).Code != "not_found" {
		t.Errorf("scoped climb: %v", err)
	}
	if got, err := s.dataSchema(ctx, r, "public", "service/", "jobs/"); err != nil || got.Source.Path != "service/jobs/" {
		t.Errorf("scoped path: %+v %v", got, err)
	}

	// A change is found at once: the notes folder becomes forms when a
	// filed copy arrives, and a moved CSV is found at its new place.
	write("service/jobs/public-pat-job-2026-11-19T0900Z.md", "---\nform: job\nsubmittedBy: pat\nsubmittedAt: 2026-11-19T09:00:00Z\nanswers:\n  state: \"open\"\n---\n")
	if _, err := s.Dispatch(ctx, "public", "move", Input{From: "Sales 2026.csv", To: "service/sales.csv", IfInState: state()}); err != nil {
		t.Fatal(err)
	}
	got, err = s.listDataSources(ctx, r, "public", "service/")
	if err != nil {
		t.Fatal(err)
	}
	names = nil
	for _, src := range got.Sources {
		names = append(names, src.Name+"="+src.Kind)
	}
	if strings.Join(names, " ") != "service_jobs=forms service_leave=forms service_sales_2026=csv service_sales=csv service_sales_2026_2=csv" {
		t.Fatalf("after changes: %v", names)
	}

	// Through Dispatch, as MCP and REST call it.
	source := "service_leave"
	if v, err := s.Dispatch(ctx, "public", "get_schema", Input{Source: &source}); err != nil || v.(DataSchemaResult).Rows != 2 {
		t.Fatalf("dispatch: %v %v", v, err)
	}
}

func TestDataSourcesPinnedAgent(t *testing.T) {
	w := newRunnerWorld(t)
	ctx := context.Background()
	w.write("hr/leave.csv", "who,days\npat,3\n")
	w.write("finance/pay.csv", "who,amount\npat,100\n")
	call := func(name, args string) (string, bool) {
		t.Helper()
		text, isError, _, _ := w.runner.callTool(ctx, w.repo, w.repo.id, pinnedFolder("hr/"), name, json.RawMessage(args))
		return text, isError
	}
	text, isError := call("list_data_sources", `{}`)
	if isError || !strings.Contains(text, `"name":"hr_leave"`) || !strings.Contains(text, `"path":"leave.csv"`) || strings.Contains(text, "finance") {
		t.Fatalf("pinned list: %s", text)
	}
	if text, isError = call("get_schema", `{"source":"leave.csv"}`); isError || !strings.Contains(text, `"rows":1`) || !strings.Contains(text, `"path":"leave.csv"`) {
		t.Fatalf("pinned schema by path: %s", text)
	}
	if text, isError = call("get_schema", `{"source":"hr_leave"}`); isError || !strings.Contains(text, `"rows":1`) {
		t.Fatalf("pinned schema by name: %s", text)
	}
	for _, args := range []string{`{"source":"finance_pay"}`, `{"source":"../finance/pay.csv"}`, `{"source":"/finance/pay.csv"}`} {
		if text, isError = call("get_schema", args); !isError || !strings.Contains(text, "not_found") || strings.Contains(text, "amount") {
			t.Errorf("pinned agent reached %s: %s", args, text)
		}
	}
}
