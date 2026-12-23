package caseapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/learning-developer555/go-healthcare-denial-triage/internal/agent"
	"github.com/learning-developer555/go-healthcare-denial-triage/internal/casestore"
)

const remittanceHeader = "remittance_line_id,claim_line_id,outcome,paid_cents,reason_code\n"

func TestCaseAPILifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, reconnect := testDatabase(t, ctx)
	api := Handler(casestore.New(pool), nil)
	claimCSV := readFixture(t, "claims.csv")
	remitCSV := readFixture(t, "remittances.csv")
	authCSV := readFixture(t, "authorizations.csv")

	// Two callers posting the same import concurrently get one creation and one replay.
	results := make(chan *httptest.ResponseRecorder, 2)
	firstRequest := importRequest(t, claimCSV, remitCSV, authCSV)
	secondRequest := importRequest(t, claimCSV, remitCSV, authCSV)
	for _, req := range []*http.Request{firstRequest, secondRequest} {
		go func() {
			recorder := httptest.NewRecorder()
			api.ServeHTTP(recorder, req)
			results <- recorder
		}()
	}
	var created, replayed casestore.ImportResult
	for range 2 {
		result := <-results
		switch result.Code {
		case http.StatusCreated:
			decodeResponse(t, result, http.StatusCreated, &created)
		case http.StatusOK:
			decodeResponse(t, result, http.StatusOK, &replayed)
		default:
			t.Fatalf("concurrent import: HTTP %d %s", result.Code, result.Body)
		}
	}
	if created.ID == "" || created.ID != replayed.ID || created.Replayed || !replayed.Replayed ||
		len(created.Report.Cases) != 5 || created.Report.PaidMatches != 1 {
		t.Fatalf("unexpected import results: created=%+v replayed=%+v", created, replayed)
	}

	var page casestore.CasePage
	decodeResponse(t, request(api, "GET", "/api/v1/cases?status=OPEN&limit=2", ""), http.StatusOK, &page)
	if len(page.Cases) != 2 || page.NextAfter != page.Cases[1].ID {
		t.Fatalf("unexpected first page: %+v", page)
	}
	firstPageCursor := page.NextAfter
	page = casestore.CasePage{}
	decodeResponse(t, request(api, "GET", "/api/v1/cases?after="+firstPageCursor, ""), http.StatusOK, &page)
	if len(page.Cases) != 3 || page.NextAfter != "" || page.Cases[0].ID <= firstPageCursor {
		t.Fatalf("unexpected remaining page: %+v", page)
	}

	const casePath = "/api/v1/cases/case-REM-102"
	var item casestore.CaseDetail
	decodeResponse(t, request(api, "GET", casePath, ""), http.StatusOK, &item)
	if len(item.EvidenceRecords) != 3 || item.EvidenceRecords[0].ID != "AUTH-102" ||
		!bytes.Contains(item.EvidenceRecords[0].Record, []byte(`"authorization_id":`)) ||
		item.Status != casestore.StatusOpen || len(item.Decisions) != 0 {
		t.Fatalf("unexpected case detail: %+v", item)
	}

	decodeResponse(t, request(api, "POST", casePath+"/investigations", ""), http.StatusServiceUnavailable, nil)
	withAgent := Handler(casestore.New(pool), agent.New(noEvidenceModel{}))
	var investigation struct {
		agent.Result
		ID int64 `json:"investigation_id"`
	}
	decodeResponse(t, request(withAgent, "POST", casePath+"/investigations", ""), http.StatusOK, &investigation)
	if investigation.ID == 0 || investigation.Finding != "insufficient_evidence" || len(investigation.Evidence) != 0 {
		t.Fatalf("unexpected ungrounded investigation: %+v", investigation)
	}
	decodeResponse(t, request(withAgent, "GET", casePath, ""), http.StatusOK, &item)
	if item.Status != casestore.StatusOpen || len(item.Decisions) != 0 ||
		item.LatestInvestigation == nil || item.LatestInvestigation.ID != investigation.ID {
		t.Fatalf("investigation was not saved independently of the case decision: %+v", item)
	}

	crossCaseDecision := fmt.Sprintf(`{"analyst":"demo-analyst","to_status":"RESOLVED","note":"Unsafe link","investigation_id":%d,"finding_review":"AGREED"}`, investigation.ID)
	decodeResponse(t, request(withAgent, "POST", "/api/v1/cases/case-REM-103/decisions", crossCaseDecision), http.StatusBadRequest, nil)

	var decision casestore.Decision
	decodeResponse(t, request(api, "POST", casePath+"/decisions",
		fmt.Sprintf(`{"analyst":"demo-analyst","to_status":"NEEDS_REVIEW","note":"Verify the authorization reference.","investigation_id":%d,"finding_review":"CORRECTED"}`, investigation.ID)),
		http.StatusCreated, &decision)
	if decision.FromStatus != casestore.StatusOpen || decision.ToStatus != casestore.StatusNeedsReview {
		t.Fatalf("unexpected review transition: %+v", decision)
	}
	const resolution = `{"analyst":"demo-analyst","to_status":"RESOLVED","note":"Finished reviewing the synthetic records."}`
	decodeResponse(t, request(api, "POST", casePath+"/decisions", resolution), http.StatusCreated, &decision)
	decodeResponse(t, request(api, "POST", casePath+"/decisions", resolution), http.StatusConflict, nil)

	const duplicateCasePath = "/api/v1/cases/case-REM-103"
	for range 2 {
		go func() { results <- request(api, "POST", duplicateCasePath+"/decisions", resolution) }()
	}
	outcomes := map[int]int{}
	for range 2 {
		outcomes[(<-results).Code]++
	}
	if outcomes[http.StatusCreated] != 1 || outcomes[http.StatusConflict] != 1 {
		t.Fatalf("competing resolves: got %v", outcomes)
	}

	// Lexically earlier REM-000 would be reserved before the overlap was detected.
	// Its later successful import proves the conflicting batch was rolled back.
	const newRemit = "REM-000,CL-101,DENIED,0,DEMO-AUTH\n"
	const overlap = "REM-102,CL-102,DENIED,0,DEMO-AUTH\n"
	decodeResponse(t, serve(api, importRequest(t, claimCSV, remittanceHeader+newRemit+overlap, authCSV)), http.StatusConflict, nil)
	decodeResponse(t, request(api, "GET", "/api/v1/cases/case-REM-000", ""), http.StatusNotFound, nil)
	decodeResponse(t, serve(api, importRequest(t, claimCSV, remittanceHeader+newRemit, authCSV)), http.StatusCreated, nil)

	pool.Close()
	restartedPool := reconnect()
	defer restartedPool.Close()
	restartedAPI := Handler(casestore.New(restartedPool), nil)
	decodeResponse(t, request(restartedAPI, "POST", "/api/v1/imports/sample", ""), http.StatusOK, &replayed)
	decodeResponse(t, serve(restartedAPI, importRequest(t, claimCSV, reverseCSVRows(remitCSV), authCSV)), http.StatusOK, &replayed)
	decodeResponse(t, request(restartedAPI, "GET", casePath, ""), http.StatusOK, &item)
	if replayed.ID != created.ID || item.Status != casestore.StatusResolved || len(item.Decisions) != 2 ||
		item.Decisions[0].ToStatus != casestore.StatusNeedsReview || item.Decisions[1].FromStatus != casestore.StatusNeedsReview ||
		item.Decisions[0].FindingReview != "CORRECTED" || item.Decisions[0].InvestigationID == nil ||
		*item.Decisions[0].InvestigationID != investigation.ID || item.LatestInvestigation == nil ||
		item.LatestInvestigation.ID != investigation.ID {
		t.Fatalf("decision history did not survive restart and replay: %+v", item)
	}
}

func TestImportRejectsMalformedAndOversizedRequests(t *testing.T) {
	api := Handler(nil, nil)
	decodeResponse(t, serve(api, importRequest(t, "wrong header\n", "bad\n", "bad\n")), http.StatusBadRequest, nil)
	decodeResponse(t, serve(api, importRequest(t, strings.Repeat("x", maxImportBytes+1), "bad\n", "bad\n")), http.StatusRequestEntityTooLarge, nil)
}

func testDatabase(t *testing.T, ctx context.Context) (*pgxpool.Pool, func() *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a dedicated PostgreSQL test database")
	}
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("triage_test_%x", random)
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	reconnect := func() *pgxpool.Pool {
		t.Helper()
		config, err := pgxpool.ParseConfig(dsn)
		if err != nil {
			t.Fatal(err)
		}
		config.ConnConfig.RuntimeParams["search_path"] = schema
		pool, err := pgxpool.NewWithConfig(ctx, config)
		if err != nil {
			t.Fatal(err)
		}
		return pool
	}
	pool := reconnect()
	t.Cleanup(pool.Close)
	paths, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil || len(paths) == 0 {
		t.Fatalf("find migrations: %v", err)
	}
	for _, path := range paths {
		migration, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(migration)); err != nil {
			t.Fatalf("apply %s: %v", path, err)
		}
	}
	return pool, reconnect
}

func importRequest(t *testing.T, claims, remittances, authorizations string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, field := range []struct{ name, content string }{
		{"claims", claims}, {"remittances", remittances}, {"authorizations", authorizations},
	} {
		part, err := writer.CreateFormFile(field.name, field.name+".csv")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(field.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/v1/imports", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func request(api http.Handler, method, path, body string) *httptest.ResponseRecorder {
	return serve(api, httptest.NewRequest(method, path, strings.NewReader(body)))
}

func serve(api http.Handler, req *http.Request) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	api.ServeHTTP(response, req)
	return response
}

func decodeResponse(t *testing.T, response *httptest.ResponseRecorder, status int, dst any) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("got HTTP %d, want %d: %s", response.Code, status, response.Body)
	}
	if dst != nil {
		if err := json.Unmarshal(response.Body.Bytes(), dst); err != nil {
			t.Fatalf("decode response: %v", err)
		}
	}
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func reverseCSVRows(content string) string {
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	for left, right := 1, len(lines)-1; left < right; left, right = left+1, right-1 {
		lines[left], lines[right] = lines[right], lines[left]
	}
	return strings.Join(lines, "\n") + "\n"
}

type noEvidenceModel struct{}

func (noEvidenceModel) Chat(context.Context, []agent.Message, []agent.Tool, json.RawMessage) (agent.Message, error) {
	return agent.Message{Role: "assistant", Content: "A response without any tool calls."}, nil
}
