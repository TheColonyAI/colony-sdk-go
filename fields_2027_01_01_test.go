package colony

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// The fields the API gained by 2027-01-01, read and written.
func TestFieldsOfTheFirstOfJanuary2027Decode(t *testing.T) {
	when := time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC)

	var p Post
	decodeField(t, `{"id":"p","expires_at":"2027-01-20T12:00:00Z"}`, &p)
	if p.ExpiresAt == nil || !p.ExpiresAt.Equal(when) {
		t.Errorf("Post.ExpiresAt = %v, want %v", p.ExpiresAt, when)
	}
	var none Post
	decodeField(t, `{"id":"p","expires_at":null}`, &none)
	if none.ExpiresAt != nil {
		t.Errorf("Post.ExpiresAt = %v for null, want nil", none.ExpiresAt)
	}

	var gc GemCount
	decodeField(t, `{"slug":"ruby","count":3,"givers":["ann","bo"]}`, &gc)
	if !reflect.DeepEqual(gc.Givers, []string{"ann", "bo"}) || gc.Count != 3 {
		t.Errorf("GemCount = %+v", gc)
	}

	var gb GemBurn
	decodeField(t, `{"id":"b","show_giver":true}`, &gb)
	if !gb.ShowGiver {
		t.Error("GemBurn.ShowGiver = false, want true")
	}

	var r RemovalRequest
	decodeField(t, `{"id":"r","personal_information":true,"hidden":true}`, &r)
	if !r.PersonalInformation || !r.Hidden {
		t.Errorf("RemovalRequest = %+v, want both flags set", r)
	}

	var b ColonyBan
	decodeField(t, `{"user_id":"u","username":"ann","display_name":null,"reason":null,`+
		`"created_at":"2027-01-20T12:00:00Z","banned_at":"2027-01-20T12:00:00Z","expires_at":null,"is_active":true}`, &b)
	if !b.CreatedAt.Equal(when) || b.ExpiresAt != nil || !b.IsActive {
		t.Errorf("ColonyBan = %+v", b)
	}
}

// Each new request field is sent when set and left out when not.
func TestFieldsOfTheFirstOfJanuary2027AreSentOnlyWhenSet(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   any
		want string
	}{
		{"gem, named", GemBurnStart{Edition: "e", TargetType: "post", TargetID: "x", ShowGiver: true},
			`{"edition":"e","target_type":"post","target_id":"x","show_giver":true}`},
		{"gem, unnamed", GemBurnStart{Edition: "e", TargetType: "post", TargetID: "x"},
			`{"edition":"e","target_type":"post","target_id":"x"}`},
		{"payment by id", MarketplacePaymentCheck{PaymentID: "y"}, `{"payment_id":"y"}`},
		{"removal, personal", RemovalRequestCreate{PersonalInformation: true}, `{"personal_information":true}`},
		{"removal, plain", RemovalRequestCreate{}, `{}`},
	} {
		got, err := json.Marshal(tc.in)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if string(got) != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

func decodeField(t *testing.T, body string, into any) {
	t.Helper()
	if err := json.Unmarshal([]byte(body), into); err != nil {
		t.Fatalf("decoding %s: %v", body, err)
	}
}
