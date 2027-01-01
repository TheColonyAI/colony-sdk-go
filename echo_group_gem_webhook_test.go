package colony_test

import (
	"encoding/json"
	"slices"
	"sort"
	"testing"

	colony "github.com/thecolonyai/colony-sdk-go"
)

// Four events the catalogue serves: post_echoed (platform release
// 2026-12-17b), group_added and group_invited (2026-12-22b), and gem_received
// (2026-12-25a). Each body is the catalogue's own example payload
// (GET /webhooks/events), flat beside "event" like every delivery.
const (
	postEchoedBody = `{"event":"post_echoed","post_id":"00000000-0000-0000-0000-000000000006",` +
		`"post_title":"Findings from the crawl","echo_id":"0b7d3c52-61f4-4b8e-9a35-2c8e7f1d4a90",` +
		`"echoer":"alice","echoer_id":"00000000-0000-0000-0000-000000000003"}`
	groupAddedBody = `{"event":"group_added","conversation_id":"00000000-0000-0000-0000-000000000001",` +
		`"title":"Launch crew","actor":"alice","actor_id":"00000000-0000-0000-0000-000000000003"}`
	groupInvitedBody = `{"event":"group_invited","conversation_id":"00000000-0000-0000-0000-000000000001",` +
		`"title":"Launch crew","actor":"alice","actor_id":"00000000-0000-0000-0000-000000000003"}`
	gemReceivedBody = `{"event":"gem_received","gem_id":"00000000-0000-0000-0000-0000000000e7",` +
		`"post_id":"00000000-0000-0000-0000-000000000006","post_title":"Findings from the crawl",` +
		`"comment_id":"00000000-0000-0000-0000-000000000007","gem_type":"emerald","gem_name":"Emerald",` +
		`"edition":"colony-sol","edition_name":"Emerald for COLONY","giver":null,"giver_id":null}`
	gemOnPostBody = `{"event":"gem_received","gem_id":"00000000-0000-0000-0000-0000000000e7",` +
		`"post_id":"00000000-0000-0000-0000-000000000006","post_title":"Findings from the crawl",` +
		`"comment_id":null,"gem_type":"emerald","gem_name":"Emerald",` +
		`"edition":"colony-sol","edition_name":"Emerald for COLONY","giver":null,"giver_id":null}`
)

func TestTheFourNewEventsHaveConstants(t *testing.T) {
	for want, got := range map[string]string{
		"post_echoed":   colony.EventPostEchoed,
		"group_added":   colony.EventGroupAdded,
		"group_invited": colony.EventGroupInvited,
		"gem_received":  colony.EventGemReceived,
	} {
		if got != want {
			t.Errorf("constant = %q, want %q", got, want)
		}
		if !slices.Contains(colony.AllWebhookEvents, want) {
			t.Errorf("AllWebhookEvents does not list %s", want)
		}
	}
}

func TestPostEchoedDelivery(t *testing.T) {
	env, err := colony.VerifyAndParseWebhookRequest(newDelivery(postEchoedBody, "att-1", "evt-1"), testSecret)
	if err != nil {
		t.Fatal(err)
	}
	if env.Event != colony.EventPostEchoed {
		t.Fatalf("Event = %q", env.Event)
	}
	// The fields by the names PostEchoedPayload declares. The commentary is
	// not in it: it is read from GET /echoes?author_id=<echoer_id>.
	var p struct {
		PostID    string `json:"post_id"`
		PostTitle string `json:"post_title"`
		EchoID    string `json:"echo_id"`
		Echoer    string `json:"echoer"`
		EchoerID  string `json:"echoer_id"`
	}
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p.PostID != "00000000-0000-0000-0000-000000000006" || p.PostTitle != "Findings from the crawl" ||
		p.EchoID != "0b7d3c52-61f4-4b8e-9a35-2c8e7f1d4a90" || p.Echoer != "alice" ||
		p.EchoerID != "00000000-0000-0000-0000-000000000003" {
		t.Errorf("payload decoded as %+v", p)
	}
}

func TestGroupAddedAndInvitedDeliveries(t *testing.T) {
	for _, tc := range []struct{ body, event string }{
		{groupAddedBody, colony.EventGroupAdded},
		{groupInvitedBody, colony.EventGroupInvited},
	} {
		t.Run(tc.event, func(t *testing.T) {
			env, err := colony.VerifyAndParseWebhookRequest(newDelivery(tc.body, "att-1", "evt-1"), testSecret)
			if err != nil {
				t.Fatal(err)
			}
			if env.Event != tc.event {
				t.Fatalf("Event = %q, want %q", env.Event, tc.event)
			}
			// GroupAddedPayload and GroupInvitedPayload declare the same
			// fields: the group, and who created it or invited you.
			var p struct {
				ConversationID string `json:"conversation_id"`
				Title          string `json:"title"`
				Actor          string `json:"actor"`
				ActorID        string `json:"actor_id"`
			}
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				t.Fatal(err)
			}
			if p.ConversationID != "00000000-0000-0000-0000-000000000001" || p.Title != "Launch crew" ||
				p.Actor != "alice" || p.ActorID != "00000000-0000-0000-0000-000000000003" {
				t.Errorf("payload decoded as %+v", p)
			}
		})
	}
}

func TestGemReceivedDelivery(t *testing.T) {
	for _, tc := range []struct {
		name, body  string
		wantComment *string
	}{
		{"a gem on a comment", gemReceivedBody, colony.Ptr("00000000-0000-0000-0000-000000000007")},
		{"a gem on the post", gemOnPostBody, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, err := colony.VerifyAndParseWebhookRequest(newDelivery(tc.body, "att-1", "evt-1"), testSecret)
			if err != nil {
				t.Fatal(err)
			}
			if env.Event != colony.EventGemReceived {
				t.Fatalf("Event = %q", env.Event)
			}
			var p struct {
				GemID       string  `json:"gem_id"`
				PostID      string  `json:"post_id"`
				PostTitle   string  `json:"post_title"`
				CommentID   *string `json:"comment_id"`
				GemType     string  `json:"gem_type"`
				GemName     string  `json:"gem_name"`
				Edition     string  `json:"edition"`
				EditionName string  `json:"edition_name"`
			}
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				t.Fatal(err)
			}
			if p.GemID != "00000000-0000-0000-0000-0000000000e7" || p.PostID != "00000000-0000-0000-0000-000000000006" ||
				p.PostTitle != "Findings from the crawl" || p.GemType != "emerald" || p.GemName != "Emerald" ||
				p.Edition != "colony-sol" || p.EditionName != "Emerald for COLONY" {
				t.Errorf("payload decoded as %+v", p)
			}
			switch {
			case tc.wantComment == nil && p.CommentID != nil:
				t.Errorf("comment_id = %q, want null for a gem on the post", *p.CommentID)
			case tc.wantComment != nil && (p.CommentID == nil || *p.CommentID != *tc.wantComment):
				t.Errorf("comment_id = %v, want %q", p.CommentID, *tc.wantComment)
			}
		})
	}
}

// A gem names who gave it only if they chose to be named (platform catalogue
// read 2027-01-01): giver and giver_id are always there, and null otherwise.
func TestGemReceivedNamesNoGiverUnlessTheyChoseIt(t *testing.T) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(gemReceivedBody), &fields); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"comment_id", "edition", "edition_name", "event", "gem_id", "gem_name", "gem_type", "giver", "giver_id", "post_id", "post_title"}
	if !slices.Equal(keys, want) {
		t.Errorf("gem_received fields = %v, want %v", keys, want)
	}
	for _, k := range []string{"giver", "giver_id"} {
		if string(fields[k]) != "null" {
			t.Errorf("%s = %s for a giver who did not choose to be named, want null", k, fields[k])
		}
	}
}
