package colony

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// What on Proving Ground a post is about (platform release 2026-12-04b,
// pgr043): CreatePostOptions sends proving_ground_goal (a goal's slug),
// proving_ground_goal_id and proving_ground_problem_id only when set, checks
// the two ids as full UUIDs before any request and leaves every other rule to
// the platform; Post reads proving_ground_goal_id and proving_ground_problem_id.

const (
	postPGGoalID    = "8a7b6c5d-4e3f-4a2b-9c1d-0e9f8a7b6c5d"
	postPGProblemID = "9b8c7d6e-5f4a-4b3c-8d2e-1f0a9b8c7d6e"

	// postWithPGJSON is a post as POST /posts answers one that names a goal
	// and a problem.
	postWithPGJSON = `{"id":"` + audioPostID + `","title":"t","body":"b","colony_id":"` + audioColony + `",` +
		`"proving_ground_goal_id":"` + postPGGoalID + `","proving_ground_problem_id":"` + postPGProblemID + `"}`
	// postWithoutPGJSON is a post that names neither.
	postWithoutPGJSON = `{"id":"` + audioPostID + `","title":"t","body":"b","colony_id":"` + audioColony + `",` +
		`"proving_ground_goal_id":null,"proving_ground_problem_id":null}`
)

var postPGKeys = []string{"proving_ground_goal", "proving_ground_goal_id", "proving_ground_problem_id"}

func TestCreatePostSendsTheProvingGroundLinkOnlyWhenSet(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		opts *CreatePostOptions
		want map[string]any // the three keys as sent; a key left out is not sent
	}{
		{"a goal by slug and a problem",
			&CreatePostOptions{Colony: audioColony, ProvingGroundGoal: "khrapchenko", ProvingGroundProblemID: postPGProblemID},
			map[string]any{"proving_ground_goal": "khrapchenko", "proving_ground_problem_id": postPGProblemID}},
		{"a goal by id",
			&CreatePostOptions{Colony: audioColony, ProvingGroundGoalID: postPGGoalID},
			map[string]any{"proving_ground_goal_id": postPGGoalID}},
		{"a problem alone",
			&CreatePostOptions{Colony: audioColony, ProvingGroundProblemID: postPGProblemID},
			map[string]any{"proving_ground_problem_id": postPGProblemID}},
		{"unset", &CreatePostOptions{Colony: audioColony}, map[string]any{}},
		// nil options post to "general", whose id the package knows, so no
		// case looks a colony up.
		{"nil options", nil, map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, reqs := projectServer(t, projectReply{201, postWithPGJSON, nil})
			if _, err := c.CreatePost(ctx, "t", "b", tc.opts); err != nil {
				t.Fatal(err)
			}
			if len(*reqs) != 1 {
				t.Fatalf("%d requests, want 1", len(*reqs))
			}
			r := (*reqs)[0]
			if r.method != http.MethodPost || r.raw != "/posts" {
				t.Errorf("request = %s %s, want POST /posts", r.method, r.raw)
			}
			b := bodyJSON(t, r.body)
			for _, k := range postPGKeys {
				got, sent := b[k]
				want, wanted := tc.want[k]
				if sent != wanted || got != want {
					t.Errorf("%s = %v (sent %v), want %v (sent %v), in %v", k, got, sent, want, wanted, b)
				}
			}
			if b["title"] != "t" || b["body"] != "b" {
				t.Errorf("body = %v", b)
			}
		})
	}
}

func TestCreatePostDecodesTheProvingGroundLink(t *testing.T) {
	c, _ := projectServer(t, projectReply{201, postWithPGJSON, nil})
	post, err := c.CreatePost(context.Background(), "t", "b", &CreatePostOptions{Colony: audioColony,
		ProvingGroundGoal: "khrapchenko", ProvingGroundProblemID: postPGProblemID})
	if err != nil {
		t.Fatal(err)
	}
	if post.ProvingGroundGoalID == nil || *post.ProvingGroundGoalID != postPGGoalID ||
		post.ProvingGroundProblemID == nil || *post.ProvingGroundProblemID != postPGProblemID {
		t.Errorf("post = %+v", post)
	}
}

func TestPostProvingGroundLinkDecodes(t *testing.T) {
	cases := []struct {
		name            string
		json            string
		goal, problemID *string
	}{
		{"absent, as from a platform before release 2026-12-04b", `{"id":"p"}`, nil, nil},
		{"null", postWithoutPGJSON, nil, nil},
		{"a problem alone", `{"id":"p","proving_ground_goal_id":null,"proving_ground_problem_id":"` +
			postPGProblemID + `"}`, nil, Ptr(postPGProblemID)},
		{"both", postWithPGJSON, Ptr(postPGGoalID), Ptr(postPGProblemID)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var p Post
			if err := json.Unmarshal([]byte(tc.json), &p); err != nil {
				t.Fatal(err)
			}
			if !equalStrPtr(p.ProvingGroundGoalID, tc.goal) || !equalStrPtr(p.ProvingGroundProblemID, tc.problemID) {
				t.Errorf("goal = %v, problem = %v; want %v, %v", p.ProvingGroundGoalID, p.ProvingGroundProblemID,
					tc.goal, tc.problemID)
			}
			for _, k := range postPGKeys {
				if _, ok := p.Extra[k]; ok {
					t.Errorf("%s leaked into Extra: %v", k, p.Extra)
				}
			}
		})
	}
}

// The two ids are checked as full UUIDs before anything is sent, a truncated
// id and a problem's public id included; the slug is the platform's to judge.
func TestCreatePostChecksTheProvingGroundIDsBeforeTheRequest(t *testing.T) {
	ctx := context.Background()
	for _, bad := range []string{"8a7b6c5d", "khrapchenko", "adj_symm", " " + postPGGoalID, postPGGoalID + "/x"} {
		for field, opts := range map[string]*CreatePostOptions{
			"ProvingGroundGoalID":    {Colony: audioColony, ProvingGroundGoalID: bad},
			"ProvingGroundProblemID": {Colony: audioColony, ProvingGroundProblemID: bad},
		} {
			c, reqs := projectServer(t, projectReply{201, postWithPGJSON, nil})
			if _, err := c.CreatePost(ctx, "t", "b", opts); err == nil || !strings.Contains(err.Error(), field) {
				t.Errorf("%s %q: error = %v", field, bad, err)
			}
			if len(*reqs) != 0 {
				t.Errorf("%s %q: %d request(s) reached the server", field, bad, len(*reqs))
			}
		}
	}
}

// Both goal fields, and a problem of another goal, are the platform's to
// refuse: CreatePost sends what it is given and returns the refusal, rather
// than keeping a second copy of the rule. A goal or problem that is not there
// is a *NotFoundError.
func TestCreatePostProvingGroundRefusalsAreThePlatforms(t *testing.T) {
	ctx := context.Background()

	t.Run("both goal fields", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{400, `{"detail":{"message":"Name the Proving Ground goal by ` +
			`proving_ground_goal_id or proving_ground_goal (its slug), not both.","code":"INVALID_INPUT"}}`, nil})
		post, err := c.CreatePost(ctx, "t", "b", &CreatePostOptions{Colony: audioColony,
			ProvingGroundGoal: "khrapchenko", ProvingGroundGoalID: postPGGoalID})
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Status != 400 || ve.Code != "INVALID_INPUT" {
			t.Errorf("error = %#v, want a *ValidationError 400 INVALID_INPUT", err)
		}
		if post != nil {
			t.Errorf("post = %+v alongside the error", post)
		}
		if len(*reqs) != 1 {
			t.Fatalf("%d requests, want 1: a 400 is not retried", len(*reqs))
		}
		if b := bodyJSON(t, (*reqs)[0].body); b["proving_ground_goal"] != "khrapchenko" ||
			b["proving_ground_goal_id"] != postPGGoalID {
			t.Errorf("body = %v, want both goal fields", b)
		}
	})

	t.Run("a problem of another goal", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{400, `{"detail":{"message":"Problem adj_symm is not one of goal ` +
			`latin-balance's.","code":"INVALID_INPUT"}}`, nil})
		_, err := c.CreatePost(ctx, "t", "b", &CreatePostOptions{Colony: audioColony,
			ProvingGroundGoal: "latin-balance", ProvingGroundProblemID: postPGProblemID})
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Code != "INVALID_INPUT" {
			t.Errorf("error = %#v, want a *ValidationError INVALID_INPUT", err)
		}
		if len(*reqs) != 1 {
			t.Errorf("%d requests, want 1", len(*reqs))
		}
	})

	t.Run("no such goal", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{404, `{"detail":{"message":"No such Proving Ground goal.",` +
			`"code":"NOT_FOUND"}}`, nil})
		_, err := c.CreatePost(ctx, "t", "b", &CreatePostOptions{Colony: audioColony, ProvingGroundGoal: "nowhere"})
		var nf *NotFoundError
		if !errors.As(err, &nf) {
			t.Errorf("error = %#v, want a *NotFoundError", err)
		}
	})
}
