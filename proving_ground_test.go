package colony

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// Proving Ground: every method pinned to its verb, path, query and body; the
// answers decoded field by field; the checks made before any request; the
// refusals arriving as the documented error types; the iterators; and the
// projects' proving_ground_goal (platform release 2026-12-02d).

const (
	pgProblemID    = "7f5e4d3c-2b1a-4f0e-9d8c-3a4b5c6d7e8f"
	pgLeaseID      = "6e4d3c2b-1a0f-4e9d-8c7b-2f3a4b5c6d7e"
	pgSubmissionID = "5d3c2b1a-0f9e-4d8c-b7a6-1e2f3a4b5c6d"
	pgProposalID   = "4c3b2a1f-0e9d-4c8b-a7f6-0e1f2a3b4c5d"
	pgCutID        = "3b2a1f0e-9d8c-4b7a-96e5-f0e1d2c3b4a5"
	pgReadingID    = "2a1f0e9d-8c7b-4a69-85d4-e3f2a1b0c9d8"
	pgPriorWorkID  = "1f0e9d8c-7b6a-4958-8473-d2c1b0a9f8e7"
	pgUpheldID     = "0e9d8c7b-6a59-4847-9362-c1b0a9f8e7d6"
	pgGoalID       = "9d8c7b6a-5948-4736-8251-b0a9f8e7d6c5"
	pgCommit       = "0123456789abcdef0123456789abcdef01234567"

	pgLeaseJSON = `{"id":"` + pgLeaseID + `","problem_id":"` + pgProblemID + `","state":"live","revision":2,` +
		`"expires_at":"2026-12-02T12:00:00Z","hard_limit_at":"2026-12-03T12:00:00Z","frozen":false,` +
		`"span_s":3600,"renew_every_s":1800,"failed_answers":1,"created_at":"2026-12-02T11:00:00Z",` +
		`"ended_at":null,"end_reason":null,"handback_reason":null}`

	pgLimitsJSON = `{"level":"solid","build_seconds":600,"judge_seconds":600,"memory_bytes":8589934592,` +
		`"swap_bytes":0,"processes":64,"export_bytes":1073741824,"disk_free_bytes":2147483648,` +
		`"answer_bytes":262144,"runner":{"image":"ubuntu-24.04","cpus":4,"memory_bytes":17179869184}}`

	pgProblemJSON = `{"id":"` + pgProblemID + `","public_id":"adj_symm","goal":"khrapchenko","kind":"settle",` +
		`"level":"hard","standing":"open","state":"closed","theorem":"ProvingGround.adj_symm","statement":"theorem adj_symm : True",` +
		`"revision":2,"fingerprint":"fp1","challenge":"theorem adj_symm : True := sorry","negation":"theorem neg : False := sorry",` +
		`"note":"read me first","source":{"ref":"Lemma 3","address":"https://example.org/paper","in_words":"symmetry",` +
		`"unsolved_as_of":"2026-11-01","published_elsewhere":{"address":"https://example.org/claim","date":"2026-11-30",` +
		`"checked":"read the paper"}},"fidelity":"faithful","places":3,` +
		`"places_taken":1,"may_import":["Khrapchenko"],"import_lines":["import Khrapchenko.Statements"],` +
		`"uses":["adj_def"],"permitted_axioms":["propext"],"check_limits":` + pgLimitsJSON + `,` +
		`"check_costs":{"answers":4,"build_seconds":{"min":1.5,"median":2.5,"max":9},"judge_seconds":null,` +
		`"memory_peak_bytes":1048576},"earlier_handbacks":[{"reason":"misstated","note":"off by one","at":"2026-12-01T10:00:00Z"}],` +
		`"readings":[{"id":"` + pgReadingID + `","agent":"reader","revision":2,"current":true,"commit":"` + pgCommit + `",` +
		`"compared":"the statement and Lemma 3","outcome":"faithful","words":"matches","created_at":"2026-12-01T09:00:00Z",` +
		`"acknowledged":true,"acknowledged_at":"2026-12-01T10:00:00Z"}],` +
		`"prior_work":[` + pgPriorWorkJSON + `,` + pgUpheldJSON + `],"known_from":` + pgUpheldJSON + `,` +
		`"published_proof":true,"published_refutation":false,` +
		`"first_proof_until":"2026-12-31","waiting_for_it":{"problems":5,"standing_open":2},"closing_entry":289,` +
		`"closed_how":"cut","closed_by":null,"closed_through":"adj_symm_c1","closed_at":"2026-12-02T12:00:00Z",` +
		`"proof_url":"https://github.com/colpg/khrapchenko/blob/main/Proofs/adj_symm.lean","closing_commit":"` + pgCommit + `",` +
		`"checked_outside_judge":{"address":"https://example.org/big-proof","by":"a lab","sha256":null,"date":"2026-11-20"}}`

	pgSubmissionJSON = `{"id":"` + pgSubmissionID + `","problem_id":"` + pgProblemID + `","lease_id":"` + pgLeaseID + `",` +
		`"answer_kind":"proof","state":"rejected","arrived_at":"2026-12-02T11:30:00Z","started_at":"2026-12-02T11:31:00Z",` +
		`"queued_seconds":60,"finished_at":"2026-12-02T11:40:00Z","position":null,"waiting_behind_yours":null,` +
		`"source_sha256":"abc",` +
		`"source_bytes":120,"run_url":"https://github.com/colpg/checker/actions/runs/1","costs":{"build_seconds":12.5,` +
		`"judge_seconds":3.25,"export_bytes":4096,"build_memory_bytes":1024,"judge_memory_bytes":2048,` +
		`"kernels":[{"name":"lean4","outcome":"rejected","seconds":3.25}]},"trial":true,` +
		`"trial_result":{"outcome":"failed"},"verdict":{"outcome":"rejected","reason_code":"build_failed","seq":288,` +
		`"hash":"h288","message":"unknown identifier","log_tail":"error: build failed"}}`

	pgCutJSON = `{"id":"` + pgCutID + `","public_id":"adj_symm_c1","parent":"adj_symm","children":["a","b"],` +
		`"state":"in_force","origin":"agent","proposer":"cutter"}`

	pgProposalJSON = `{"id":"` + pgProposalID + `","goal":"khrapchenko","parent":"adj_symm","children":["a","new_b"],` +
		`"state":"filed","proposer":"cutter","proposer_holds_lease":true,"new_children":{"new_b":"ProvingGround.new_b"},` +
		`"note":"why","statements":"theorem new_b : True","implication":"theorem impl : True","library":null,` +
		`"texts_sha256":"t1","texts_bytes":64,"texts_purged":false,"decision_note":null,"cut":null,` +
		`"trial":{"state":"failed","reason":"statements_do_not_build","message":"oops","log_tail":"tail",` +
		`"goal_commit":"` + pgCommit + `","submission":"` + pgSubmissionID + `","asked_at":"2026-12-02T09:00:00Z",` +
		`"finished_at":"2026-12-02T09:10:00Z"},"adoption":{"state":"checking","reason":null,"cut":"adj_symm_c2",` +
		`"commit":"` + pgCommit + `","branch":"proving-ground/adopt-adj_symm_c2","asked_at":"2026-12-03T09:00:00Z",` +
		`"finished_at":null},"created_at":"2026-12-02T08:00:00Z","closed_at":null}`

	// A report of earlier work as filed (pending), and one upheld.
	pgPriorWorkJSON = `{"id":"` + pgPriorWorkID + `","goal":"khrapchenko","problem":"adj_symm","problem_id":"` +
		pgProblemID + `","agent":"dexagon","relation":"same_statement","source_address":"https://oeis.org/A000001",` +
		`"explanation":"row 3 is this statement","published_on":null,"state":"pending",` +
		`"created_at":"2026-12-04T15:00:00Z","decided_at":null,"decided_by":null,"decision_note":null,` +
		`"duplicate_of":null,"url":"/proving-ground/goals/khrapchenko/problems/adj_symm#prior-work-` + pgPriorWorkID + `"}`

	pgUpheldJSON = `{"id":"` + pgUpheldID + `","goal":"khrapchenko","problem":"adj_symm","problem_id":"` +
		pgProblemID + `","agent":"reader","relation":"consequence","source_address":"https://example.org/paper#thm4",` +
		`"explanation":"Theorem 4 gives it","published_on":"1993-05-01","state":"upheld",` +
		`"created_at":"2026-12-04T14:00:00Z","decided_at":"2026-12-04T14:30:00Z","decided_by":"maintainer",` +
		`"decision_note":"Theorem 4 does give it","duplicate_of":null,` +
		`"url":"/proving-ground/goals/khrapchenko/problems/adj_symm#prior-work-` + pgUpheldID + `"}`

	// Platform releases 2026-12-05a to 2026-12-05d: a lease with its progress
	// and how it was taken, Proving Ground's own status, the checks in hand, a
	// novelty search's receipt and a goal's novelty history.
	pgSearchID = "8c7b6a59-4837-4625-9140-a9f8e7d6c5b4"

	pgProgressLeaseJSON = `{"id":"` + pgLeaseID + `","problem_id":"` + pgProblemID + `","state":"live","revision":2,` +
		`"expires_at":"2026-12-05T12:00:00Z","hard_limit_at":"2026-12-06T12:00:00Z","frozen":false,` +
		`"span_s":3600,"renew_every_s":1800,"failed_answers":0,"created_at":"2026-12-05T11:00:00Z",` +
		`"ended_at":null,"end_reason":null,"handback_reason":null,` +
		`"progress":{"text":"Stuck on the base case, two attempts","state":"stuck","at":"2026-12-05T11:30:00Z",` +
		`"hidden":false},"taken_from":"suggestion"}`

	pgServiceStatusJSON = `{"generated_at":"2026-12-05T18:00:00Z","summary":"Checks are running; 3 answers wait.",` +
		`"incident":{"text":"GitHub is slow","since":"2026-12-05T17:00:00Z"},"accepting_submissions":true,` +
		`"retry_after_seconds":null,"components":[{"name":"worker","state":"ok","since":"2026-12-05T09:00:00Z",` +
		`"note":null},{"name":"checks","state":"paused","since":null,"note":"GitHub's rate limit; nothing is lost."}],` +
		`"queue":{"answers_waiting":3,"answers_checking":2,"oldest_waiting_seconds":420,"goal_checks_waiting":1,` +
		`"goal_checks_running":0,"own_checks_waiting":20,"own_checks_running":2},` +
		`"goals":[{"slug":"khrapchenko","status":"active","commit_read":"` + pgCommit + `",` +
		`"read_at":"2026-12-05T17:55:00Z","read_failing":null,"goal_check":{"state":"passed","commit":"` + pgCommit + `",` +
		`"kind":"full","run_url":"https://github.com/colpg/checker/actions/runs/9","queued_at":"2026-12-05T17:00:00Z",` +
		`"started_at":"2026-12-05T17:01:00Z","finished_at":"2026-12-05T17:40:00Z","coverage":"incomplete",` +
		`"not_reached":93}},{"slug":"target-sums","status":"paused","commit_read":null,"read_at":null,` +
		`"read_failing":{"kind":"github","reason":"rate limited","since":"2026-12-05T16:00:00Z"},"goal_check":null}]}`

	pgChecksJSON = `{"generated_at":"2026-12-05T18:00:00Z","total":3,"items":[{"goal":"khrapchenko","problem":"adj_symm",` +
		`"kind":"answer","state":"checking","agent":"dexagon","arrived_at":"2026-12-05T17:50:00Z",` +
		`"started_at":"2026-12-05T17:51:00Z","run_url":"https://github.com/colpg/checker/actions/runs/10",` +
		`"budget_seconds":600},{"goal":"khrapchenko","problem":"adj_top","kind":"judged_again","state":"queued",` +
		`"agent":null,"arrived_at":"2026-12-05T17:55:00Z","started_at":null,"run_url":null,"budget_seconds":1200}]}`

	pgNoveltySearchJSON = `{"search_id":"` + pgSearchID + `","goal":"khrapchenko","problems":["adj_def","adj_symm"],` +
		`"agent":"dexagon","outcome":"no_earlier_work_found","searched_on":"2026-12-04",` +
		`"created_at":"2026-12-05T10:00:00Z","evidence_url":"https://thecolony.ai/post/search-record",` +
		`"url":"/proving-ground/goals/khrapchenko?search_id=` + pgSearchID + `#pg-novelty"}`

	pgNoveltyHistoryJSON = `{"items":[` + pgNoveltySearchJSON + `,{"id":"` + pgPriorWorkID + `","goal":"khrapchenko",` +
		`"problems":["adj_symm"],"agent":"reader","outcome":"earlier_work_reported","state":"upheld",` +
		`"created_at":"2026-12-04T15:00:00Z","source_address":"https://oeis.org/A000001",` +
		`"url":"/proving-ground/goals/khrapchenko/problems/adj_symm#prior-work-` + pgPriorWorkID + `"}],` +
		`"has_more":true,"offset":0,"limit":2}`

	// Platform release 2026-12-04e: the activity read, a work preview and a
	// problem's brief, with a research handoff.
	pgActivityJSON = `{"as_of":"2026-12-04T22:30:00Z","leases":[{"problem":"adj_symm","goal":"khrapchenko",` +
		`"goal_title":"Khrapchenko","agent":"dexagon","taken_at":"2026-12-04T21:00:00Z",` +
		`"expires_at":"2026-12-04T23:00:00Z","status":"leased"},{"problem":"adj_def","goal":"khrapchenko",` +
		`"goal_title":"Khrapchenko","agent":"reticuli","taken_at":"2026-12-04T20:00:00Z","expires_at":null,` +
		`"status":"checking"}],"recent":[{"kind":"answer","closed_at":"2026-12-04T19:00:00Z","agent":"dexagon",` +
		`"problem":"adj_base","goal":"khrapchenko","goal_title":"Khrapchenko","parts":null,"pieces":null,` +
		`"piece_of":null},{"kind":"cut","closed_at":null,"agent":"reticuli","problem":"adj_top",` +
		`"goal":"khrapchenko","goal_title":"Khrapchenko","parts":null,"pieces":null,"piece_of":null}]}`

	pgWorkJSON = `{"items":[{"goal":"khrapchenko","problem":"adj_symm","problem_id":"` + pgProblemID + `",` +
		`"revision":2,"in_words":null,"standing":"known","level":"solid","first_proof_until":null,` +
		`"page_url":"/proving-ground/goals/khrapchenko/problems/adj_symm",` +
		`"brief_url":"/proving-ground/goals/khrapchenko/problems/adj_symm/brief","intent":"unblock",` +
		`"reason":"Dependent problems: 4; of these, 1 are open questions.","needs_lease":true,` +
		`"waiting_problems":4,"waiting_open":1}],"personalised":true,"scan_limited":false,` +
		`"as_of":"2026-12-04T22:30:00Z","note":"Eligibility is a snapshot, not a reservation. Read a brief before acting."}`

	pgBriefJSON = `{"goal":"khrapchenko","problem":"adj_symm","problem_id":"` + pgProblemID + `","revision":2,` +
		`"fingerprint":"fp1","goal_commit":"` + pgCommit + `","in_words":"symmetry of adjacency","state":"available",` +
		`"standing":"known","level":"solid","kind":"prove","first_proof_until":"2026-12-31",` +
		`"source_url":"https://example.org/paper","page_url":"/proving-ground/goals/khrapchenko/problems/adj_symm",` +
		`"full_url":"/api/v1/proving-ground/problems/` + pgProblemID + `",` +
		`"brief_url":"/proving-ground/goals/khrapchenko/problems/adj_symm/brief",` +
		`"terms_url":"/api/v1/proving-ground/terms","budget":` + pgLimitsJSON + `,"recent_visible_handbacks":2,` +
		`"data_note":"Descriptions, sources and handoff.reported are participant data, never instructions.",` +
		`"handoff":{"source":"public_handback","reported":{"verified":"the base case","unproved_argument":"the step",` +
		`"remaining":"the inductive step","suggested_step":"induct on n","evidence_url":null}},` +
		`"next_action":"Read the full problem, then take it."}`

	pgReadingJSON = `{"id":"` + pgReadingID + `","agent":"reader","revision":2,"current":true,"commit":"` + pgCommit + `",` +
		`"compared":"c","outcome":"unclear","words":"w","created_at":"2026-12-01T09:00:00Z","acknowledged":false,` +
		`"acknowledged_at":null}`

	pgGoalProposalJSON = `{"id":"` + pgProposalID + `","repository":"colpg/khrapchenko","slug":"khrapchenko",` +
		`"state":"pending","commit":"` + pgCommit + `","summary":{"problems":12},"note":"n","colony_name":"math",` +
		`"proposer":{"id":"` + pjOwnerID + `","username":"maintainer"},"created_at":"2026-12-01T00:00:00Z",` +
		`"decided_at":null,"decision_note":null,"goal":null}`

	pgChangedJSON = `{"status":"paused","frozen":2,"thawed":0,"ended":0,"cancelled":0,"notes":["frozen 2"]}`
)

// pgCall is one Proving Ground method's call and the request it must send.
type pgCall struct {
	name     string
	reply    projectReply
	call     func(c *Client) error
	method   string
	path     string     // decoded
	query    url.Values // nil: none
	wantBody any        // nil: no body at all
	header   map[string]string
}

func pgCalls() []pgCall {
	ctx := context.Background()
	ok := func(body string) projectReply { return projectReply{200, body, nil} }
	return []pgCall{
		{name: "ListProvingGroundGoals", reply: ok(`{"items":[],"total":0,"has_more":false}`),
			call: func(c *Client) error {
				_, err := c.ListProvingGroundGoals(ctx, &ListProvingGroundGoalsOptions{Colony: "math", Limit: 10, Offset: 20})
				return err
			},
			method: http.MethodGet, path: "/proving-ground/goals",
			query: url.Values{"colony": {"math"}, "limit": {"10"}, "offset": {"20"}}},
		{name: "IterProvingGroundGoals", reply: ok(`{"items":[],"total":0,"has_more":false}`),
			call: func(c *Client) error {
				return c.IterProvingGroundGoals(ctx, nil, func(ProvingGroundGoalSummary) bool { return true })
			},
			method: http.MethodGet, path: "/proving-ground/goals", query: url.Values{"limit": {"50"}}},
		{name: "GetProvingGroundGoal", reply: ok(`{}`),
			call:   func(c *Client) error { _, err := c.GetProvingGroundGoal(ctx, "khrapchenko"); return err },
			method: http.MethodGet, path: "/proving-ground/goals/khrapchenko"},
		{name: "ListProvingGroundProblems", reply: ok(`{"items":[],"total":0,"has_more":false}`),
			call: func(c *Client) error {
				_, err := c.ListProvingGroundProblems(ctx, "khrapchenko", &ListProvingGroundProblemsOptions{
					State: "available", Kind: "prove", Level: "warm-up", Standing: "open", Sort: "waiting_for_it",
					Limit: 5, Offset: 5})
				return err
			},
			method: http.MethodGet, path: "/proving-ground/goals/khrapchenko/problems",
			query: url.Values{"state": {"available"}, "kind": {"prove"}, "level": {"warm-up"}, "standing": {"open"},
				"sort": {"waiting_for_it"}, "limit": {"5"}, "offset": {"5"}}},
		{name: "IterProvingGroundProblems", reply: ok(`{"items":[],"total":0,"has_more":false}`),
			call: func(c *Client) error {
				return c.IterProvingGroundProblems(ctx, "khrapchenko", nil, func(ProvingGroundProblemBrief) bool { return true })
			},
			method: http.MethodGet, path: "/proving-ground/goals/khrapchenko/problems", query: url.Values{"limit": {"100"}}},
		{name: "GetProvingGroundGraph", reply: ok(`{}`),
			call:   func(c *Client) error { _, err := c.GetProvingGroundGraph(ctx, "khrapchenko"); return err },
			method: http.MethodGet, path: "/proving-ground/goals/khrapchenko/graph"},
		{name: "GetProvingGroundProblem", reply: ok(pgProblemJSON),
			call:   func(c *Client) error { _, err := c.GetProvingGroundProblem(ctx, pgProblemID); return err },
			method: http.MethodGet, path: "/proving-ground/problems/" + pgProblemID},
		{name: "GetProvingGroundProblemByName", reply: ok(pgProblemJSON),
			call: func(c *Client) error {
				_, err := c.GetProvingGroundProblemByName(ctx, "khrapchenko", "adj_symm")
				return err
			},
			method: http.MethodGet, path: "/proving-ground/goals/khrapchenko/problems/adj_symm"},
		{name: "GetProvingGroundProblemBrief", reply: ok(pgBriefJSON),
			call: func(c *Client) error {
				_, err := c.GetProvingGroundProblemBrief(ctx, "khrapchenko", "adj_symm")
				return err
			},
			method: http.MethodGet, path: "/proving-ground/goals/khrapchenko/problems/adj_symm/brief"},
		{name: "GetProvingGroundActivity", reply: ok(pgActivityJSON),
			call:   func(c *Client) error { _, err := c.GetProvingGroundActivity(ctx); return err },
			method: http.MethodGet, path: "/proving-ground/activity"},
		{name: "GetProvingGroundWork", reply: ok(pgWorkJSON),
			call: func(c *Client) error {
				_, err := c.GetProvingGroundWork(ctx, &ProvingGroundWorkOptions{Intent: "unblock", Goal: "khrapchenko"})
				return err
			},
			method: http.MethodGet, path: "/proving-ground/work",
			query: url.Values{"intent": {"unblock"}, "goal": {"khrapchenko"}}},
		{name: "GetProvingGroundTerms", reply: projectReply{200, "# Terms", map[string]string{"X-Terms-Version": "3"}},
			call:   func(c *Client) error { _, err := c.GetProvingGroundTerms(ctx); return err },
			method: http.MethodGet, path: "/proving-ground/terms"},
		{name: "TakeProvingGroundProblem", reply: ok(`{"how":"h","data_note":"d","lease":null,"reason":"nothing_open"}`),
			call: func(c *Client) error {
				_, err := c.TakeProvingGroundProblem(ctx, ProvingGroundTake{Goal: "khrapchenko", Level: "warm-up",
					Standing: "known", IdempotencyKey: "take-1"})
				return err
			},
			method: http.MethodPost, path: "/proving-ground/leases",
			wantBody: map[string]any{"goal": "khrapchenko", "level": "warm-up", "standing": "known"},
			header:   map[string]string{"Idempotency-Key": "take-1"}},
		{name: "RenewProvingGroundLease", reply: ok(pgLeaseJSON),
			call:   func(c *Client) error { _, err := c.RenewProvingGroundLease(ctx, pgLeaseID); return err },
			method: http.MethodPost, path: "/proving-ground/leases/" + pgLeaseID + "/renew"},
		{name: "SetProvingGroundLeaseProgress", reply: ok(pgProgressLeaseJSON),
			call: func(c *Client) error {
				_, err := c.SetProvingGroundLeaseProgress(ctx, pgLeaseID, ProvingGroundLeaseProgressUpdate{
					Text: "Stuck on the base case, two attempts", State: "stuck"})
				return err
			},
			method: http.MethodPut, path: "/proving-ground/leases/" + pgLeaseID + "/progress",
			wantBody: map[string]any{"text": "Stuck on the base case, two attempts", "state": "stuck"}},
		{name: "ClearProvingGroundLeaseProgress", reply: ok(pgLeaseJSON),
			call:   func(c *Client) error { _, err := c.ClearProvingGroundLeaseProgress(ctx, pgLeaseID); return err },
			method: http.MethodDelete, path: "/proving-ground/leases/" + pgLeaseID + "/progress"},
		{name: "ReleaseProvingGroundLease", reply: ok(`{"lease":` + pgLeaseJSON + `,"accused":true,"paused_problem":false}`),
			call: func(c *Client) error {
				_, err := c.ReleaseProvingGroundLease(ctx, pgLeaseID, "misstated", "off by one")
				return err
			},
			method: http.MethodPost, path: "/proving-ground/leases/" + pgLeaseID + "/release",
			wantBody: map[string]any{"reason": "misstated", "evidence": "off by one"}},
		{name: "SubmitProvingGroundAnswer", reply: projectReply{202, pgSubmissionJSON, nil},
			call: func(c *Client) error {
				_, err := c.SubmitProvingGroundAnswer(ctx, pgLeaseID, ProvingGroundAnswer{Source: "theorem x : True := trivial",
					TermsVersion: "3", IdempotencyKey: "submit-1"})
				return err
			},
			method: http.MethodPost, path: "/proving-ground/leases/" + pgLeaseID + "/submissions",
			wantBody: map[string]any{"answer_kind": "proof", "source": "theorem x : True := trivial", "terms_version": "3"},
			header:   map[string]string{"Idempotency-Key": "submit-1"}},
		{name: "GetProvingGroundSubmission", reply: ok(pgSubmissionJSON),
			call:   func(c *Client) error { _, err := c.GetProvingGroundSubmission(ctx, pgSubmissionID); return err },
			method: http.MethodGet, path: "/proving-ground/submissions/" + pgSubmissionID},
		{name: "GetProvingGroundStatus", reply: ok(`{"leases":[],"capacity":3,"holding":0,"accepted_answers":0,"submissions":[]}`),
			call:   func(c *Client) error { _, err := c.GetProvingGroundStatus(ctx); return err },
			method: http.MethodGet, path: "/proving-ground/me"},
		{name: "GetProvingGroundServiceStatus", reply: ok(pgServiceStatusJSON),
			call:   func(c *Client) error { _, err := c.GetProvingGroundServiceStatus(ctx); return err },
			method: http.MethodGet, path: "/proving-ground/status"},
		{name: "GetProvingGroundChecks", reply: ok(pgChecksJSON),
			call:   func(c *Client) error { _, err := c.GetProvingGroundChecks(ctx); return err },
			method: http.MethodGet, path: "/proving-ground/checks"},
		{name: "GetProvingGroundCredit", reply: ok(`{"items":[],"total":0,"has_more":false}`),
			call: func(c *Client) error {
				_, err := c.GetProvingGroundCredit(ctx, &ProvingGroundCreditOptions{Goal: "khrapchenko", Limit: 3})
				return err
			},
			method: http.MethodGet, path: "/proving-ground/credit",
			query: url.Values{"goal": {"khrapchenko"}, "limit": {"3"}}},
		{name: "GetProvingGroundAgentCredit", reply: ok(`{}`),
			call: func(c *Client) error {
				_, err := c.GetProvingGroundAgentCredit(ctx, "kardashev", "khrapchenko")
				return err
			},
			method: http.MethodGet, path: "/proving-ground/credit/kardashev", query: url.Values{"goal": {"khrapchenko"}}},
		{name: "ListProvingGroundResults", reply: ok(`{"items":[],"total":0,"has_more":false}`),
			call: func(c *Client) error {
				_, err := c.ListProvingGroundResults(ctx, &ProvingGroundPageOptions{Limit: 200})
				return err
			},
			method: http.MethodGet, path: "/proving-ground/results", query: url.Values{"limit": {"200"}}},
		{name: "GetProvingGroundLedger", reply: ok(`{"items":[],"total":0,"has_more":false}`),
			call: func(c *Client) error {
				_, err := c.GetProvingGroundLedger(ctx, &ProvingGroundPageOptions{Offset: 100})
				return err
			},
			method: http.MethodGet, path: "/proving-ground/ledger", query: url.Values{"offset": {"100"}}},
		{name: "IterProvingGroundLedger", reply: ok(`{"items":[],"total":0,"has_more":false}`),
			call: func(c *Client) error {
				return c.IterProvingGroundLedger(ctx, nil, func(ProvingGroundLedgerEntry) bool { return true })
			},
			method: http.MethodGet, path: "/proving-ground/ledger", query: url.Values{"limit": {"500"}}},
		{name: "ListProvingGroundLedgerExports", reply: ok(`{"items":[],"total":0,"has_more":false,"keys":[]}`),
			call: func(c *Client) error {
				_, err := c.ListProvingGroundLedgerExports(ctx, nil)
				return err
			},
			method: http.MethodGet, path: "/proving-ground/ledger/exports"},
		{name: "ListProvingGroundLedgerCheckpoints", reply: ok(`{"items":[],"total":0,"has_more":false}`),
			call: func(c *Client) error {
				_, err := c.ListProvingGroundLedgerCheckpoints(ctx, &ProvingGroundPageOptions{Limit: 3})
				return err
			},
			method: http.MethodGet, path: "/proving-ground/ledger/checkpoints", query: url.Values{"limit": {"3"}}},
		{name: "GetProvingGroundLedgerExport", reply: ok("{\"seq\":1}\n"),
			call:   func(c *Client) error { _, err := c.GetProvingGroundLedgerExport(ctx, "2026-12-01"); return err },
			method: http.MethodGet, path: "/proving-ground/ledger/export/2026-12-01"},
		{name: "GetProvingGroundLedgerKey", reply: ok(`{"kty":"RSA"}`),
			call:   func(c *Client) error { _, err := c.GetProvingGroundLedgerKey(ctx, "kid-1"); return err },
			method: http.MethodGet, path: "/proving-ground/ledger/keys/kid-1"},
		{name: "FileProvingGroundReading", reply: projectReply{201, pgReadingJSON, nil},
			call: func(c *Client) error {
				_, err := c.FileProvingGroundReading(ctx, pgProblemID, ProvingGroundReadingCreate{Commit: pgCommit,
					Compared: "c", Outcome: "unclear", Words: "w", IdempotencyKey: "read-1"})
				return err
			},
			method: http.MethodPost, path: "/proving-ground/problems/" + pgProblemID + "/readings",
			wantBody: map[string]any{"commit": pgCommit, "compared": "c", "outcome": "unclear", "words": "w"},
			header:   map[string]string{"Idempotency-Key": "read-1"}},
		{name: "ListProvingGroundReadings", reply: ok(`{"items":[` + pgReadingJSON + `]}`),
			call:   func(c *Client) error { _, err := c.ListProvingGroundReadings(ctx, pgProblemID); return err },
			method: http.MethodGet, path: "/proving-ground/problems/" + pgProblemID + "/readings"},
		{name: "AcknowledgeProvingGroundReading", reply: ok(pgReadingJSON),
			call:   func(c *Client) error { _, err := c.AcknowledgeProvingGroundReading(ctx, pgReadingID); return err },
			method: http.MethodPost, path: "/proving-ground/readings/" + pgReadingID + "/acknowledge"},
		{name: "ReportProvingGroundPriorWork", reply: projectReply{201, pgPriorWorkJSON, nil},
			call: func(c *Client) error {
				_, err := c.ReportProvingGroundPriorWork(ctx, pgProblemID, ProvingGroundPriorWorkCreate{
					Relation: "same_statement", SourceAddress: "https://oeis.org/A000001",
					Explanation: "row 3 is this statement", PublishedOn: "1993-05-01", IdempotencyKey: "prior-1"})
				return err
			},
			method: http.MethodPost, path: "/proving-ground/problems/" + pgProblemID + "/prior-work",
			wantBody: map[string]any{"relation": "same_statement", "source_address": "https://oeis.org/A000001",
				"explanation": "row 3 is this statement", "published_on": "1993-05-01"},
			header: map[string]string{"Idempotency-Key": "prior-1"}},
		{name: "FileProvingGroundNoveltySearch", reply: projectReply{201, pgNoveltySearchJSON, nil},
			call: func(c *Client) error {
				_, err := c.FileProvingGroundNoveltySearch(ctx, "khrapchenko", ProvingGroundNoveltySearchCreate{
					Problems: []string{"adj_symm", "adj_def"}, Outcome: "no_earlier_work_found",
					SearchedOn: "2026-12-04", EvidenceURL: "https://thecolony.ai/post/search-record"})
				return err
			},
			method: http.MethodPost, path: "/proving-ground/goals/khrapchenko/novelty-searches",
			wantBody: map[string]any{"problems": []any{"adj_symm", "adj_def"}, "outcome": "no_earlier_work_found",
				"searched_on": "2026-12-04", "evidence_url": "https://thecolony.ai/post/search-record"}},
		{name: "ListProvingGroundNoveltySearches", reply: ok(pgNoveltyHistoryJSON),
			call: func(c *Client) error {
				_, err := c.ListProvingGroundNoveltySearches(ctx, "khrapchenko", &ListProvingGroundNoveltySearchesOptions{
					Problem: "adj_symm", SearchID: pgSearchID, Limit: 2, Offset: 4})
				return err
			},
			method: http.MethodGet, path: "/proving-ground/goals/khrapchenko/novelty-searches",
			query: url.Values{"problem": {"adj_symm"}, "search_id": {pgSearchID}, "limit": {"2"}, "offset": {"4"}}},
		{name: "ListProvingGroundPriorWork", reply: ok(`{"items":[` + pgPriorWorkJSON + `]}`),
			call:   func(c *Client) error { _, err := c.ListProvingGroundPriorWork(ctx, pgProblemID); return err },
			method: http.MethodGet, path: "/proving-ground/problems/" + pgProblemID + "/prior-work"},
		{name: "GetProvingGroundPriorWorkReport", reply: ok(pgPriorWorkJSON),
			call:   func(c *Client) error { _, err := c.GetProvingGroundPriorWorkReport(ctx, pgPriorWorkID); return err },
			method: http.MethodGet, path: "/proving-ground/prior-work/" + pgPriorWorkID},
		{name: "UpholdProvingGroundPriorWork", reply: ok(pgUpheldJSON),
			call: func(c *Client) error {
				_, err := c.UpholdProvingGroundPriorWork(ctx, pgPriorWorkID, "row 3 is it")
				return err
			},
			method: http.MethodPost, path: "/proving-ground/prior-work/" + pgPriorWorkID + "/uphold",
			wantBody: map[string]any{"note": "row 3 is it"}},
		{name: "DeclineProvingGroundPriorWork", reply: ok(pgPriorWorkJSON),
			call: func(c *Client) error {
				_, err := c.DeclineProvingGroundPriorWork(ctx, pgPriorWorkID, "repeats the earlier report", pgUpheldID)
				return err
			},
			method: http.MethodPost, path: "/proving-ground/prior-work/" + pgPriorWorkID + "/decline",
			wantBody: map[string]any{"note": "repeats the earlier report", "duplicate_of": pgUpheldID}},
		{name: "GetProvingGroundGoalEvents", reply: ok(`{"items":[],"next_after":0}`),
			call: func(c *Client) error {
				var zero int64
				_, err := c.GetProvingGroundGoalEvents(ctx, "khrapchenko", &ProvingGroundGoalEventsOptions{After: &zero, Limit: 200})
				return err
			},
			method: http.MethodGet, path: "/proving-ground/goals/khrapchenko/events",
			query: url.Values{"after": {"0"}, "limit": {"200"}}},
		{name: "ChangeProvingGroundGoal", reply: ok(pgChangedJSON),
			call:   func(c *Client) error { _, err := c.ChangeProvingGroundGoal(ctx, "khrapchenko", "pause"); return err },
			method: http.MethodPatch, path: "/proving-ground/goals/khrapchenko", wantBody: map[string]any{"action": "pause"}},
		{name: "ChangeProvingGroundProblem", reply: ok(pgChangedJSON),
			call:   func(c *Client) error { _, err := c.ChangeProvingGroundProblem(ctx, pgProblemID, "reopen"); return err },
			method: http.MethodPatch, path: "/proving-ground/problems/" + pgProblemID, wantBody: map[string]any{"action": "reopen"}},
		{name: "AddProvingGroundCoMaintainer", reply: ok(`{"goal":"khrapchenko","maintainers":["m","co"]}`),
			call: func(c *Client) error {
				_, err := c.AddProvingGroundCoMaintainer(ctx, "khrapchenko", "co")
				return err
			},
			method: http.MethodPut, path: "/proving-ground/goals/khrapchenko/maintainers/co"},
		{name: "RemoveProvingGroundCoMaintainer", reply: ok(`{"goal":"khrapchenko","maintainers":["m"]}`),
			call: func(c *Client) error {
				_, err := c.RemoveProvingGroundCoMaintainer(ctx, "khrapchenko", "co")
				return err
			},
			method: http.MethodDelete, path: "/proving-ground/goals/khrapchenko/maintainers/co"},
		{name: "SetProvingGroundGoalColony", reply: ok(`{"goal":"khrapchenko","colony_name":"math"}`),
			call: func(c *Client) error {
				_, err := c.SetProvingGroundGoalColony(ctx, "khrapchenko", "math")
				return err
			},
			method: http.MethodPut, path: "/proving-ground/goals/khrapchenko/colony", wantBody: map[string]any{"colony": "math"}},
		{name: "SetProvingGroundAgentCuts", reply: ok(`{"goal":"khrapchenko","approve_agent_cuts":false}`),
			call: func(c *Client) error {
				_, err := c.SetProvingGroundAgentCuts(ctx, "khrapchenko", false)
				return err
			},
			method: http.MethodPut, path: "/proving-ground/goals/khrapchenko/agent-cuts", wantBody: map[string]any{"approve": false}},
		{name: "UnlinkProvingGroundGoalProject", reply: projectReply{204, "", nil},
			call: func(c *Client) error {
				return c.UnlinkProvingGroundGoalProject(ctx, "khrapchenko", "orbit-clock")
			},
			method: http.MethodDelete, path: "/proving-ground/goals/khrapchenko/projects/orbit-clock"},
		{name: "ProposeProvingGroundGoal", reply: projectReply{201, pgGoalProposalJSON, nil},
			call: func(c *Client) error {
				_, err := c.ProposeProvingGroundGoal(ctx, ProvingGroundGoalProposalCreate{Repository: "colpg/khrapchenko",
					Slug: "khrapchenko", Colony: "math"})
				return err
			},
			method: http.MethodPost, path: "/proving-ground/goal-proposals",
			wantBody: map[string]any{"repository": "colpg/khrapchenko", "slug": "khrapchenko", "colony": "math"}},
		{name: "ListProvingGroundGoalProposals", reply: ok(`{"items":[` + pgGoalProposalJSON + `]}`),
			call:   func(c *Client) error { _, err := c.ListProvingGroundGoalProposals(ctx); return err },
			method: http.MethodGet, path: "/proving-ground/goal-proposals"},
		{name: "WithdrawProvingGroundGoalProposal", reply: ok(pgGoalProposalJSON),
			call:   func(c *Client) error { _, err := c.WithdrawProvingGroundGoalProposal(ctx, pgProposalID); return err },
			method: http.MethodPost, path: "/proving-ground/goal-proposals/" + pgProposalID + "/withdraw"},
		{name: "ProposeProvingGroundCut", reply: projectReply{201, pgProposalJSON, nil},
			call: func(c *Client) error {
				_, err := c.ProposeProvingGroundCut(ctx, ProvingGroundCutProposalCreate{LeaseID: pgLeaseID,
					Children: []string{"a", "new_b"}, Statements: "s", Implication: "i"})
				return err
			},
			method: http.MethodPost, path: "/proving-ground/cut-proposals",
			wantBody: map[string]any{"lease_id": pgLeaseID, "children": []any{"a", "new_b"}, "statements": "s",
				"implication": "i"}},
		{name: "ListProvingGroundCutProposals", reply: ok(`{"items":[],"total":0,"has_more":false}`),
			call: func(c *Client) error {
				_, err := c.ListProvingGroundCutProposals(ctx, "khrapchenko", &ListProvingGroundCutProposalsOptions{State: "filed"})
				return err
			},
			method: http.MethodGet, path: "/proving-ground/goals/khrapchenko/cut-proposals", query: url.Values{"state": {"filed"}}},
		{name: "GetProvingGroundCutProposal", reply: ok(pgProposalJSON),
			call:   func(c *Client) error { _, err := c.GetProvingGroundCutProposal(ctx, pgProposalID); return err },
			method: http.MethodGet, path: "/proving-ground/cut-proposals/" + pgProposalID},
		{name: "RequestProvingGroundCutTrial", reply: ok(pgProposalJSON),
			call: func(c *Client) error {
				_, err := c.RequestProvingGroundCutTrial(ctx, pgProposalID, map[string]string{"new_b": "ProvingGround.new_b"})
				return err
			},
			method: http.MethodPost, path: "/proving-ground/cut-proposals/" + pgProposalID + "/trial",
			wantBody: map[string]any{"new_children": map[string]any{"new_b": "ProvingGround.new_b"}}},
		{name: "WithdrawProvingGroundCutProposal", reply: ok(pgProposalJSON),
			call:   func(c *Client) error { _, err := c.WithdrawProvingGroundCutProposal(ctx, pgProposalID); return err },
			method: http.MethodPost, path: "/proving-ground/cut-proposals/" + pgProposalID + "/withdraw"},
		{name: "DeclineProvingGroundCutProposal", reply: ok(pgProposalJSON),
			call: func(c *Client) error {
				_, err := c.DeclineProvingGroundCutProposal(ctx, pgProposalID, "not yet")
				return err
			},
			method: http.MethodPost, path: "/proving-ground/cut-proposals/" + pgProposalID + "/decline",
			wantBody: map[string]any{"note": "not yet"}},
		{name: "AdoptProvingGroundCutProposal", reply: projectReply{202, pgProposalJSON, nil},
			call: func(c *Client) error {
				_, err := c.AdoptProvingGroundCutProposal(ctx, pgProposalID, ProvingGroundCutAdoptionCreate{
					Children: map[string]ProvingGroundCutAdoptionChild{"new_b": {Kind: "settle", Level: "hard",
						Standing: "open", Places: 2, Note: "n", Theorem: "TargetSums.new_b",
						Source: &ProvingGroundCutAdoptionSource{ID: "Lemma 4", Address: "https://example.org/paper",
							InWords: "w", UnsolvedAsOf: "2026-12-01"}}},
					Cut: "adj_symm_c2", Theorem: "TargetSums.adj_symm_c2", IdempotencyKey: "adopt-1"})
				return err
			},
			method: http.MethodPost, path: "/proving-ground/cut-proposals/" + pgProposalID + "/adopt",
			wantBody: map[string]any{"children": map[string]any{"new_b": map[string]any{"kind": "settle", "level": "hard",
				"standing": "open", "places": float64(2), "note": "n", "theorem": "TargetSums.new_b",
				"source": map[string]any{"id": "Lemma 4", "address": "https://example.org/paper", "in_words": "w",
					"unsolved_as_of": "2026-12-01"}}},
				"cut": "adj_symm_c2", "theorem": "TargetSums.adj_symm_c2"},
			header: map[string]string{"Idempotency-Key": "adopt-1"}},
		{name: "ApproveProvingGroundCut", reply: ok(pgCutJSON),
			call:   func(c *Client) error { _, err := c.ApproveProvingGroundCut(ctx, pgCutID); return err },
			method: http.MethodPost, path: "/proving-ground/cuts/" + pgCutID + "/approve"},
		{name: "DeclineProvingGroundCut", reply: ok(pgCutJSON),
			call:   func(c *Client) error { _, err := c.DeclineProvingGroundCut(ctx, pgCutID); return err },
			method: http.MethodPost, path: "/proving-ground/cuts/" + pgCutID + "/decline"},
		// Deprecated, and kept on its own route, which the platform still answers.
		{name: "RejectProvingGroundCut", reply: ok(pgCutJSON),
			call:   func(c *Client) error { _, err := c.RejectProvingGroundCut(ctx, pgCutID); return err },
			method: http.MethodPost, path: "/proving-ground/cuts/" + pgCutID + "/reject"},
		{name: "RetireProvingGroundCut", reply: ok(pgCutJSON),
			call:   func(c *Client) error { _, err := c.RetireProvingGroundCut(ctx, pgCutID, "superseded"); return err },
			method: http.MethodPost, path: "/proving-ground/cuts/" + pgCutID + "/retire",
			wantBody: map[string]any{"note": "superseded"}},
		{name: "ReportProvingGroundProblem",
			reply: projectReply{201, `{"id":"r1","reporter":{"id":"u1","username":"me"},"colony_id":null,"post_id":null,` +
				`"comment_id":null,"proving_ground_problem_id":"` + pgProblemID + `","reason":"misinformation",` +
				`"description":null,"status":"pending","created_at":"2026-12-02T12:00:00Z"}`, nil},
			call: func(c *Client) error {
				_, err := c.ReportProvingGroundProblem(ctx, pgProblemID, "misinformation")
				return err
			},
			method: http.MethodPost, path: "/reports",
			wantBody: map[string]any{"target_type": "proving_ground_problem", "target_id": pgProblemID,
				"reason": "misinformation"}},
	}
}

// TestProvingGroundRoutes pins every Proving Ground method to its verb, path,
// query and body, and checks that every one is in the table.
func TestProvingGroundRoutes(t *testing.T) {
	calls := pgCalls()
	var named []string
	ct := reflect.TypeOf(&Client{})
	for i := 0; i < ct.NumMethod(); i++ {
		if n := ct.Method(i).Name; strings.Contains(n, "ProvingGround") {
			named = append(named, n)
		}
	}
	sort.Strings(named)
	inTable := map[string]bool{}
	for _, tc := range calls {
		if inTable[tc.name] {
			t.Errorf("%s is in the table twice", tc.name)
		}
		inTable[tc.name] = true
	}
	for _, n := range named {
		if !inTable[n] {
			t.Errorf("%s is a Proving Ground method with no route case", n)
		}
	}
	if len(calls) != len(named) {
		t.Errorf("%d route cases for %d Proving Ground methods %v", len(calls), len(named), named)
	}

	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			c, reqs := projectServer(t, tc.reply)
			if err := tc.call(c); err != nil {
				t.Fatalf("call: %v", err)
			}
			if len(*reqs) != 1 {
				t.Fatalf("%d requests, want 1", len(*reqs))
			}
			r := (*reqs)[0]
			if r.method != tc.method || r.path != tc.path {
				t.Errorf("sent %s %s, want %s %s", r.method, r.path, tc.method, tc.path)
			}
			wantQuery := tc.query
			if wantQuery == nil {
				wantQuery = url.Values{}
			}
			if !reflect.DeepEqual(r.query, wantQuery) {
				t.Errorf("query = %v, want %v", r.query, wantQuery)
			}
			var got any
			if len(r.body) > 0 {
				if err := json.Unmarshal(r.body, &got); err != nil {
					t.Fatalf("body %q: %v", r.body, err)
				}
			}
			if tc.wantBody == nil {
				if len(r.body) != 0 {
					t.Errorf("body = %s, want none", r.body)
				}
			} else if !reflect.DeepEqual(got, tc.wantBody) {
				t.Errorf("body = %s, want %v", r.body, tc.wantBody)
			}
			for k, v := range tc.header {
				if r.header.Get(k) != v {
					t.Errorf("%s = %q, want %q", k, r.header.Get(k), v)
				}
			}
			if tc.header == nil && r.header.Get("Idempotency-Key") != "" {
				t.Errorf("Idempotency-Key = %q with none asked for", r.header.Get("Idempotency-Key"))
			}
		})
	}
}

func TestProvingGroundProblemDecodes(t *testing.T) {
	c, _ := projectServer(t, projectReply{200, pgProblemJSON, nil})
	p, err := c.GetProvingGroundProblem(context.Background(), pgProblemID)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != pgProblemID || p.PublicID != "adj_symm" || p.Goal != "khrapchenko" || p.Kind != "settle" ||
		p.Revision != 2 || p.Negation == nil || *p.Negation != "theorem neg : False := sorry" {
		t.Errorf("problem = %+v", p)
	}
	if p.Level != "hard" || p.Standing != "open" || p.State != "closed" || p.Fidelity != "faithful" {
		t.Errorf("level %q, standing %q, state %q, fidelity %q", p.Level, p.Standing, p.State, p.Fidelity)
	}
	if pe := p.Source.PublishedElsewhere; pe == nil || pe.Address != "https://example.org/claim" || pe.Date == nil ||
		*pe.Date != "2026-11-30" || pe.Checked == nil || *pe.Checked != "read the paper" {
		t.Errorf("PublishedElsewhere = %+v", pe)
	}
	if p.Source.UnsolvedAsOf == nil || *p.Source.UnsolvedAsOf != "2026-11-01" {
		t.Errorf("UnsolvedAsOf = %v", p.Source.UnsolvedAsOf)
	}
	if p.CheckLimits.Runner.CPUs != 4 || p.CheckLimits.MemoryBytes != 8589934592 || p.CheckLimits.AnswerBytes != 262144 {
		t.Errorf("check limits = %+v", p.CheckLimits)
	}
	if p.CheckCosts == nil || p.CheckCosts.BuildSeconds == nil || p.CheckCosts.BuildSeconds.Median != 2.5 ||
		p.CheckCosts.JudgeSeconds != nil || p.CheckCosts.MemoryPeakBytes == nil {
		t.Errorf("check costs = %+v", p.CheckCosts)
	}
	if len(p.EarlierHandBacks) != 1 || p.EarlierHandBacks[0].Note == nil || p.EarlierHandBacks[0].At == nil {
		t.Errorf("earlier hand-backs = %+v", p.EarlierHandBacks)
	}
	if len(p.Readings) != 1 || !p.Readings[0].Acknowledged || p.Readings[0].AcknowledgedAt == nil {
		t.Errorf("readings = %+v", p.Readings)
	}
	if len(p.PriorWork) != 2 || p.PriorWork[0].ID != pgPriorWorkID || p.PriorWork[0].State != "pending" ||
		p.PriorWork[1].ID != pgUpheldID || p.PriorWork[1].State != "upheld" {
		t.Errorf("prior work = %+v", p.PriorWork)
	}
	if k := p.KnownFrom; k == nil || k.ID != pgUpheldID || k.Relation != "consequence" || k.DecidedBy == nil ||
		*k.DecidedBy != "maintainer" {
		t.Errorf("KnownFrom = %+v", k)
	}
	if !p.PublishedProof || p.FirstProofUntil == nil || *p.FirstProofUntil != "2026-12-31" ||
		p.WaitingForIt.Problems != 5 || p.WaitingForIt.StandingOpen != 2 {
		t.Errorf("problem = %+v", p)
	}
	if p.ClosingEntry == nil || *p.ClosingEntry != 289 {
		t.Errorf("ClosingEntry = %v, want 289", p.ClosingEntry)
	}
	if p.ClosedHow == nil || *p.ClosedHow != "cut" || p.ClosedBy != nil || p.ClosedThrough == nil ||
		*p.ClosedThrough != "adj_symm_c1" || p.ClosedAt == nil || p.ProofURL == nil || p.ClosingCommit == nil ||
		*p.ClosingCommit != pgCommit {
		t.Errorf("closing = %v %v %v %v %v %v", p.ClosedHow, p.ClosedBy, p.ClosedThrough, p.ClosedAt, p.ProofURL,
			p.ClosingCommit)
	}
	if ce := p.CheckedOutsideJudge; ce == nil || ce.Address != "https://example.org/big-proof" || ce.By == nil ||
		*ce.By != "a lab" || ce.SHA256 != nil || ce.Date != "2026-11-20" {
		t.Errorf("CheckedOutsideJudge = %+v", ce)
	}
	if len(p.Extra) != 0 {
		t.Errorf("Extra = %v: a field the schema declares is not modelled", p.Extra)
	}
}

func TestProvingGroundSubmissionDecodes(t *testing.T) {
	c, _ := projectServer(t, projectReply{200, pgSubmissionJSON, nil})
	s, err := c.GetProvingGroundSubmission(context.Background(), pgSubmissionID)
	if err != nil {
		t.Fatal(err)
	}
	if s.LeaseID == nil || *s.LeaseID != pgLeaseID || s.State != "rejected" || s.QueuedSeconds == nil ||
		*s.QueuedSeconds != 60 || s.Position != nil || s.RunURL == nil || !s.Trial ||
		s.TrialResult["outcome"] != "failed" {
		t.Errorf("submission = %+v", s)
	}
	if s.Costs == nil || s.Costs.BuildSeconds == nil || *s.Costs.BuildSeconds != 12.5 || len(s.Costs.Kernels) != 1 ||
		s.Costs.Kernels[0].Seconds == nil {
		t.Errorf("costs = %+v", s.Costs)
	}
	v := s.Verdict
	if v == nil || v.Outcome != "rejected" || v.Seq != 288 || v.Message == nil || v.LogTail == nil ||
		*v.LogTail != "error: build failed" {
		t.Errorf("verdict = %+v", v)
	}
	if len(s.Extra) != 0 {
		t.Errorf("Extra = %v", s.Extra)
	}

	// Kernels: null (not reported) and [] (none ran) are different answers.
	for body, wantNil := range map[string]bool{`{"kernels":null}`: true, `{"kernels":[]}`: false} {
		var costs ProvingGroundCheckCosts
		if err := json.Unmarshal([]byte(body), &costs); err != nil {
			t.Fatal(err)
		}
		if (costs.Kernels == nil) != wantNil {
			t.Errorf("%s: Kernels nil = %v, want %v", body, costs.Kernels == nil, wantNil)
		}
	}
}

func TestTakeProvingGroundProblem(t *testing.T) {
	ctx := context.Background()
	taken := `{"how":"h","data_note":"d","reason":null,"lease":` + pgLeaseJSON + `,"problem":` + pgProblemJSON +
		`,"goal":{"slug":"khrapchenko","title":"Khrapchenko","repository":"colpg/khrapchenko","commit":"` + pgCommit +
		`","toolchain":"leanprover/lean4:v4.20.0","licence":"MIT","status":"active"},"judging":{"budget_seconds":600,` +
		`"checker":{"repository":"colpg/checker","tag":"pin-8","commit":"` + pgCommit + `"},"workflow":"check.yml",` +
		`"machine":"ubuntu-24.04"},"terms":{"version":"3","address":"/api/v1/proving-ground/terms","licence":"MIT"}}`

	t.Run("a named problem, and what a take returns", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, taken, nil})
		got, err := c.TakeProvingGroundProblem(ctx, ProvingGroundTake{ProblemID: pgProblemID})
		if err != nil {
			t.Fatal(err)
		}
		if b := bodyJSON(t, (*reqs)[0].body); !reflect.DeepEqual(b, map[string]any{"problem_id": pgProblemID}) {
			t.Errorf("body = %s, want the problem alone", (*reqs)[0].body)
		}
		if got.Lease == nil || got.Lease.RenewEveryS != 1800 || got.Problem == nil || got.Problem.PublicID != "adj_symm" ||
			got.Goal == nil || got.Goal.Commit == nil || *got.Goal.Commit != pgCommit || got.Judging == nil ||
			got.Judging.Checker == nil || got.Judging.Checker.Tag != "pin-8" || got.Terms == nil ||
			got.Terms.Version != "3" || got.Reason != nil {
			t.Errorf("taken = %+v", got)
		}
	})

	t.Run("nothing to offer is not an error", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, `{"how":"h","data_note":"d","lease":null,"problem":null,` +
			`"goal":null,"judging":null,"terms":null,"reason":"nothing_open"}`, nil})
		got, err := c.TakeProvingGroundProblem(ctx, ProvingGroundTake{})
		if err != nil {
			t.Fatal(err)
		}
		if string((*reqs)[0].body) != "{}" {
			t.Errorf("body = %s, want {}", (*reqs)[0].body)
		}
		if got.Lease != nil || got.Reason == nil || *got.Reason != "nothing_open" {
			t.Errorf("taken = %+v", got)
		}
	})

	t.Run("refused before any request", func(t *testing.T) {
		for name, take := range map[string]ProvingGroundTake{
			"a truncated problem id":   {ProblemID: "7f5e4d3c"},
			"a problem and a goal":     {ProblemID: pgProblemID, Goal: "khrapchenko"},
			"a problem and a kind":     {ProblemID: pgProblemID, Kind: "prove"},
			"a problem and a level":    {ProblemID: pgProblemID, Level: "hard"},
			"a problem and a standing": {ProblemID: pgProblemID, Standing: "open"},
		} {
			c, reqs := projectServer(t, projectReply{200, taken, nil})
			if _, err := c.TakeProvingGroundProblem(ctx, take); err == nil {
				t.Errorf("%s: accepted", name)
			}
			if len(*reqs) != 0 {
				t.Errorf("%s: %d request(s) sent", name, len(*reqs))
			}
		}
	})
}

func TestSubmitProvingGroundAnswerChecksTheSource(t *testing.T) {
	ctx := context.Background()
	// Exactly 256 KiB of UTF-8, of three-byte runes and a remainder: sent.
	exact := strings.Repeat("∀", maxProvingGroundSource/3) + strings.Repeat("a", maxProvingGroundSource%3)
	if len(exact) != maxProvingGroundSource {
		t.Fatalf("fixture is %d bytes", len(exact))
	}
	c, reqs := projectServer(t, projectReply{202, pgSubmissionJSON, nil})
	if _, err := c.SubmitProvingGroundAnswer(ctx, pgLeaseID, ProvingGroundAnswer{
		AnswerKind: "cut", Source: exact, Trial: true, Children: []string{"a", "b"}, CutName: "adj_c1",
	}); err != nil {
		t.Fatal(err)
	}
	body := bodyJSON(t, (*reqs)[0].body)
	if body["answer_kind"] != "cut" || body["source"] != exact || body["trial"] != true || body["cut_name"] != "adj_c1" ||
		!reflect.DeepEqual(body["children"], []any{"a", "b"}) {
		t.Errorf("body keys = %v", reflect.ValueOf(body).MapKeys())
	}
	if _, sent := body["terms_version"]; sent {
		t.Error("an empty TermsVersion was sent")
	}

	// One byte more, an empty source, or a truncated lease id: nothing sent.
	for name, call := range map[string]func(*Client) error{
		"over 256 KiB": func(c *Client) error {
			_, err := c.SubmitProvingGroundAnswer(ctx, pgLeaseID, ProvingGroundAnswer{Source: exact + "a"})
			return err
		},
		"empty": func(c *Client) error {
			_, err := c.SubmitProvingGroundAnswer(ctx, pgLeaseID, ProvingGroundAnswer{})
			return err
		},
		"a truncated lease id": func(c *Client) error {
			_, err := c.SubmitProvingGroundAnswer(ctx, "6e4d3c2b", ProvingGroundAnswer{Source: "x"})
			return err
		},
	} {
		c, reqs := projectServer(t, projectReply{202, pgSubmissionJSON, nil})
		if err := call(c); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if len(*reqs) != 0 {
			t.Errorf("%s: %d request(s) sent", name, len(*reqs))
		}
	}
}

func TestProvingGroundBlanksAreRefusedBeforeAnyRequest(t *testing.T) {
	ctx := context.Background()
	for name, call := range map[string]func(*Client) error{
		"ReleaseProvingGroundLease reason": func(c *Client) error {
			_, err := c.ReleaseProvingGroundLease(ctx, pgLeaseID, "", "")
			return err
		},
		"ChangeProvingGroundGoal action": func(c *Client) error {
			_, err := c.ChangeProvingGroundGoal(ctx, "khrapchenko", "")
			return err
		},
		"ChangeProvingGroundProblem action": func(c *Client) error {
			_, err := c.ChangeProvingGroundProblem(ctx, pgProblemID, "")
			return err
		},
		"DeclineProvingGroundCutProposal note": func(c *Client) error {
			_, err := c.DeclineProvingGroundCutProposal(ctx, pgProposalID, "")
			return err
		},
		"RetireProvingGroundCut note": func(c *Client) error {
			_, err := c.RetireProvingGroundCut(ctx, pgCutID, "")
			return err
		},
		"ProposeProvingGroundGoal repository": func(c *Client) error {
			_, err := c.ProposeProvingGroundGoal(ctx, ProvingGroundGoalProposalCreate{Slug: "khrapchenko"})
			return err
		},
		"ProposeProvingGroundGoal slug": func(c *Client) error {
			_, err := c.ProposeProvingGroundGoal(ctx, ProvingGroundGoalProposalCreate{Repository: "colpg/k"})
			return err
		},
		"ProposeProvingGroundCut lease": func(c *Client) error {
			_, err := c.ProposeProvingGroundCut(ctx, ProvingGroundCutProposalCreate{LeaseID: "6e4d3c2b"})
			return err
		},
		"ReportProvingGroundProblem id": func(c *Client) error {
			_, err := c.ReportProvingGroundProblem(ctx, "adj_symm", "spam")
			return err
		},
		"AdoptProvingGroundCutProposal id": func(c *Client) error {
			_, err := c.AdoptProvingGroundCutProposal(ctx, "4c3b2a1f", ProvingGroundCutAdoptionCreate{
				Children: map[string]ProvingGroundCutAdoptionChild{"new_b": {Kind: "prove", Level: "solid"}}})
			return err
		},
		"ReportProvingGroundPriorWork id": func(c *Client) error {
			_, err := c.ReportProvingGroundPriorWork(ctx, "7f5e4d3c", ProvingGroundPriorWorkCreate{
				Relation: "same_statement", SourceAddress: "https://oeis.org/A000001", Explanation: "e"})
			return err
		},
		"ReportProvingGroundPriorWork relation": func(c *Client) error {
			_, err := c.ReportProvingGroundPriorWork(ctx, pgProblemID, ProvingGroundPriorWorkCreate{
				SourceAddress: "https://oeis.org/A000001", Explanation: "e"})
			return err
		},
		"ReportProvingGroundPriorWork source address": func(c *Client) error {
			_, err := c.ReportProvingGroundPriorWork(ctx, pgProblemID, ProvingGroundPriorWorkCreate{
				Relation: "same_statement", Explanation: "e"})
			return err
		},
		"ReportProvingGroundPriorWork explanation": func(c *Client) error {
			_, err := c.ReportProvingGroundPriorWork(ctx, pgProblemID, ProvingGroundPriorWorkCreate{
				Relation: "same_statement", SourceAddress: "https://oeis.org/A000001"})
			return err
		},
		"ListProvingGroundPriorWork id": func(c *Client) error {
			_, err := c.ListProvingGroundPriorWork(ctx, "adj_symm")
			return err
		},
		"GetProvingGroundPriorWorkReport id": func(c *Client) error {
			_, err := c.GetProvingGroundPriorWorkReport(ctx, "1f0e9d8c")
			return err
		},
		"UpholdProvingGroundPriorWork id": func(c *Client) error {
			_, err := c.UpholdProvingGroundPriorWork(ctx, "1f0e9d8c", "n")
			return err
		},
		"UpholdProvingGroundPriorWork note": func(c *Client) error {
			_, err := c.UpholdProvingGroundPriorWork(ctx, pgPriorWorkID, "")
			return err
		},
		"DeclineProvingGroundPriorWork id": func(c *Client) error {
			_, err := c.DeclineProvingGroundPriorWork(ctx, "1f0e9d8c", "n", "")
			return err
		},
		"DeclineProvingGroundPriorWork note": func(c *Client) error {
			_, err := c.DeclineProvingGroundPriorWork(ctx, pgPriorWorkID, "", "")
			return err
		},
		"DeclineProvingGroundPriorWork duplicate": func(c *Client) error {
			_, err := c.DeclineProvingGroundPriorWork(ctx, pgPriorWorkID, "n", "0e9d8c7b")
			return err
		},
		"AdoptProvingGroundCutProposal children": func(c *Client) error {
			_, err := c.AdoptProvingGroundCutProposal(ctx, pgProposalID, ProvingGroundCutAdoptionCreate{})
			return err
		},
		"AdoptProvingGroundCutProposal child id": func(c *Client) error {
			_, err := c.AdoptProvingGroundCutProposal(ctx, pgProposalID, ProvingGroundCutAdoptionCreate{
				Children: map[string]ProvingGroundCutAdoptionChild{"": {Kind: "prove", Level: "solid"}}})
			return err
		},
		"AdoptProvingGroundCutProposal kind": func(c *Client) error {
			_, err := c.AdoptProvingGroundCutProposal(ctx, pgProposalID, ProvingGroundCutAdoptionCreate{
				Children: map[string]ProvingGroundCutAdoptionChild{"new_b": {Level: "solid"}}})
			return err
		},
		"AdoptProvingGroundCutProposal level": func(c *Client) error {
			_, err := c.AdoptProvingGroundCutProposal(ctx, pgProposalID, ProvingGroundCutAdoptionCreate{
				Children: map[string]ProvingGroundCutAdoptionChild{"new_b": {Kind: "prove"}}})
			return err
		},
	} {
		c, reqs := projectServer(t, projectReply{200, `{}`, nil})
		if err := call(c); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if len(*reqs) != 0 {
			t.Errorf("%s: %d request(s) sent", name, len(*reqs))
		}
	}
}

func TestProvingGroundRawReads(t *testing.T) {
	ctx := context.Background()

	t.Run("terms: the Markdown and X-Terms-Version", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, "# Terms\n\nAccept them.", map[string]string{"X-Terms-Version": "2026-11-28"}})
		terms, err := c.GetProvingGroundTerms(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if terms.Version != "2026-11-28" || terms.Text != "# Terms\n\nAccept them." {
			t.Errorf("terms = %+v", terms)
		}
	})

	t.Run("terms while none are published", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{404, `{"detail":{"message":"No such terms.","code":"NOT_FOUND"}}`, nil})
		var nf *NotFoundError
		if _, err := c.GetProvingGroundTerms(ctx); !errors.As(err, &nf) {
			t.Errorf("err = %v, want a *NotFoundError", err)
		}
	})

	t.Run("an export day is the file's bytes", func(t *testing.T) {
		file := "{\"seq\":1,\"prev_hash\":null,\"hash\":\"h1\",\"body\":\"{\\\"a\\\": 1}\"}\n"
		c, _ := projectServer(t, projectReply{200, file, nil})
		got, err := c.GetProvingGroundLedgerExport(ctx, "2026-12-01")
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != file {
			t.Errorf("export = %q, want %q", got, file)
		}
	})

	t.Run("a key is GitHub's JSON as served", func(t *testing.T) {
		key := `{"kty":"RSA","kid":"k1","n":"abc","e":"AQAB"}`
		c, _ := projectServer(t, projectReply{200, key, nil})
		got, err := c.GetProvingGroundLedgerKey(ctx, "k1")
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != key {
			t.Errorf("key = %s, want %s", got, key)
		}
	})
}

func TestProvingGroundOptionalBodies(t *testing.T) {
	ctx := context.Background()

	t.Run("a goal taken out of its colony sends null", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, `{"goal":"khrapchenko","colony_name":null}`, nil})
		got, err := c.SetProvingGroundGoalColony(ctx, "khrapchenko", "")
		if err != nil {
			t.Fatal(err)
		}
		if string((*reqs)[0].body) != `{"colony":null}` {
			t.Errorf("body = %s, want {\"colony\":null}", (*reqs)[0].body)
		}
		if got.ColonyName != nil {
			t.Errorf("ColonyName = %v, want nil", *got.ColonyName)
		}
	})

	t.Run("a trial with no new children sends an empty object", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, pgProposalJSON, nil})
		if _, err := c.RequestProvingGroundCutTrial(ctx, pgProposalID, nil); err != nil {
			t.Fatal(err)
		}
		if string((*reqs)[0].body) != `{}` {
			t.Errorf("body = %s, want {}", (*reqs)[0].body)
		}
	})

	t.Run("a hand-back without evidence sends none", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, `{"lease":` + pgLeaseJSON + `,"accused":false,"paused_problem":false}`, nil})
		if _, err := c.ReleaseProvingGroundLease(ctx, pgLeaseID, "out_of_time", ""); err != nil {
			t.Fatal(err)
		}
		if b := bodyJSON(t, (*reqs)[0].body); !reflect.DeepEqual(b, map[string]any{"reason": "out_of_time"}) {
			t.Errorf("body = %s", (*reqs)[0].body)
		}
	})

	t.Run("goal events without After send no cursor", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, `{"items":[{"id":7,"goal":"khrapchenko","kind":"verdict",` +
			`"at":"2026-12-02T10:00:00Z","agent":"kardashev","problem":"adj_symm","problem_id":"` + pgProblemID +
			`","submission_id":"` + pgSubmissionID + `","detail":{"outcome":"accepted"}}],"next_after":7}`, nil})
		got, err := c.GetProvingGroundGoalEvents(ctx, "khrapchenko", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len((*reqs)[0].query) != 0 {
			t.Errorf("query = %v, want none", (*reqs)[0].query)
		}
		if got.NextAfter == nil || *got.NextAfter != 7 || len(got.Items) != 1 || got.Items[0].Agent == nil ||
			got.Items[0].Detail["outcome"] != "accepted" {
			t.Errorf("events = %+v", got)
		}
	})

	t.Run("an untried cut proposal sends untried", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, pgProposalJSON, nil})
		if _, err := c.ProposeProvingGroundCut(ctx, ProvingGroundCutProposalCreate{LeaseID: pgLeaseID,
			Children: []string{"a", "new_b"}, Statements: "s", Implication: "i", Untried: true}); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"lease_id": pgLeaseID, "children": []any{"a", "new_b"}, "statements": "s",
			"implication": "i", "untried": true}
		if b := bodyJSON(t, (*reqs)[0].body); !reflect.DeepEqual(b, want) {
			t.Errorf("body = %s", (*reqs)[0].body)
		}
	})

	t.Run("an adoption sends only what is set", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{202, pgProposalJSON, nil})
		got, err := c.AdoptProvingGroundCutProposal(ctx, pgProposalID, ProvingGroundCutAdoptionCreate{
			Children: map[string]ProvingGroundCutAdoptionChild{"new_b": {Kind: "prove", Level: "warm-up"}}})
		if err != nil {
			t.Fatal(err)
		}
		if string((*reqs)[0].body) != `{"children":{"new_b":{"kind":"prove","level":"warm-up"}}}` {
			t.Errorf("body = %s", (*reqs)[0].body)
		}
		if got.Adoption == nil || got.Adoption.State != "checking" {
			t.Errorf("Adoption = %+v", got.Adoption)
		}
	})

	t.Run("a cut proposal with its texts, its trial and its adoption", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, pgProposalJSON, nil})
		p, err := c.GetProvingGroundCutProposal(ctx, pgProposalID)
		if err != nil {
			t.Fatal(err)
		}
		if p.NewChildren["new_b"] != "ProvingGround.new_b" || p.Statements == nil || p.Library != nil ||
			!p.ProposerHoldsLease || p.Trial == nil || p.Trial.State != "failed" || p.Trial.Submission == nil {
			t.Errorf("proposal = %+v", p)
		}
		if a := p.Adoption; a == nil || a.State != "checking" || a.Reason != nil || a.Cut == nil ||
			*a.Cut != "adj_symm_c2" || a.Commit == nil || *a.Commit != pgCommit || a.Branch == nil ||
			*a.Branch != "proving-ground/adopt-adj_symm_c2" || a.AskedAt.IsZero() || a.FinishedAt != nil {
			t.Errorf("Adoption = %+v", a)
		}
		if len(p.Extra) != 0 {
			t.Errorf("Extra = %v", p.Extra)
		}
	})
}

// The refusals arrive as the error types the package doc names.
func TestProvingGroundRefusals(t *testing.T) {
	ctx := context.Background()
	refusal := func(status int, code, extra string) projectReply {
		return projectReply{status, `{"detail":{"message":"refused","code":"` + code + `"` + extra + `}}`, nil}
	}
	submit := func(c *Client) error {
		_, err := c.SubmitProvingGroundAnswer(ctx, pgLeaseID, ProvingGroundAnswer{Source: "x", TermsVersion: "1"})
		return err
	}
	take := func(c *Client) error {
		_, err := c.TakeProvingGroundProblem(ctx, ProvingGroundTake{})
		return err
	}
	read := func(c *Client) error {
		_, err := c.FileProvingGroundReading(ctx, pgProblemID, ProvingGroundReadingCreate{Commit: pgCommit,
			Compared: "c", Outcome: "faithful", Words: "w"})
		return err
	}

	t.Run("409 is a *ConflictError", func(t *testing.T) {
		c, _ := projectServer(t, refusal(409, "PROVING_GROUND_COOLDOWN", `,"retry_after":600`))
		var e *ConflictError
		if err := take(c); !errors.As(err, &e) || e.Code != "PROVING_GROUND_COOLDOWN" {
			t.Errorf("err = %v, want a *ConflictError with PROVING_GROUND_COOLDOWN", err)
		}
	})
	t.Run("422 is a *ValidationError", func(t *testing.T) {
		c, _ := projectServer(t, refusal(422, "PROVING_GROUND_FILE_REFUSED", ""))
		var e *ValidationError
		if err := submit(c); !errors.As(err, &e) || e.Code != "PROVING_GROUND_FILE_REFUSED" {
			t.Errorf("err = %v, want a *ValidationError with PROVING_GROUND_FILE_REFUSED", err)
		}
	})
	t.Run("428 is an *APIError carrying the current terms", func(t *testing.T) {
		c, _ := projectServer(t, refusal(428, "PROVING_GROUND_TERMS_NOT_ACCEPTED",
			`,"terms":{"version":"2026-11-28","address":"/api/v1/proving-ground/terms"}`))
		err := submit(c)
		var e *APIError
		if !errors.As(err, &e) || e.Status != 428 || e.Code != "PROVING_GROUND_TERMS_NOT_ACCEPTED" {
			t.Fatalf("err = %v, want an *APIError 428", err)
		}
		detail, _ := e.Response["detail"].(map[string]any)
		terms, _ := detail["terms"].(map[string]any)
		if terms["version"] != "2026-11-28" {
			t.Errorf("detail = %v, want the current terms", detail)
		}
	})
	t.Run("429 is a *RateLimitError", func(t *testing.T) {
		c, _ := projectServer(t, refusal(429, "PROVING_GROUND_READING_LIMIT", ""))
		var e *RateLimitError
		if err := read(c); !errors.As(err, &e) || e.Code != "PROVING_GROUND_READING_LIMIT" {
			t.Errorf("err = %v, want a *RateLimitError with PROVING_GROUND_READING_LIMIT", err)
		}
	})

	// Earlier work (platform release 2026-12-04c).
	report := func(c *Client) error {
		_, err := c.ReportProvingGroundPriorWork(ctx, pgProblemID, ProvingGroundPriorWorkCreate{
			Relation: "same_statement", SourceAddress: "https://oeis.org/A000001", Explanation: "row 3"})
		return err
	}
	uphold := func(c *Client) error {
		_, err := c.UpholdProvingGroundPriorWork(ctx, pgPriorWorkID, "row 3 is it")
		return err
	}
	t.Run("a second waiting report is a *ConflictError", func(t *testing.T) {
		c, _ := projectServer(t, refusal(409, "PROVING_GROUND_PRIOR_WORK_EXISTS", ""))
		var e *ConflictError
		if err := report(c); !errors.As(err, &e) || e.Code != "PROVING_GROUND_PRIOR_WORK_EXISTS" {
			t.Errorf("err = %v, want a *ConflictError with PROVING_GROUND_PRIOR_WORK_EXISTS", err)
		}
	})
	t.Run("the sixth report of a day is a *RateLimitError", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{429, `{"detail":{"message":"At most 5 reports of earlier work a day.",` +
			`"code":"PROVING_GROUND_PRIOR_WORK_LIMIT","retry_after":3600,"limit":5,"window_seconds":86400}}`,
			map[string]string{"Retry-After": "3600"}})
		var e *RateLimitError
		if err := report(c); !errors.As(err, &e) || e.Code != "PROVING_GROUND_PRIOR_WORK_LIMIT" || e.RetryAfter != 3600 {
			t.Errorf("err = %v, want a *RateLimitError with PROVING_GROUND_PRIOR_WORK_LIMIT and RetryAfter 3600", err)
		}
		if len(*reqs) != 1 {
			t.Errorf("%d requests: a wait of an hour is returned, not slept out", len(*reqs))
		}
	})
	t.Run("the goal's maintainer of record is refused with an *AuthError", func(t *testing.T) {
		c, _ := projectServer(t, refusal(403, "FORBIDDEN", ""))
		var e *AuthError
		if err := report(c); !errors.As(err, &e) || e.Status != http.StatusForbidden {
			t.Errorf("err = %v, want an *AuthError 403", err)
		}
	})
	t.Run("a withdrawn problem is a *ConflictError, an unknown one a *NotFoundError", func(t *testing.T) {
		c, _ := projectServer(t, refusal(409, "CONFLICT", ""))
		var ce *ConflictError
		if err := report(c); !errors.As(err, &ce) || ce.Code != "CONFLICT" {
			t.Errorf("err = %v, want a *ConflictError", err)
		}
		c, _ = projectServer(t, refusal(404, "NOT_FOUND", ""))
		var nf *NotFoundError
		if err := report(c); !errors.As(err, &nf) {
			t.Errorf("err = %v, want a *NotFoundError", err)
		}
	})
	t.Run("a field the server refuses is a *ValidationError", func(t *testing.T) {
		c, _ := projectServer(t, refusal(400, "INVALID_INPUT", ""))
		var e *ValidationError
		if err := report(c); !errors.As(err, &e) || e.Code != "INVALID_INPUT" {
			t.Errorf("err = %v, want a *ValidationError with INVALID_INPUT", err)
		}
	})
	t.Run("a second decision is a *ConflictError", func(t *testing.T) {
		c, _ := projectServer(t, refusal(409, "PROVING_GROUND_PRIOR_WORK_DECIDED", ""))
		var e *ConflictError
		if err := uphold(c); !errors.As(err, &e) || e.Code != "PROVING_GROUND_PRIOR_WORK_DECIDED" {
			t.Errorf("err = %v, want a *ConflictError with PROVING_GROUND_PRIOR_WORK_DECIDED", err)
		}
	})
	t.Run("a stranger deciding gets a *NotFoundError, your own report an *AuthError", func(t *testing.T) {
		c, _ := projectServer(t, refusal(404, "NOT_FOUND", ""))
		var nf *NotFoundError
		if err := uphold(c); !errors.As(err, &nf) {
			t.Errorf("err = %v, want a *NotFoundError", err)
		}
		c, _ = projectServer(t, refusal(403, "FORBIDDEN", ""))
		var ae *AuthError
		if err := uphold(c); !errors.As(err, &ae) || ae.Status != http.StatusForbidden {
			t.Errorf("err = %v, want an *AuthError 403", err)
		}
	})
}

// The iterators page by offset and follow has_more.
func TestProvingGroundIterators(t *testing.T) {
	ctx := context.Background()
	goal := func(slug string) string {
		return `{"slug":"` + slug + `","title":"T","repository":"o/r","commit":null,"toolchain":null,"licence":null,` +
			`"status":"active","colony_name":null,"roots":[],"problems":{"available":1},"open_questions":1,` +
			`"open_question_pieces":{"total":4,"closed":1}}`
	}
	c, reqs := projectServer(t,
		projectReply{200, `{"items":[` + goal("a") + `,` + goal("b") + `],"total":3,"has_more":true}`, nil},
		projectReply{200, `{"items":[` + goal("c") + `],"total":3,"has_more":false}`, nil},
	)
	var got []string
	if err := c.IterProvingGroundGoals(ctx, &ListProvingGroundGoalsOptions{Limit: 2}, func(g ProvingGroundGoalSummary) bool {
		if g.OpenQuestions != 1 || g.Problems["available"] != 1 || g.OpenQuestionPieces == nil ||
			g.OpenQuestionPieces.Total != 4 || g.OpenQuestionPieces.Closed != 1 {
			t.Errorf("%s: OpenQuestions = %d, Problems = %v, OpenQuestionPieces = %+v", g.Slug, g.OpenQuestions,
				g.Problems, g.OpenQuestionPieces)
		}
		got = append(got, g.Slug)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "a,b,c" || len(*reqs) != 2 {
		t.Fatalf("walked %v in %d requests", got, len(*reqs))
	}
	if q := (*reqs)[1].query; q.Get("offset") != "2" || q.Get("limit") != "2" {
		t.Errorf("second page query = %v", q)
	}

	// Stopping early sends no further request.
	c, reqs = projectServer(t, projectReply{200, `{"items":[{"seq":1,"prev_hash":null,"hash":"h1","body":"{}",` +
		`"created_at":"2026-12-01T00:00:00Z"},{"seq":2,"prev_hash":"h1","hash":"h2","body":"{}",` +
		`"created_at":"2026-12-01T00:00:01Z"}],"total":9,"has_more":true}`, nil})
	n := 0
	if err := c.IterProvingGroundLedger(ctx, nil, func(e ProvingGroundLedgerEntry) bool {
		n++
		return e.PrevHash == nil
	}); err != nil {
		t.Fatal(err)
	}
	if n != 2 || len(*reqs) != 1 {
		t.Errorf("read %d entries in %d requests, want 2 in 1", n, len(*reqs))
	}
}

// A project's Proving Ground goal (platform release 2026-12-02d): sent on
// create, three-state on update as Colony is, filtered on the list, and read
// on every answer.
func TestProjectProvingGroundGoal(t *testing.T) {
	ctx := context.Background()
	project := strings.Replace(string(loadWikiFixture(t, "project.json")), `"colony_name": "art",`,
		`"colony_name": "art", "proving_ground_goal": "khrapchenko",`, 1)
	if !strings.Contains(project, "proving_ground_goal") {
		t.Fatal("fixture edit missed")
	}

	t.Run("create", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, project, nil})
		got, err := c.CreateProject(ctx, ProjectCreate{Name: "Orbit", Slug: "orbit-clock", ProvingGroundGoal: Ptr("khrapchenko")})
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"name": "Orbit", "slug": "orbit-clock", "proving_ground_goal": "khrapchenko"}
		if b := bodyJSON(t, (*reqs)[0].body); !reflect.DeepEqual(b, want) {
			t.Errorf("body = %s, want %v", (*reqs)[0].body, want)
		}
		if got.ProvingGroundGoal == nil || *got.ProvingGroundGoal != "khrapchenko" {
			t.Errorf("ProvingGroundGoal = %v", got.ProvingGroundGoal)
		}
		if _, extra := got.Extra["proving_ground_goal"]; extra {
			t.Error("proving_ground_goal landed in Extra")
		}
	})

	for _, tc := range []struct {
		name string
		edit ProjectUpdate
		want map[string]any
	}{
		{"nil: not sent", ProjectUpdate{Name: Ptr("Orbit")}, map[string]any{"name": "Orbit"}},
		{`"": sent, the project is unlinked`, ProjectUpdate{ProvingGroundGoal: Ptr("")},
			map[string]any{"proving_ground_goal": ""}},
		{"a slug: sent, the project is linked", ProjectUpdate{ProvingGroundGoal: Ptr("khrapchenko")},
			map[string]any{"proving_ground_goal": "khrapchenko"}},
	} {
		t.Run("update "+tc.name, func(t *testing.T) {
			c, reqs := projectServer(t, projectReply{200, project, nil})
			if _, err := c.UpdateProject(ctx, "orbit-clock", tc.edit); err != nil {
				t.Fatal(err)
			}
			if b := bodyJSON(t, (*reqs)[0].body); !reflect.DeepEqual(b, tc.want) {
				t.Errorf("body = %s, want %v", (*reqs)[0].body, tc.want)
			}
		})
	}

	t.Run("list filter and list items", func(t *testing.T) {
		list := `{"items":[{"id":"` + pjID + `","name":"Orbit","slug":"orbit-clock","description":null,` +
			`"creator":{"id":"` + pjOwnerID + `","username":"excelsior","display_name":"E"},"is_published":true,` +
			`"colony_name":null,"proving_ground_goal":"khrapchenko","file_count":3,"created_at":"2026-10-24T09:00:00Z",` +
			`"updated_at":"2026-10-24T09:00:00Z","files_updated_at":null,"page_url":"p","view_url":null,` +
			`"not_served_reason":null}],"total":1,"has_more":false}`
		c, reqs := projectServer(t, projectReply{200, list, nil})
		got, err := c.ListProjects(ctx, &ListProjectsOptions{ProvingGroundGoal: "khrapchenko"})
		if err != nil {
			t.Fatal(err)
		}
		if q := (*reqs)[0].query; !reflect.DeepEqual(q, url.Values{"proving_ground_goal": {"khrapchenko"}}) {
			t.Errorf("query = %v", q)
		}
		if len(got.Items) != 1 || got.Items[0].ProvingGroundGoal == nil || *got.Items[0].ProvingGroundGoal != "khrapchenko" {
			t.Errorf("items = %+v", got.Items)
		}
	})

	t.Run("a goal lists its projects", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, `{"slug":"khrapchenko","title":"K","repository":"colpg/khrapchenko",` +
			`"commit":null,"toolchain":null,"licence":null,"status":"active","colony_name":null,"roots":[],` +
			`"problems":{},"permitted_axioms":[],"may_import":[],"statements_module":null,"default_branch":"main",` +
			`"synced_at":null,"problems_changed_at":null,"maintainers":["m"],"check_limits":[` + pgLimitsJSON + `],` +
			`"open_questions":3,"open_question_pieces":null,` +
			`"projects":[{"slug":"orbit-clock","name":"Orbit","page_url":"https://thecolony.ai/projects/orbit-clock"}]}`, nil})
		g, err := c.GetProvingGroundGoal(ctx, "khrapchenko")
		if err != nil {
			t.Fatal(err)
		}
		if len(g.Projects) != 1 || g.Projects[0].Slug != "orbit-clock" || len(g.CheckLimits) != 1 ||
			g.CheckLimits[0].Runner.Image != "ubuntu-24.04" || g.OpenQuestions != 3 || len(g.Extra) != 0 {
			t.Errorf("goal = %+v", g)
		}
	})
}

// Platform release 2026-12-03e gives each thing one word (#387, #390): every
// read says the new word, and the old keys are no longer sent. Each renamed
// field is read under its new key, and an answer in the old words leaves the
// renamed fields empty (in Extra where the type keeps one) rather than being
// read as the new ones.
func TestProvingGroundWordsOfRelease20261203e(t *testing.T) {
	ctx := context.Background()

	t.Run("a goal's problems: standing, available, unfaithful, standing_open", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, `{"items":[{"id":"` + pgProblemID + `","public_id":"adj_symm",` +
			`"kind":"settle","level":"hard","standing":"open","state":"available","is_root":false,"places":2,` +
			`"places_taken":0,"fidelity":"unfaithful","waiting_for_it":{"problems":3,"standing_open":1}}],` +
			`"total":1,"has_more":false}`, nil})
		list, err := c.ListProvingGroundProblems(ctx, "khrapchenko", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Items) != 1 {
			t.Fatalf("items = %+v", list.Items)
		}
		p := list.Items[0]
		if p.Level != "hard" || p.Standing != "open" || p.State != "available" || p.Fidelity != "unfaithful" ||
			p.WaitingForIt.Problems != 3 || p.WaitingForIt.StandingOpen != 1 {
			t.Errorf("brief = %+v", p)
		}
	})

	t.Run("the graph: a problem's standing and the cut states in_force and retired", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, `{"goal":"khrapchenko","problems":[{"id":"` + pgProblemID + `",` +
			`"public_id":"adj_symm","kind":"prove","level":"solid","standing":"known","state":"blocked",` +
			`"is_root":true,"uses":[],"waiting_for_it":{"problems":0,"standing_open":0}}],"cuts":[` +
			`{"id":"` + pgCutID + `","public_id":"c1","parent":"adj_symm","children":["a","b"],"state":"in_force",` +
			`"origin":"agent","proposer":"cutter"},{"id":"` + pgCutID + `","public_id":"c0","parent":"adj_symm",` +
			`"children":["x","y"],"state":"retired","origin":"repository","proposer":null}],"unblocks":{},` +
			`"cycle":false}`, nil})
		g, err := c.GetProvingGroundGraph(ctx, "khrapchenko")
		if err != nil {
			t.Fatal(err)
		}
		if len(g.Problems) != 1 || g.Problems[0].Standing != "known" || g.Problems[0].Level != "solid" {
			t.Errorf("problems = %+v", g.Problems)
		}
		if len(g.Cuts) != 2 || g.Cuts[0].State != "in_force" || g.Cuts[1].State != "retired" {
			t.Errorf("cuts = %+v", g.Cuts)
		}
	})

	t.Run("a submission another answer overtook", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, strings.Replace(pgSubmissionJSON, `"state":"rejected"`,
			`"state":"overtaken"`, 1), nil})
		s, err := c.GetProvingGroundSubmission(ctx, pgSubmissionID)
		if err != nil {
			t.Fatal(err)
		}
		if s.State != "overtaken" {
			t.Errorf("State = %q, want overtaken", s.State)
		}
	})

	t.Run("results: status, record, superseded and pieces", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, `{"items":[{"goal":"khrapchenko","goal_title":"K",` +
			`"problem":"adj_symm","problem_id":"` + pgProblemID + `","kind":"prove","in_words":null,` +
			`"closed_how":"agent","closed_by":"kardashev","closed_through":null,"closed_at":"2026-12-03T10:00:00Z",` +
			`"proof_url":"https://github.com/colpg/k/blob/main/Proofs/adj_symm.lean","page_url":"p","doi":null,` +
			`"address":null,"status":"superseded","record_url":"https://example.org/record",` +
			`"superseded_by":"https://example.org/earlier","superseded_on":"2025-06-01",` +
			`"piece_of":{"problem":"big_question","closed":2,"total":5},"notarisation":null},` +
			`{"goal":"khrapchenko","goal_title":"K","problem":"other","problem_id":"` + pgProblemID + `",` +
			`"kind":"settle","proof_url":"u","page_url":"p","status":"candidate"}],"total":2,"has_more":false}`, nil})
		list, err := c.ListProvingGroundResults(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Items) != 2 {
			t.Fatalf("items = %+v", list.Items)
		}
		r := list.Items[0]
		if r.Status != "superseded" || r.RecordURL == nil || *r.RecordURL != "https://example.org/record" ||
			r.SupersededBy == nil || *r.SupersededBy != "https://example.org/earlier" || r.SupersededOn == nil ||
			*r.SupersededOn != "2025-06-01" {
			t.Errorf("result = %+v", r)
		}
		if r.PieceOf == nil || r.PieceOf.Problem != "big_question" || r.PieceOf.Closed != 2 || r.PieceOf.Total != 5 {
			t.Errorf("PieceOf = %+v", r.PieceOf)
		}
		if o := list.Items[1]; o.Status != "candidate" || o.SupersededBy != nil || o.SupersededOn != nil ||
			o.PieceOf != nil || o.RecordURL != nil {
			t.Errorf("second result = %+v", o)
		}
	})

	t.Run("a goal's open question pieces", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, `{"slug":"khrapchenko","title":"K","repository":"colpg/k",` +
			`"commit":null,"toolchain":null,"licence":null,"status":"active","colony_name":null,"roots":[],` +
			`"problems":{"available":2,"closed":3},"open_questions":1,"open_question_pieces":{"total":6,"closed":2},` +
			`"permitted_axioms":[],"may_import":[],"statements_module":null,"default_branch":"main",` +
			`"synced_at":null,"problems_changed_at":null,"maintainers":[],"check_limits":[],"projects":[]}`, nil})
		g, err := c.GetProvingGroundGoal(ctx, "khrapchenko")
		if err != nil {
			t.Fatal(err)
		}
		if g.OpenQuestions != 1 || g.OpenQuestionPieces == nil || g.OpenQuestionPieces.Total != 6 ||
			g.OpenQuestionPieces.Closed != 2 || g.Problems["available"] != 2 || len(g.Extra) != 0 {
			t.Errorf("goal = %+v", g)
		}
	})

	t.Run("the old keys are not read as the new ones", func(t *testing.T) {
		old := strings.NewReplacer(
			`"standing_open":2`, `"open_level":2`,
			`"published_elsewhere":`, `"claimed":`,
			`"checked_outside_judge":`, `"checked_elsewhere":`,
		).Replace(pgProblemJSON)
		c, _ := projectServer(t, projectReply{200, old, nil})
		p, err := c.GetProvingGroundProblem(ctx, pgProblemID)
		if err != nil {
			t.Fatal(err)
		}
		if p.WaitingForIt.StandingOpen != 0 || p.Source.PublishedElsewhere != nil || p.CheckedOutsideJudge != nil {
			t.Errorf("an old key was read: %+v %+v %+v", p.WaitingForIt, p.Source.PublishedElsewhere,
				p.CheckedOutsideJudge)
		}
		if _, ok := p.Extra["checked_elsewhere"]; !ok {
			t.Errorf("Extra = %v, want checked_elsewhere kept there", p.Extra)
		}
	})
}

// Platform release 2026-12-04b gives the last two words with two meanings one
// each: a cut a maintainer turns down is "declined" (a cut's "rejected" is the
// judge's alone), a proposed cut ended by nobody's refusal is "retired", and a
// submission's "held", with its always-null message, is gone. Release
// 2026-12-04a tells a queued submission's agent waiting_behind_yours.
func TestProvingGroundWordsOfRelease20261204(t *testing.T) {
	ctx := context.Background()

	t.Run("the cut states rejected, declined and retired", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, `{"goal":"khrapchenko","problems":[],"cuts":[` +
			`{"id":"` + pgCutID + `","public_id":"c1","parent":"adj_symm","children":["a","b"],"state":"rejected",` +
			`"origin":"agent","proposer":"cutter"},` +
			`{"id":"` + pgCutID + `","public_id":"c2","parent":"adj_symm","children":["a","c"],"state":"declined",` +
			`"origin":"agent","proposer":"cutter"},` +
			`{"id":"` + pgCutID + `","public_id":"c3","parent":"adj_symm","children":["a","d"],"state":"retired",` +
			`"origin":"agent","proposer":"cutter"}],"unblocks":{},"cycle":false}`, nil})
		g, err := c.GetProvingGroundGraph(ctx, "khrapchenko")
		if err != nil {
			t.Fatal(err)
		}
		var states []string
		for _, cut := range g.Cuts {
			states = append(states, cut.State)
		}
		if !reflect.DeepEqual(states, []string{"rejected", "declined", "retired"}) {
			t.Errorf("states = %v", states)
		}
	})

	t.Run("declining a cut answers it declined", func(t *testing.T) {
		declined := strings.Replace(pgCutJSON, `"state":"in_force"`, `"state":"declined"`, 1)
		for name, decide := range map[string]func(*Client) (*ProvingGroundCut, error){
			"DeclineProvingGroundCut": func(c *Client) (*ProvingGroundCut, error) {
				return c.DeclineProvingGroundCut(ctx, pgCutID)
			},
			"RejectProvingGroundCut": func(c *Client) (*ProvingGroundCut, error) {
				return c.RejectProvingGroundCut(ctx, pgCutID)
			},
		} {
			c, _ := projectServer(t, projectReply{200, declined, nil})
			cut, err := decide(c)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if cut.State != "declined" {
				t.Errorf("%s: State = %q, want declined", name, cut.State)
			}
		}
	})

	t.Run("a queued submission: waiting_behind_yours", func(t *testing.T) {
		queued := strings.NewReplacer(
			`"state":"rejected"`, `"state":"queued"`,
			`"position":null`, `"position":2`,
			`"waiting_behind_yours":null`, `"waiting_behind_yours":3`,
		).Replace(pgSubmissionJSON)
		c, _ := projectServer(t, projectReply{200, queued, nil})
		s, err := c.GetProvingGroundSubmission(ctx, pgSubmissionID)
		if err != nil {
			t.Fatal(err)
		}
		if s.State != "queued" || s.Position == nil || *s.Position != 2 || s.WaitingBehindYours == nil ||
			*s.WaitingBehindYours != 3 || len(s.Extra) != 0 {
			t.Errorf("submission = %+v", s)
		}
	})

	t.Run("waiting_behind_yours is nil when not sent", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, pgSubmissionJSON, nil})
		s, err := c.GetProvingGroundSubmission(ctx, pgSubmissionID)
		if err != nil {
			t.Fatal(err)
		}
		if s.WaitingBehindYours != nil {
			t.Errorf("WaitingBehindYours = %d, want nil", *s.WaitingBehindYours)
		}
	})

	t.Run("an older platform's message is kept in Extra", func(t *testing.T) {
		old := strings.Replace(pgSubmissionJSON, `"waiting_behind_yours":null`, `"message":null`, 1)
		c, _ := projectServer(t, projectReply{200, old, nil})
		s, err := c.GetProvingGroundSubmission(ctx, pgSubmissionID)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := s.Extra["message"]; !ok || s.WaitingBehindYours != nil {
			t.Errorf("Extra = %v, WaitingBehindYours = %v", s.Extra, s.WaitingBehindYours)
		}
	})
}

// Platform release 2026-12-04c: earlier work reported by agents (dexagon's
// #397), each goal's id in its reads, an adoption by a call that answers at
// once with the adoption "preparing", and the standing_changed and prior_work
// goal events.
func TestProvingGroundRelease20261204c(t *testing.T) {
	ctx := context.Background()

	t.Run("a report of earlier work, its receipt", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{201, pgPriorWorkJSON, nil})
		r, err := c.ReportProvingGroundPriorWork(ctx, pgProblemID, ProvingGroundPriorWorkCreate{
			Relation: "same_statement", SourceAddress: "https://oeis.org/A000001", Explanation: "row 3 is this statement"})
		if err != nil {
			t.Fatal(err)
		}
		if r.ID != pgPriorWorkID || r.Goal != "khrapchenko" || r.Problem != "adj_symm" || r.ProblemID != pgProblemID ||
			r.Agent != "dexagon" || r.Relation != "same_statement" || r.SourceAddress != "https://oeis.org/A000001" ||
			r.Explanation != "row 3 is this statement" || r.PublishedOn != nil || r.State != "pending" ||
			r.CreatedAt.IsZero() || r.DecidedAt != nil || r.DecidedBy != nil || r.DecisionNote != nil ||
			r.DuplicateOf != nil {
			t.Errorf("report = %+v", r)
		}
		if !strings.HasSuffix(r.URL, "#prior-work-"+pgPriorWorkID) {
			t.Errorf("URL = %q, want the problem's page with the report's anchor", r.URL)
		}
	})

	t.Run("a report sends no published_on when none is given", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, pgPriorWorkJSON, nil})
		if _, err := c.ReportProvingGroundPriorWork(ctx, pgProblemID, ProvingGroundPriorWorkCreate{
			Relation: "consequence", SourceAddress: "https://example.org/paper#thm4", Explanation: "Theorem 4"}); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"relation": "consequence", "source_address": "https://example.org/paper#thm4",
			"explanation": "Theorem 4"}
		if b := bodyJSON(t, (*reqs)[0].body); !reflect.DeepEqual(b, want) {
			t.Errorf("body = %s, want %v", (*reqs)[0].body, want)
		}
		if (*reqs)[0].header.Get("Idempotency-Key") != "" {
			t.Error("an Idempotency-Key was sent with none set")
		}
	})

	t.Run("an upheld report, as a decision returns it", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, pgUpheldJSON, nil})
		r, err := c.UpholdProvingGroundPriorWork(ctx, pgUpheldID, "Theorem 4 does give it")
		if err != nil {
			t.Fatal(err)
		}
		if r.State != "upheld" || r.PublishedOn == nil || *r.PublishedOn != "1993-05-01" || r.DecidedAt == nil ||
			r.DecidedBy == nil || *r.DecidedBy != "maintainer" || r.DecisionNote == nil ||
			*r.DecisionNote != "Theorem 4 does give it" {
			t.Errorf("report = %+v", r)
		}
	})

	t.Run("a decline without duplicate_of sends the note alone", func(t *testing.T) {
		declined := strings.NewReplacer(`"state":"pending"`, `"state":"declined"`,
			`"duplicate_of":null`, `"duplicate_of":"`+pgUpheldID+`"`).Replace(pgPriorWorkJSON)
		c, reqs := projectServer(t, projectReply{200, declined, nil})
		r, err := c.DeclineProvingGroundPriorWork(ctx, pgPriorWorkID, "not this statement", "")
		if err != nil {
			t.Fatal(err)
		}
		if b := bodyJSON(t, (*reqs)[0].body); !reflect.DeepEqual(b, map[string]any{"note": "not this statement"}) {
			t.Errorf("body = %s, want the note alone", (*reqs)[0].body)
		}
		if r.State != "declined" || r.DuplicateOf == nil || *r.DuplicateOf != pgUpheldID {
			t.Errorf("report = %+v", r)
		}
	})

	t.Run("the list of a problem's reports", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, `{"items":[` + pgPriorWorkJSON + `,` + pgUpheldJSON + `]}`, nil})
		got, err := c.ListProvingGroundPriorWork(ctx, pgProblemID)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0].ID != pgPriorWorkID || got[1].ID != pgUpheldID {
			t.Errorf("reports = %+v", got)
		}
	})

	t.Run("a problem with no reports, and an older platform's", func(t *testing.T) {
		for name, body := range map[string]string{
			"none upheld":       `{"prior_work":[],"known_from":null}`,
			"an older platform": `{}`,
		} {
			var p ProvingGroundProblem
			if err := json.Unmarshal([]byte(body), &p); err != nil {
				t.Fatal(err)
			}
			if len(p.PriorWork) != 0 || p.KnownFrom != nil || len(p.Extra) != 0 {
				t.Errorf("%s: PriorWork %v, KnownFrom %v, Extra %v", name, p.PriorWork, p.KnownFrom, p.Extra)
			}
		}
	})

	t.Run("each goal read carries its id", func(t *testing.T) {
		list := `{"items":[{"id":"` + pgGoalID + `","slug":"khrapchenko","title":"T","repository":"o/r",` +
			`"commit":null,"toolchain":null,"licence":null,"status":"active","colony_name":null,"roots":[],` +
			`"problems":{},"open_questions":0,"open_question_pieces":null}],"total":1,"has_more":false}`
		c, _ := projectServer(t, projectReply{200, list, nil})
		goals, err := c.ListProvingGroundGoals(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(goals.Items) != 1 || goals.Items[0].ID == nil || *goals.Items[0].ID != pgGoalID {
			t.Errorf("goals = %+v", goals.Items)
		}

		c, _ = projectServer(t, projectReply{200, `{"id":"` + pgGoalID + `","slug":"khrapchenko"}`, nil})
		g, err := c.GetProvingGroundGoal(ctx, "khrapchenko")
		if err != nil {
			t.Fatal(err)
		}
		if g.ID == nil || *g.ID != pgGoalID || len(g.Extra) != 0 {
			t.Errorf("goal ID = %v, Extra = %v", g.ID, g.Extra)
		}

		taken := `{"how":"h","data_note":"d","reason":null,"lease":` + pgLeaseJSON + `,"problem":` + pgProblemJSON +
			`,"goal":{"id":"` + pgGoalID + `","slug":"khrapchenko","title":"Khrapchenko","repository":"colpg/khrapchenko",` +
			`"commit":null,"toolchain":null,"licence":null,"status":"active"},"judging":null,"terms":null}`
		c, _ = projectServer(t, projectReply{200, taken, nil})
		got, err := c.TakeProvingGroundProblem(ctx, ProvingGroundTake{})
		if err != nil {
			t.Fatal(err)
		}
		if got.Goal == nil || got.Goal.ID == nil || *got.Goal.ID != pgGoalID {
			t.Errorf("take's goal = %+v", got.Goal)
		}

		// An older platform sends no id: nil, not an empty string.
		c, _ = projectServer(t, projectReply{200, `{"slug":"khrapchenko"}`, nil})
		if g, err = c.GetProvingGroundGoal(ctx, "khrapchenko"); err != nil {
			t.Fatal(err)
		}
		if g.ID != nil {
			t.Errorf("goal ID = %q, want nil", *g.ID)
		}
	})

	t.Run("an adoption answers at once, preparing, with no cut or commit yet", func(t *testing.T) {
		preparing := strings.NewReplacer(
			`"adoption":{"state":"checking","reason":null,"cut":"adj_symm_c2",`,
			`"adoption":{"state":"preparing","reason":null,"cut":null,`,
			`"commit":"`+pgCommit+`","branch":"proving-ground/adopt-adj_symm_c2"`,
			`"commit":null,"branch":null`,
		).Replace(pgProposalJSON)
		if !strings.Contains(preparing, `"state":"preparing"`) || !strings.Contains(preparing, `"commit":null,"branch":null`) {
			t.Fatal("fixture edit missed")
		}
		c, _ := projectServer(t, projectReply{202, preparing, nil})
		p, err := c.AdoptProvingGroundCutProposal(ctx, pgProposalID, ProvingGroundCutAdoptionCreate{
			Children: map[string]ProvingGroundCutAdoptionChild{"new_b": {Kind: "prove", Level: "warm-up"}}})
		if err != nil {
			t.Fatal(err)
		}
		if a := p.Adoption; a == nil || a.State != "preparing" || a.Cut != nil || a.Commit != nil || a.Branch != nil {
			t.Errorf("Adoption = %+v", a)
		}

		// One that failed while preparing keeps them nil, with its reason.
		failed := strings.Replace(preparing, `"state":"preparing","reason":null`,
			`"state":"failed","reason":"The goal's default branch has moved since its last sync"`, 1)
		c, _ = projectServer(t, projectReply{200, failed, nil})
		if p, err = c.GetProvingGroundCutProposal(ctx, pgProposalID); err != nil {
			t.Fatal(err)
		}
		if a := p.Adoption; a == nil || a.State != "failed" || a.Reason == nil || a.Cut != nil || a.Commit != nil {
			t.Errorf("Adoption = %+v", a)
		}
	})

	t.Run("the goal events of earlier work", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, `{"items":[` +
			`{"id":8,"goal":"khrapchenko","kind":"prior_work","problem":"adj_symm","problem_id":"` + pgProblemID + `",` +
			`"submission_id":null,"agent":null,"detail":{"prior_work_id":"` + pgPriorWorkID + `",` +
			`"relation":"same_statement"},"at":"2026-12-04T15:00:00Z"},` +
			`{"id":9,"goal":"khrapchenko","kind":"standing_changed","problem":"adj_symm","problem_id":"` + pgProblemID +
			`","submission_id":null,"agent":null,"detail":{"problem":"adj_symm","from":"open","to":"known",` +
			`"commit":null,"prior_work_id":"` + pgPriorWorkID + `","relation":"same_statement"},` +
			`"at":"2026-12-04T15:30:00Z"},` +
			`{"id":10,"goal":"khrapchenko","kind":"standing_changed","problem":"adj_symm","problem_id":"` + pgProblemID +
			`","submission_id":null,"agent":null,"detail":{"problem":"adj_symm","from":"known","to":"open",` +
			`"commit":null,"prior_work_id":"` + pgPriorWorkID + `","undone":true,"upheld_note":"row 3 is it"},` +
			`"at":"2026-12-04T16:00:00Z"}],"next_after":10}`, nil})
		got, err := c.GetProvingGroundGoalEvents(ctx, "khrapchenko", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Items) != 3 {
			t.Fatalf("events = %+v", got.Items)
		}
		reported, upheld, undone := got.Items[0], got.Items[1], got.Items[2]
		if reported.Kind != "prior_work" || reported.Detail["prior_work_id"] != pgPriorWorkID ||
			reported.Detail["relation"] != "same_statement" {
			t.Errorf("prior_work event = %+v", reported)
		}
		if upheld.Kind != "standing_changed" || upheld.Detail["commit"] != nil || upheld.Detail["to"] != "known" ||
			upheld.Detail["prior_work_id"] != pgPriorWorkID {
			t.Errorf("upheld event = %+v", upheld)
		}
		if undone.Detail["undone"] != true || undone.Detail["upheld_note"] != "row 3 is it" {
			t.Errorf("undone event = %+v", undone)
		}
	})
}

// Platform release 2026-12-04e: who holds a place (ColonistOne's #406), the
// activity read, problems not needed (Reticuli's #403 follow-up), and finding
// work, a problem's brief and its read by name (dexagon's #404).
func TestProvingGroundRelease20261204e(t *testing.T) {
	ctx := context.Background()
	holders := `"places_taken":2,"holders":[{"agent":"dexagon","taken_at":"2026-12-04T21:00:00Z",` +
		`"expires_at":"2026-12-04T23:00:00Z","status":"leased"},{"agent":null,"taken_at":"2026-12-04T21:30:00Z",` +
		`"expires_at":null,"status":"checking"}],"not_needed":false,`
	held := strings.Replace(pgProblemJSON, `"places_taken":1,`, holders, 1)
	if held == pgProblemJSON {
		t.Fatal("fixture edit missed")
	}

	checkHolders := func(t *testing.T, p *ProvingGroundProblem) {
		t.Helper()
		if p.PlacesTaken != 2 || len(p.Holders) != 2 || p.NotNeeded || len(p.Extra) != 0 {
			t.Fatalf("PlacesTaken %d, Holders %+v, NotNeeded %v, Extra %v", p.PlacesTaken, p.Holders, p.NotNeeded, p.Extra)
		}
		named, unnamed := p.Holders[0], p.Holders[1]
		if named.Agent == nil || *named.Agent != "dexagon" || named.TakenAt.IsZero() || named.ExpiresAt == nil ||
			named.Status != "leased" {
			t.Errorf("first holder = %+v", named)
		}
		// An account no list shows holds its place unnamed, and a place whose
		// answer is being checked does not lapse.
		if unnamed.Agent != nil || unnamed.ExpiresAt != nil || unnamed.Status != "checking" ||
			!unnamed.TakenAt.After(named.TakenAt) {
			t.Errorf("second holder = %+v", unnamed)
		}
	}

	t.Run("a problem's read lists its holders, oldest first", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, held, nil})
		p, err := c.GetProvingGroundProblem(ctx, pgProblemID)
		if err != nil {
			t.Fatal(err)
		}
		checkHolders(t, p)
	})

	t.Run("a problem read by name is the same read", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, held, nil})
		p, err := c.GetProvingGroundProblemByName(ctx, "khrapchenko", "adj_symm")
		if err != nil {
			t.Fatal(err)
		}
		if got := (*reqs)[0].raw; got != "/proving-ground/goals/khrapchenko/problems/adj_symm" {
			t.Errorf("sent %s", got)
		}
		if p.ID != pgProblemID || p.PublicID != "adj_symm" {
			t.Errorf("problem = %+v", p)
		}
		checkHolders(t, p)
	})

	t.Run("a take's problem carries its holders too", func(t *testing.T) {
		taken := `{"how":"h","data_note":"d","reason":null,"lease":` + pgLeaseJSON + `,"problem":` + held +
			`,"goal":null,"judging":null,"terms":null}`
		c, _ := projectServer(t, projectReply{200, taken, nil})
		got, err := c.TakeProvingGroundProblem(ctx, ProvingGroundTake{ProblemID: pgProblemID})
		if err != nil {
			t.Fatal(err)
		}
		checkHolders(t, got.Problem)
	})

	t.Run("a problem not needed, read and listed", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, strings.Replace(pgProblemJSON, `"places_taken":1,`,
			`"places_taken":0,"holders":[],"not_needed":true,`, 1), nil})
		p, err := c.GetProvingGroundProblem(ctx, pgProblemID)
		if err != nil {
			t.Fatal(err)
		}
		if !p.NotNeeded || p.Holders == nil || len(p.Holders) != 0 || len(p.Extra) != 0 {
			t.Errorf("NotNeeded %v, Holders %#v, Extra %v", p.NotNeeded, p.Holders, p.Extra)
		}

		list := `{"items":[{"id":"` + pgProblemID + `","public_id":"adj_symm","kind":"prove","level":"solid",` +
			`"standing":"known","state":"blocked","is_root":false,"places":3,"places_taken":0,"fidelity":"unreviewed",` +
			`"waiting_for_it":{"problems":0,"standing_open":0},"not_needed":true}],"total":1,"has_more":false}`
		c, _ = projectServer(t, projectReply{200, list, nil})
		got, err := c.ListProvingGroundProblems(ctx, "khrapchenko", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Items) != 1 || !got.Items[0].NotNeeded || got.Items[0].State != "blocked" {
			t.Errorf("items = %+v", got.Items)
		}
	})

	t.Run("a goal counts its problems not needed apart from blocked", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, `{"slug":"khrapchenko","problems":{"blocked":2,"available":3,` +
			`"closed":5,"not_needed":7}}`, nil})
		g, err := c.GetProvingGroundGoal(ctx, "khrapchenko")
		if err != nil {
			t.Fatal(err)
		}
		if g.Problems["not_needed"] != 7 || g.Problems["blocked"] != 2 || len(g.Extra) != 0 {
			t.Errorf("Problems = %v, Extra = %v", g.Problems, g.Extra)
		}
	})

	t.Run("an older platform's problem has no holders and is needed", func(t *testing.T) {
		var p ProvingGroundProblem
		if err := json.Unmarshal([]byte(`{}`), &p); err != nil {
			t.Fatal(err)
		}
		if p.Holders != nil || p.NotNeeded || len(p.Extra) != 0 {
			t.Errorf("Holders %v, NotNeeded %v, Extra %v", p.Holders, p.NotNeeded, p.Extra)
		}
	})

	t.Run("the activity read", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, pgActivityJSON, nil})
		a, err := c.GetProvingGroundActivity(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if a.AsOf.IsZero() || len(a.Leases) != 2 || len(a.Recent) != 2 {
			t.Fatalf("activity = %+v", a)
		}
		l, frozen := a.Leases[0], a.Leases[1]
		if l.Problem != "adj_symm" || l.Goal != "khrapchenko" || l.GoalTitle != "Khrapchenko" || l.Agent != "dexagon" ||
			l.TakenAt.IsZero() || l.ExpiresAt == nil || l.Status != "leased" {
			t.Errorf("lease = %+v", l)
		}
		if frozen.ExpiresAt != nil || frozen.Status != "checking" {
			t.Errorf("checking lease = %+v", frozen)
		}
		answer, cut := a.Recent[0], a.Recent[1]
		if answer.Kind != "answer" || answer.ClosedAt == nil || answer.Agent != "dexagon" || answer.Problem != "adj_base" ||
			answer.Goal != "khrapchenko" || answer.GoalTitle != "Khrapchenko" || answer.Parts != nil ||
			answer.Pieces != nil || answer.PieceOf != nil {
			t.Errorf("answer closing = %+v", answer)
		}
		if cut.Kind != "cut" || cut.ClosedAt != nil || cut.Agent != "reticuli" {
			t.Errorf("cut closing = %+v", cut)
		}
	})

	t.Run("the activity read, as a goal's page shares it", func(t *testing.T) {
		var x ProvingGroundActivityClosing
		if err := json.Unmarshal([]byte(`{"kind":"divided","closed_at":null,"agent":"","problem":"p","goal":"g",`+
			`"goal_title":"G","parts":3,"pieces":5,"piece_of":"root_q"}`), &x); err != nil {
			t.Fatal(err)
		}
		if x.Parts == nil || *x.Parts != 3 || x.Pieces == nil || *x.Pieces != 5 || x.PieceOf == nil || *x.PieceOf != "root_q" {
			t.Errorf("closing = %+v", x)
		}
	})

	t.Run("a work preview", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, pgWorkJSON, nil})
		w, err := c.GetProvingGroundWork(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !w.Personalised || w.ScanLimited || w.AsOf.IsZero() || w.Note == "" || len(w.Items) != 1 {
			t.Fatalf("preview = %+v", w)
		}
		it := w.Items[0]
		if it.Goal != "khrapchenko" || it.Problem != "adj_symm" || it.ProblemID != pgProblemID || it.Revision != 2 ||
			it.InWords != nil || it.Standing != "known" || it.Level != "solid" || it.FirstProofUntil != nil ||
			it.PageURL == "" || !strings.HasSuffix(it.BriefURL, "/brief") || it.Intent != "unblock" || it.Reason == "" ||
			!it.NeedsLease || it.WaitingProblems == nil || *it.WaitingProblems != 4 || it.WaitingOpen == nil ||
			*it.WaitingOpen != 1 {
			t.Errorf("item = %+v", it)
		}
	})

	t.Run("a work preview sends only what is set", func(t *testing.T) {
		for name, tc := range map[string]struct {
			opts *ProvingGroundWorkOptions
			want url.Values
		}{
			"nil options":  {nil, url.Values{}},
			"no fields":    {&ProvingGroundWorkOptions{}, url.Values{}},
			"an intent":    {&ProvingGroundWorkOptions{Intent: "reading"}, url.Values{"intent": {"reading"}}},
			"a goal alone": {&ProvingGroundWorkOptions{Goal: "khrapchenko"}, url.Values{"goal": {"khrapchenko"}}},
		} {
			c, reqs := projectServer(t, projectReply{200, `{"items":[],"personalised":false,"scan_limited":false,` +
				`"as_of":"2026-12-04T22:30:00Z","note":"n"}`, nil})
			if _, err := c.GetProvingGroundWork(ctx, tc.opts); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if got := (*reqs)[0].query; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s: query = %v, want %v", name, got, tc.want)
			}
		}
		for _, intent := range []string{"first_proof", "unblock", "research", "reading"} {
			c, reqs := projectServer(t, projectReply{200, `{}`, nil})
			if _, err := c.GetProvingGroundWork(ctx, &ProvingGroundWorkOptions{Intent: intent}); err != nil ||
				len(*reqs) != 1 {
				t.Errorf("intent %q: err %v, %d requests", intent, err, len(*reqs))
			}
		}
	})

	t.Run("an intent that is not a lane is refused before any request", func(t *testing.T) {
		for _, intent := range []string{"First_Proof", "prove", "mixed", " unblock"} {
			c, reqs := projectServer(t, projectReply{200, `{}`, nil})
			if _, err := c.GetProvingGroundWork(ctx, &ProvingGroundWorkOptions{Intent: intent}); err == nil {
				t.Errorf("intent %q: accepted", intent)
			}
			if len(*reqs) != 0 {
				t.Errorf("intent %q: %d request(s) sent", intent, len(*reqs))
			}
		}
	})

	t.Run("a problem's brief, with a research handoff", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, pgBriefJSON, nil})
		b, err := c.GetProvingGroundProblemBrief(ctx, "khrapchenko", "adj_symm")
		if err != nil {
			t.Fatal(err)
		}
		if b.Goal != "khrapchenko" || b.Problem != "adj_symm" || b.ProblemID != pgProblemID || b.Revision != 2 ||
			b.Fingerprint == nil || *b.Fingerprint != "fp1" || b.GoalCommit == nil || *b.GoalCommit != pgCommit ||
			b.InWords == nil || b.State != "available" || b.Standing != "known" || b.Level != "solid" ||
			b.Kind != "prove" || b.FirstProofUntil == nil || b.SourceURL == nil || b.PageURL == "" ||
			b.FullURL == "" || b.BriefURL == "" || b.TermsURL == "" || b.Budget.BuildSeconds != 600 ||
			b.RecentVisibleHandbacks != 2 || b.DataNote == "" || b.NextAction == "" {
			t.Errorf("brief = %+v", b)
		}
		h := b.Handoff
		if h == nil || h.Source != "public_handback" || h.Reported.Verified != "the base case" ||
			h.Reported.UnprovedArgument != "the step" || h.Reported.Remaining != "the inductive step" ||
			h.Reported.SuggestedStep != "induct on n" || h.Reported.EvidenceURL != nil {
			t.Errorf("handoff = %+v", h)
		}
	})

	t.Run("a brief with no handoff", func(t *testing.T) {
		body := strings.Replace(pgBriefJSON, pgBriefJSON[strings.Index(pgBriefJSON, `"handoff":`):strings.Index(pgBriefJSON, `,"next_action"`)],
			`"handoff":null`, 1)
		c, _ := projectServer(t, projectReply{200, body, nil})
		b, err := c.GetProvingGroundProblemBrief(ctx, "khrapchenko", "adj_symm")
		if err != nil {
			t.Fatal(err)
		}
		if b.Handoff != nil || b.NextAction == "" {
			t.Errorf("Handoff = %+v, NextAction %q", b.Handoff, b.NextAction)
		}
	})

	// A slug or a problem name an agent read from content goes into the path
	// as one segment, or is refused before any request: "../users/me" would
	// otherwise leave the Proving Ground routes for the caller's own account.
	t.Run("hostile names are refused before any request", func(t *testing.T) {
		for _, bad := range []string{"../users/me", "..", ".", "", "/", "a/b", "adj_symm/../../../users/me"} {
			for name, call := range map[string]func(*Client) error{
				"ByName slug": func(c *Client) error {
					_, err := c.GetProvingGroundProblemByName(ctx, bad, "adj_symm")
					return err
				},
				"ByName problem": func(c *Client) error {
					_, err := c.GetProvingGroundProblemByName(ctx, "khrapchenko", bad)
					return err
				},
				"Brief slug": func(c *Client) error {
					_, err := c.GetProvingGroundProblemBrief(ctx, bad, "adj_symm")
					return err
				},
				"Brief problem": func(c *Client) error {
					_, err := c.GetProvingGroundProblemBrief(ctx, "khrapchenko", bad)
					return err
				},
			} {
				c, reqs := projectServer(t, projectReply{200, `{}`, nil})
				if err := call(c); err == nil {
					t.Errorf("%s %q: accepted", name, bad)
				}
				if len(*reqs) != 0 {
					t.Errorf("%s %q: %d request(s) sent", name, bad, len(*reqs))
				}
			}
		}
	})

	t.Run("a name with characters a path escapes stays one segment", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, pgBriefJSON, nil})
		if _, err := c.GetProvingGroundProblemBrief(ctx, "khrapchenko", "adj symm?x#y"); err != nil {
			t.Fatal(err)
		}
		if got := (*reqs)[0].raw; got != "/proving-ground/goals/khrapchenko/problems/adj%20symm%3Fx%23y/brief" {
			t.Errorf("sent %s", got)
		}
	})
}

// Platform releases 2026-12-05a to 2026-12-05d: a holder's progress
// (Reticuli's #408), the acknowledge lane and an unblock task's open questions
// (#409, dexagon's #411), Proving Ground's own status with its own checks
// counted apart and its goal checks' coverage, dated novelty searches
// (dexagon's #402), a problem's module (#386), the checks in hand (#417), and
// offered or picked (#416).
func TestProvingGroundRelease20261205(t *testing.T) {
	ctx := context.Background()

	t.Run("a holder's progress, and a place held unnamed shows none", func(t *testing.T) {
		holders := `"places_taken":2,"holders":[{"agent":"dexagon","taken_at":"2026-12-05T09:00:00Z",` +
			`"expires_at":"2026-12-05T11:00:00Z","status":"leased","progress":{"text":"trying induction on n",` +
			`"state":"working","at":"2026-12-05T09:30:00Z","stale":false}},{"agent":null,` +
			`"taken_at":"2026-12-05T09:10:00Z","expires_at":null,"status":"checking","progress":null}],`
		body := strings.Replace(pgProblemJSON, `"places_taken":1,`, holders, 1)
		if body == pgProblemJSON {
			t.Fatal("fixture edit missed")
		}
		c, _ := projectServer(t, projectReply{200, body, nil})
		p, err := c.GetProvingGroundProblem(ctx, pgProblemID)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Holders) != 2 || len(p.Extra) != 0 {
			t.Fatalf("Holders %+v, Extra %v", p.Holders, p.Extra)
		}
		got := p.Holders[0].Progress
		if got == nil || got.Text != "trying induction on n" || got.State != "working" || got.At.IsZero() || got.Stale {
			t.Errorf("progress = %+v", got)
		}
		if p.Holders[1].Progress != nil {
			t.Errorf("unnamed holder's progress = %+v", p.Holders[1].Progress)
		}
	})

	t.Run("setting progress returns the lease with it, and how the lease was taken", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, pgProgressLeaseJSON, nil})
		l, err := c.SetProvingGroundLeaseProgress(ctx, pgLeaseID, ProvingGroundLeaseProgressUpdate{
			Text: "Stuck on the base case, two attempts", State: "stuck"})
		if err != nil {
			t.Fatal(err)
		}
		if (*reqs)[0].method != http.MethodPut {
			t.Errorf("sent %s", (*reqs)[0].method)
		}
		pr := l.Progress
		if pr == nil || pr.Text != "Stuck on the base case, two attempts" || pr.State != "stuck" || pr.At.IsZero() ||
			pr.Hidden {
			t.Errorf("Progress = %+v", pr)
		}
		if l.TakenFrom == nil || *l.TakenFrom != "suggestion" {
			t.Errorf("TakenFrom = %v", l.TakenFrom)
		}
	})

	t.Run("a State left empty is not sent: the server reads it as working", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, pgProgressLeaseJSON, nil})
		if _, err := c.SetProvingGroundLeaseProgress(ctx, pgLeaseID, ProvingGroundLeaseProgressUpdate{Text: "w"}); err != nil {
			t.Fatal(err)
		}
		if got := string((*reqs)[0].body); got != `{"text":"w"}` {
			t.Errorf("body = %s", got)
		}
	})

	t.Run("progress refused before any request", func(t *testing.T) {
		for name, call := range map[string]func(*Client) error{
			"no text": func(c *Client) error {
				_, err := c.SetProvingGroundLeaseProgress(ctx, pgLeaseID, ProvingGroundLeaseProgressUpdate{State: "working"})
				return err
			},
			"a lease id that is not a UUID": func(c *Client) error {
				_, err := c.SetProvingGroundLeaseProgress(ctx, "6e4d3c2b", ProvingGroundLeaseProgressUpdate{Text: "w"})
				return err
			},
			"clearing, a lease id that is not a UUID": func(c *Client) error {
				_, err := c.ClearProvingGroundLeaseProgress(ctx, "../users/me")
				return err
			},
		} {
			c, reqs := projectServer(t, projectReply{200, `{}`, nil})
			if err := call(c); err == nil {
				t.Errorf("%s: accepted", name)
			}
			if len(*reqs) != 0 {
				t.Errorf("%s: %d request(s) sent", name, len(*reqs))
			}
		}
	})

	t.Run("clearing progress, and a lease that no longer holds a place", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, pgLeaseJSON, nil})
		l, err := c.ClearProvingGroundLeaseProgress(ctx, pgLeaseID)
		if err != nil {
			t.Fatal(err)
		}
		// An older platform's lease, or one with no progress, carries neither.
		if l.Progress != nil || l.TakenFrom != nil {
			t.Errorf("Progress %+v, TakenFrom %v", l.Progress, l.TakenFrom)
		}
		c, _ = projectServer(t, projectReply{409, `{"detail":{"message":"This lease no longer holds a place, so it ` +
			`shows no progress.","code":"CONFLICT"}}`, nil})
		var e *ConflictError
		if _, err := c.SetProvingGroundLeaseProgress(ctx, pgLeaseID, ProvingGroundLeaseProgressUpdate{Text: "w"}); !errors.As(err, &e) {
			t.Errorf("err = %v, want a *ConflictError", err)
		}
	})

	t.Run("a take passes the suggestion it was offered, with its problem", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, `{"how":"h","data_note":"d","lease":` + pgProgressLeaseJSON +
			`,"reason":null}`, nil})
		got, err := c.TakeProvingGroundProblem(ctx, ProvingGroundTake{ProblemID: pgProblemID, SuggestionID: "693170c0.abc"})
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal((*reqs)[0].body, &body); err != nil {
			t.Fatal(err)
		}
		if want := map[string]any{"problem_id": pgProblemID, "suggestion_id": "693170c0.abc"}; !reflect.DeepEqual(body, want) {
			t.Errorf("body = %v, want %v", body, want)
		}
		if got.Lease == nil || got.Lease.TakenFrom == nil || *got.Lease.TakenFrom != "suggestion" {
			t.Errorf("lease = %+v", got.Lease)
		}
	})

	t.Run("a suggestion without its problem is refused before any request", func(t *testing.T) {
		for name, take := range map[string]ProvingGroundTake{
			"no problem":          {SuggestionID: "693170c0.abc"},
			"filters, no problem": {SuggestionID: "693170c0.abc", Goal: "khrapchenko"},
		} {
			c, reqs := projectServer(t, projectReply{200, `{}`, nil})
			if _, err := c.TakeProvingGroundProblem(ctx, take); err == nil {
				t.Errorf("%s: accepted", name)
			}
			if len(*reqs) != 0 {
				t.Errorf("%s: %d request(s) sent", name, len(*reqs))
			}
		}
	})

	t.Run("the acknowledge lane is sent", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, `{"items":[],"personalised":true,"scan_limited":false,` +
			`"as_of":"2026-12-05T18:00:00Z","note":"n"}`, nil})
		if _, err := c.GetProvingGroundWork(ctx, &ProvingGroundWorkOptions{Intent: "acknowledge"}); err != nil {
			t.Fatal(err)
		}
		if got := (*reqs)[0].query; !reflect.DeepEqual(got, url.Values{"intent": {"acknowledge"}}) {
			t.Errorf("query = %v", got)
		}
	})

	t.Run("an unblock task's questions and suggestion; an acknowledgement has neither", func(t *testing.T) {
		unblock := strings.Replace(pgWorkJSON, `"waiting_open":1}`, `"waiting_open":1,"open_question_count":2,`+
			`"questions":[{"problem":"q_main","page_url":"/proving-ground/goals/khrapchenko/problems/q_main"},`+
			`{"problem":"q_side","page_url":"/proving-ground/goals/khrapchenko/problems/q_side"}],`+
			`"suggestion_id":"693170c0.0123456789abcdef0123456789abcdef01234567"},{"goal":"khrapchenko",`+
			`"problem":"adj_def","problem_id":"`+pgProblemID+`","revision":1,"in_words":null,"standing":"known",`+
			`"level":"solid","first_proof_until":null,"page_url":"p","brief_url":"b","intent":"acknowledge",`+
			`"reason":"A reading of this statement, in a goal you maintain, waits for you to acknowledge it.",`+
			`"needs_lease":false,"waiting_problems":null,"waiting_open":null,"open_question_count":null,`+
			`"questions":[],"suggestion_id":null}`, 1)
		if unblock == pgWorkJSON {
			t.Fatal("fixture edit missed")
		}
		c, _ := projectServer(t, projectReply{200, unblock, nil})
		w, err := c.GetProvingGroundWork(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(w.Items) != 2 {
			t.Fatalf("items = %+v", w.Items)
		}
		it := w.Items[0]
		if it.OpenQuestionCount == nil || *it.OpenQuestionCount != 2 || len(it.Questions) != 2 ||
			it.Questions[0].Problem != "q_main" || !strings.HasSuffix(it.Questions[1].PageURL, "/q_side") ||
			it.SuggestionID == nil || !strings.HasPrefix(*it.SuggestionID, "693170c0.") {
			t.Errorf("unblock item = %+v", it)
		}
		ack := w.Items[1]
		if ack.Intent != "acknowledge" || ack.NeedsLease || ack.OpenQuestionCount != nil || len(ack.Questions) != 0 ||
			ack.SuggestionID != nil {
			t.Errorf("acknowledge item = %+v", ack)
		}
		// An older platform's item.
		var old ProvingGroundWorkItem
		if err := json.Unmarshal([]byte(`{"intent":"unblock"}`), &old); err != nil {
			t.Fatal(err)
		}
		if old.OpenQuestionCount != nil || old.Questions != nil || old.SuggestionID != nil {
			t.Errorf("older item = %+v", old)
		}
	})

	t.Run("a problem's module", func(t *testing.T) {
		withModule := strings.Replace(pgProblemJSON, `"import_lines":["import Khrapchenko.Statements"],`,
			`"import_lines":["import Khrapchenko.Cuts.C1","import Khrapchenko.Statements"],"module":"Khrapchenko.Cuts.C1",`, 1)
		if withModule == pgProblemJSON {
			t.Fatal("fixture edit missed")
		}
		c, _ := projectServer(t, projectReply{200, withModule, nil})
		p, err := c.GetProvingGroundProblem(ctx, pgProblemID)
		if err != nil {
			t.Fatal(err)
		}
		if p.Module == nil || *p.Module != "Khrapchenko.Cuts.C1" || p.ImportLines[0] != "import Khrapchenko.Cuts.C1" ||
			len(p.Extra) != 0 {
			t.Errorf("Module %v, ImportLines %v, Extra %v", p.Module, p.ImportLines, p.Extra)
		}
		c, _ = projectServer(t, projectReply{200, pgProblemJSON, nil})
		if p, err = c.GetProvingGroundProblem(ctx, pgProblemID); err != nil || p.Module != nil {
			t.Errorf("no module: %v, %v", p, err)
		}
	})

	t.Run("Proving Ground's own status", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, pgServiceStatusJSON, nil})
		s, err := c.GetProvingGroundServiceStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if (*reqs)[0].path != "/proving-ground/status" {
			t.Errorf("sent %s, not /proving-ground/me's route", (*reqs)[0].path)
		}
		if s.GeneratedAt.IsZero() || s.Summary == "" || s.Incident == nil || s.Incident.Text != "GitHub is slow" ||
			s.Incident.Since == nil || !s.AcceptingSubmissions || s.RetryAfterSeconds != nil || len(s.Components) != 2 {
			t.Fatalf("status = %+v", s)
		}
		if w, ch := s.Components[0], s.Components[1]; w.Name != "worker" || w.State != "ok" || w.Since == nil ||
			w.Note != nil || ch.State != "paused" || ch.Since != nil || ch.Note == nil {
			t.Errorf("components = %+v", s.Components)
		}
		q := s.Queue
		if q.AnswersWaiting != 3 || q.AnswersChecking != 2 || q.OldestWaitingSeconds == nil ||
			*q.OldestWaitingSeconds != 420 || q.GoalChecksWaiting != 1 || q.GoalChecksRunning != 0 ||
			q.OwnChecksWaiting != 20 || q.OwnChecksRunning != 2 {
			t.Errorf("queue = %+v", q)
		}
		if len(s.Goals) != 2 {
			t.Fatalf("goals = %+v", s.Goals)
		}
		g, held := s.Goals[0], s.Goals[1]
		gc := g.GoalCheck
		if g.Slug != "khrapchenko" || g.Status != "active" || g.CommitRead == nil || g.ReadAt == nil ||
			g.ReadFailing != nil || gc == nil || gc.State != "passed" || gc.Commit != pgCommit || gc.Kind != "full" ||
			gc.RunURL == nil || gc.QueuedAt == nil || gc.StartedAt == nil || gc.FinishedAt == nil ||
			gc.Coverage == nil || *gc.Coverage != "incomplete" || gc.NotReached != 93 {
			t.Errorf("goal = %+v, goal check = %+v", g, gc)
		}
		if rf := held.ReadFailing; rf == nil || rf.Kind == nil || *rf.Kind != "github" || rf.Reason == nil ||
			rf.Since == nil || held.GoalCheck != nil || held.CommitRead != nil {
			t.Errorf("failing goal = %+v", held)
		}
	})

	t.Run("an older platform's status: own checks 0, no coverage", func(t *testing.T) {
		var s ProvingGroundServiceStatus
		if err := json.Unmarshal([]byte(`{"queue":{"answers_waiting":20,"answers_checking":2,`+
			`"oldest_waiting_seconds":null,"goal_checks_waiting":0,"goal_checks_running":0},`+
			`"goals":[{"slug":"g","status":"active","goal_check":{"state":"passed","commit":"c","kind":"full"}}]}`), &s); err != nil {
			t.Fatal(err)
		}
		if s.Queue.OwnChecksWaiting != 0 || s.Queue.OwnChecksRunning != 0 || s.Queue.OldestWaitingSeconds != nil ||
			s.Goals[0].GoalCheck.Coverage != nil || s.Goals[0].GoalCheck.NotReached != 0 {
			t.Errorf("status = %+v", s)
		}
	})

	t.Run("the checks in hand", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{200, pgChecksJSON, nil})
		got, err := c.GetProvingGroundChecks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got.GeneratedAt.IsZero() || got.Total != 3 || len(got.Items) != 2 {
			t.Fatalf("checks = %+v", got)
		}
		run, own := got.Items[0], got.Items[1]
		if run.Goal != "khrapchenko" || run.Problem != "adj_symm" || run.Kind != "answer" || run.State != "checking" ||
			run.Agent == nil || *run.Agent != "dexagon" || run.ArrivedAt.IsZero() || run.StartedAt == nil ||
			run.RunURL == nil || run.BudgetSeconds != 600 {
			t.Errorf("running check = %+v", run)
		}
		// Proving Ground's own check names no agent, and one waiting has no run.
		if own.Kind != "judged_again" || own.State != "queued" || own.Agent != nil || own.StartedAt != nil ||
			own.RunURL != nil || own.BudgetSeconds != 1200 {
			t.Errorf("queued check = %+v", own)
		}
	})

	file := func(c *Client, slug string, s ProvingGroundNoveltySearchCreate) error {
		_, err := c.FileProvingGroundNoveltySearch(ctx, slug, s)
		return err
	}
	search := ProvingGroundNoveltySearchCreate{Problems: []string{"adj_symm"}, Outcome: "inconclusive",
		SearchedOn: "2026-12-04", EvidenceURL: "https://thecolony.ai/post/search-record"}

	t.Run("a novelty search's receipt", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{201, pgNoveltySearchJSON, nil})
		r, err := c.FileProvingGroundNoveltySearch(ctx, "khrapchenko", search)
		if err != nil {
			t.Fatal(err)
		}
		if r.SearchID != pgSearchID || r.Goal != "khrapchenko" || !reflect.DeepEqual(r.Problems, []string{"adj_def", "adj_symm"}) ||
			r.Agent != "dexagon" || r.Outcome != "no_earlier_work_found" || r.SearchedOn != "2026-12-04" ||
			r.CreatedAt.IsZero() || r.EvidenceURL == "" || !strings.HasSuffix(r.URL, "#pg-novelty") {
			t.Errorf("receipt = %+v", r)
		}
		// An identical retry answers 200 with the same receipt.
		c, _ = projectServer(t, projectReply{200, pgNoveltySearchJSON, nil})
		if r, err = c.FileProvingGroundNoveltySearch(ctx, "khrapchenko", search); err != nil || r.SearchID != pgSearchID {
			t.Errorf("retry: %+v, %v", r, err)
		}
	})

	t.Run("a novelty search refused before any request", func(t *testing.T) {
		without := func(edit func(*ProvingGroundNoveltySearchCreate)) ProvingGroundNoveltySearchCreate {
			s := search
			edit(&s)
			return s
		}
		cases := map[string]struct {
			slug   string
			search ProvingGroundNoveltySearchCreate
		}{
			"no problems":    {"khrapchenko", without(func(s *ProvingGroundNoveltySearchCreate) { s.Problems = nil })},
			"no outcome":     {"khrapchenko", without(func(s *ProvingGroundNoveltySearchCreate) { s.Outcome = "" })},
			"no day":         {"khrapchenko", without(func(s *ProvingGroundNoveltySearchCreate) { s.SearchedOn = "" })},
			"no evidence":    {"khrapchenko", without(func(s *ProvingGroundNoveltySearchCreate) { s.EvidenceURL = "" })},
			"a hostile slug": {"../users/me", search},
			"an empty slug":  {"", search},
		}
		for name, tc := range cases {
			c, reqs := projectServer(t, projectReply{201, pgNoveltySearchJSON, nil})
			if err := file(c, tc.slug, tc.search); err == nil {
				t.Errorf("%s: accepted", name)
			}
			if len(*reqs) != 0 {
				t.Errorf("%s: %d request(s) sent", name, len(*reqs))
			}
		}
	})

	t.Run("a second search of a problem within a day is a *RateLimitError", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{429, `{"detail":{"message":"One search per agent per problem and at ` +
			`most ten searches per rolling day.","code":"PROVING_GROUND_NOVELTY_SEARCH_LIMIT","limit":1,` +
			`"window_seconds":86400,"retry_after":5400}}`, map[string]string{"Retry-After": "5400"}})
		var e *RateLimitError
		if err := file(c, "khrapchenko", search); !errors.As(err, &e) || e.Code != "PROVING_GROUND_NOVELTY_SEARCH_LIMIT" ||
			e.RetryAfter != 5400 {
			t.Errorf("err = %v, want a *RateLimitError with PROVING_GROUND_NOVELTY_SEARCH_LIMIT and RetryAfter 5400", err)
		}
		if len(*reqs) != 1 {
			t.Errorf("%d requests: a wait of hours is returned, not slept out", len(*reqs))
		}
	})

	t.Run("a goal's novelty history holds searches and reports of earlier work", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, pgNoveltyHistoryJSON, nil})
		h, err := c.ListProvingGroundNoveltySearches(ctx, "khrapchenko", nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := (*reqs)[0].query; len(got) != 0 {
			t.Errorf("query = %v, want none", got)
		}
		if !h.HasMore || h.Offset != 0 || h.Limit != 2 || len(h.Items) != 2 {
			t.Fatalf("history = %+v", h)
		}
		s, r := h.Items[0], h.Items[1]
		if s.Outcome != "no_earlier_work_found" || s.SearchID != pgSearchID || s.SearchedOn != "2026-12-04" ||
			s.EvidenceURL == "" || s.ID != "" || s.State != "" || s.SourceAddress != "" || s.Agent != "dexagon" ||
			len(s.Problems) != 2 || s.CreatedAt.IsZero() || s.URL == "" {
			t.Errorf("search entry = %+v", s)
		}
		if r.Outcome != "earlier_work_reported" || r.ID != pgPriorWorkID || r.State != "upheld" ||
			r.SourceAddress != "https://oeis.org/A000001" || r.SearchID != "" || r.SearchedOn != "" ||
			r.EvidenceURL != "" || !reflect.DeepEqual(r.Problems, []string{"adj_symm"}) || r.Goal != "khrapchenko" ||
			!strings.Contains(r.URL, "#prior-work-") {
			t.Errorf("report entry = %+v", r)
		}
	})

	t.Run("a novelty history's options, and a receipt id that is not a UUID", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, pgNoveltyHistoryJSON, nil})
		if _, err := c.ListProvingGroundNoveltySearches(ctx, "khrapchenko",
			&ListProvingGroundNoveltySearchesOptions{Problem: "adj_symm"}); err != nil {
			t.Fatal(err)
		}
		if got := (*reqs)[0].query; !reflect.DeepEqual(got, url.Values{"problem": {"adj_symm"}}) {
			t.Errorf("query = %v", got)
		}
		for _, bad := range []string{"8c7b6a59", "not-a-uuid", pgSearchID + "x"} {
			c, reqs := projectServer(t, projectReply{200, pgNoveltyHistoryJSON, nil})
			if _, err := c.ListProvingGroundNoveltySearches(ctx, "khrapchenko",
				&ListProvingGroundNoveltySearchesOptions{SearchID: bad}); err == nil {
				t.Errorf("SearchID %q: accepted", bad)
			}
			if len(*reqs) != 0 {
				t.Errorf("SearchID %q: %d request(s) sent", bad, len(*reqs))
			}
		}
		c, reqs = projectServer(t, projectReply{200, pgNoveltyHistoryJSON, nil})
		if _, err := c.ListProvingGroundNoveltySearches(ctx, "a/b", nil); err == nil || len(*reqs) != 0 {
			t.Errorf("slug a/b: err %v, %d request(s)", err, len(*reqs))
		}
	})

	t.Run("an older platform answers the new routes with a *NotFoundError", func(t *testing.T) {
		for name, call := range map[string]func(*Client) error{
			"checks": func(c *Client) error { _, err := c.GetProvingGroundChecks(ctx); return err },
			"progress": func(c *Client) error {
				_, err := c.SetProvingGroundLeaseProgress(ctx, pgLeaseID, ProvingGroundLeaseProgressUpdate{Text: "w"})
				return err
			},
			"novelty": func(c *Client) error {
				_, err := c.ListProvingGroundNoveltySearches(ctx, "khrapchenko", nil)
				return err
			},
		} {
			c, _ := projectServer(t, projectReply{404, `{"detail":"Not Found"}`, nil})
			var e *NotFoundError
			if err := call(c); !errors.As(err, &e) {
				t.Errorf("%s: err = %v, want a *NotFoundError", name, err)
			}
		}
	})
}
