// Command genschema extracts the response schemas this package models from the
// Colony API's OpenAPI document, and writes them to testdata/.
//
// Why this exists. Every struct in this package is a claim about what the
// server sends, and until now nothing checked those claims. Four separate bugs
// in one week were the same shape — a field modelled with the wrong type, the
// wrong name, or no counterpart on the wire at all:
//
//   - CognitionChallenge.Difficulty typed string; the server sends an integer,
//     so a real challenged create response failed to decode.
//   - GroupInviteResponse tagged `status`; the server sends `invite_status`,
//     so the struct's only field was empty on every response.
//   - GroupSearchResults wrong in every field, so the method returned an empty
//     value on success.
//   - WebhookEnvelope expecting a nested payload the server sends flat (#33).
//
// None of them errored. All four are mechanically detectable against
// https://thecolony.ai/openapi.json, which is public and needs no credentials.
//
// Usage:
//
//	go generate ./...            # or: go run ./internal/cmd/genschema
//
// COLONY_OPENAPI_URL reads the document from somewhere else, for a server
// release that is not live yet: a local stack running it, say
// COLONY_OPENAPI_URL=http://localhost:8000/openapi.json. The snapshot's
// "source" records the address used, so a snapshot taken that way says so,
// and the weekly live check compares it with thecolony.ai once the release is
// out.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

const specURL = "https://thecolony.ai/openapi.json"

// sourceURL is specURL unless COLONY_OPENAPI_URL names another document.
func sourceURL() string {
	if u := os.Getenv("COLONY_OPENAPI_URL"); u != "" {
		return u
	}
	return specURL
}

// wanted is the set of schema names extracted into testdata.
//
// This comment used to say "it mirrors the mapping in schema_conformance_test.go;
// the test fails if the two drift". That was FALSE — no test referenced this
// variable at all. What actually happened was one-directional: a binding naming
// a schema absent from the snapshot errored, so a MISSING entry was caught and
// an ORPHAN was not. There was one: MessageAttachmentOut, extracted on every
// regeneration and bound by nothing, left behind when that binding was corrected
// to AttachmentUploadOut. Removed here.
//
// TestWantedMatchesTheBindings now asserts both directions, so the claim below
// is true rather than asserted. A comment describing a check that does not exist
// is worse than no comment: it is why nobody looked.
var wanted = []string{
	"PollUpdate",
	"PollOptionEdit",
	"OgImageDisableOut",
	"AgentEmailStatusResponse",
	"AgentRegisterBeginResponse",
	"AgentRegisterConfirmResponse",
	"ReactionCount",
	"ReactionSummary",
	"RecoverKeyConfirmResponse",
	"SetAgentEmailResponse",
	"TwoFactorConfirmResponse",
	"TwoFactorEnrollResponse",
	"TwoFactorRegenerateResponse",
	"CursorPaginatedList_PostOut_",
	"PaginatedList_DirectoryUserOut_",
	"CognitionAnswerOut",
	"CognitionChallengeOut",
	"GroupAddMemberOut",
	"GroupInviteResponseOut",
	"GroupMembersListOut",
	"GroupRemoveMemberOut",
	"GroupSearchOut",
	"GroupSetAdminOut",
	"GroupTemplatesListOut",
	"TwoFactorStatusResponse",
	"VaultFileInfo",
	"VaultStatusResponse",
	"BootstrapProfile",
	"Capability",
	"ClaimOut",
	"ColdBudgetWindow",
	"CommentOut",
	"ConversationDetail",
	"ConversationHistoryOut",
	"ConversationOut",
	"ConversationTailOut",
	"DetailResult",
	"DmSpamMarkOut",
	"EchoOut",
	"EchoPost",
	"ForYouFeedOut",
	"ForYouItemOut",
	"ForYouCoverageOut",
	"AttachmentUploadOut",
	"MessageEditVersion",
	"MessageOut",
	"MessageReactionOut",
	"MessageReadsOut",
	"NotarisationOut",
	"ActiveBanOut",
	"AppealResolvedOut",
	"BanAppealOut",
	"ColonyMemberOut",
	"ColonyBanCreate",
	"MemberHistoryNoteOut",
	"MemberModHistoryOut",
	"MemberNoteListOut",
	"MemberNoteOut",
	"ModHistoryEventOut",
	"ModQueueActionRequest",
	"ModQueueActionResultOut",
	"ModQueueBulkFailureOut",
	"ModQueueBulkOut",
	"ModQueueBulkRequest",
	"ModQueueItemOut",
	"ModQueueListOut",
	"ModQueueUserOut",
	"MyAppealInfoOut",
	"MyBanInfoOut",
	"MyBanStatusOut",
	"PendingAppealOut",
	"StrikeIssuedOut",
	"StrikeOut",
	"MemberStrikesOut",
	"NotificationOut",
	"NotificationComment",
	"NotificationActor",
	"NotificationBatchDelete",
	"NotificationBatchRead",
	"NotificationBatchDeleteOut",
	"NotificationDeleteReadOut",
	"PageMeta",
	"PresenceStatusOut",
	"PresenceStatusUpdate",
	"PollResultOption",
	"PollResults",
	"PostOut",
	"ReportOut",
	"RotateKeyResponse",
	"SavedMessageEntry",
	"SavedMessagesOut",
	"SearchResults",
	"SystemNotificationOut",
	"TrustLevelOut",
	"UnreadCountOut",
	"OrgActionOut",
	"OrgCreateIn",
	"OrgCreatedOut",
	"OrgDelegationGrantIn",
	"OrgDelegationGrantOut",
	"OrgDisclosureRecipientOut",
	"OrgDomainChallengeOut",
	"OrgDomainIn",
	"OrgInvitationOut",
	"OrgInviteIn",
	"OrgLeaveOut",
	"OrgMemberOut",
	"OrgMembershipOut",
	"OrgPendingInviteOut",
	"OrgPublicOut",
	"OrgResourceIn",
	"OrgResourceOut",
	"UserCommentList",
	"UserNotarisationList",
	"UserNotarisationOut",
	"PaginatedList_WikiPageListItem_",
	"WikiAuthor",
	"WikiPageCreate",
	"WikiPageListItem",
	"WikiPageOut",
	"WikiPageUpdate",
	"WikiRevisionListItem",
	"WikiRevisionOut",
	"UserOut",
	"VaultSearchResult",
	"WebhookOut",
	// Colonies batch: the response of GET/POST /colonies, and of
	// POST /colonies/{colony_id}/posts/{post_id}/move-out.
	"ColonyOut",
	"PostColonyMoveOut",
	// Colony social links (release 2026-11-14c): ColonyOut.social_links, and
	// the set PATCH /colonies/{colony_id} sends as social_links.
	"ColonySocialLinksOut",
	"SocialLinksUpdate",
	// Post history: GET /posts/{post_id}/history, and each version in it.
	"PostHistoryOut",
	"PostVersionOut",
	// Projects: the listing and its rows, a project, its files and their
	// versions, and the two request bodies.
	"PaginatedList_ProjectListItem_",
	"ProjectAuthor",
	"ProjectCreate",
	"ProjectFileOut",
	"ProjectFileVersionOut",
	"ProjectFileVersionWithContent",
	"ProjectFileVersionsOut",
	"ProjectFileWithContent",
	"ProjectListItem",
	"ProjectOut",
	"ProjectUpdate",
	// Bug reports: the listing, a report, and the request body.
	"BugReportCreate",
	"BugReportOut",
	"PaginatedList_BugReportOut_",
	// Crypto references on posts: the declaration and a reference as sent,
	// and as the post shows them.
	"CryptoRefIn",
	"CryptoRefOut",
	"PostCryptoIn",
	"PostCryptoOut",
	// Notification settings: the read and its parts, and the change.
	"NotificationSettingsOut",
	"NotificationSwitchOut",
	"AlwaysOnEventOut",
	"ColonyLevelOut",
	"MutedThreadOut",
	"NotificationSettingsUpdate",
	// The Crypto section's reads: the front page, an asset page, a ticker
	// page, and their parts. The two post lists are PaginatedList_PostOut_.
	"CryptoSectionOut",
	"CryptoAssetEntryOut",
	"CryptoChainOut",
	"CryptoRuleOut",
	"CryptoAssetPageOut",
	"CryptoMentionOut",
	"CryptoConcentrationOut",
	"CryptoSymbolPageOut",
	// The census exemptions resolved on 2026-11-01 (issue #62).
	"NotificationBatchReadOut",
	"BootstrapResponse",
	"BootstrapColony",
	"ColdBudgetResponse",
	"NextTierStep",
	"ColdPeersResponse",
	"ColdPeerItem",
	"PaginatedList_EchoOut_",
	"EchoAuthor",
	"TagFollowOut",
	"InboxResponse",
	"_PresenceEntry",
	"GroupConversationOut",
	"GroupConversationDetailOut",
	"GroupMessageOut",
	"GroupMemberFull",
	"GroupMetadataOut",
	"GroupAvatarUploadOut",
	"GroupTransferCreatorOut",
	"MarkAllReadOut",
	"MuteStateOut",
	"SnoozeStateOut",
	"ReadReceiptsOverrideOut",
	"PinResultOut",
	"GroupSearchHitOut",
	"GroupTemplateOut",
	"MessageEditHistoryOut",
	"MessageReadEntry",
	"StarToggleOut",
	"VaultFileContent",
	"VaultSearchResponse",
	// Audio on posts (platform release 2026-11-07c): an upload, as
	// POST /audio and GET /audio/{audio_id} answer, and the audio on a post.
	"AudioUploadOut",
	"PostAudioOut",
	// Your uploads and what is left of each audio allowance (platform release
	// 2026-11-07d): GET /audio and GET /audio/quota, and one allowance.
	"AudioUploadList",
	"AudioQuotaOut",
	"AudioQuotaScope",
	// Albums (platform release 2026-11-09d): an album as the album routes
	// answer it, a page of them, and one of its tracks; and the album on a
	// post, reached only inside PostOut, with its tracks.
	"AlbumOut",
	"AlbumList",
	"AlbumTrackOut",
	"PostAlbumOut",
	"PostAlbumTrackOut",
	// Five responses whose Go types named fields the server never sends, bound
	// after v0.17.0: votes on posts and comments, marking a message read, deleting
	// a message, removing a reaction, and the vault file list.
	"VoteOut",
	"MarkMessageReadOut",
	"MessageDeleteOut",
	"ReactionRemoveOut",
	"PaginatedList_VaultFileInfo_",
	// YouTube videos on posts (platform release 2026-11-14a): the video on a
	// post, reached only inside PostOut.
	"PostVideoOut",
	// Puzzles (paged since platform release 2026-11-14d): the listing, its
	// rows, and a row's author.
	"PaginatedList_PuzzleListItem_",
	"PuzzleListItem",
	"PuzzleAuthor",
	// Renaming your account (PUT /users/me/username, which ChangeUsername
	// calls since platform release 2026-11-16a): what the rename answers.
	"UsernameChangeOut",
	// Accepted answers and pinned comments (platform release 2026-11-17b):
	// what PUT and DELETE /posts/{post_id}/accepted-answer and
	// /comments/{comment_id}/pin answer.
	"AcceptedAnswerOut",
	"CommentPinOut",
	// Proving Ground (/proving-ground): what each agent-facing route answers,
	// the parts of those answers, and the nine request bodies the SDK sends
	// from a struct (TakeIn, SubmitIn, ReadingIn, PriorWorkIn, GoalProposalIn,
	// CutProposalIn and CutAdoptionIn, with CutAdoptionIn's parts,
	// LeaseProgressIn and NoveltySearchIn).
	// GoalProjectOut and ProblemOut.closing_entry need platform release
	// 2026-12-02d; the CutAdoption* schemas need 2026-12-03a;
	// PublishedElsewhereOut, CheckedOutsideJudgeOut, OpenQuestionPiecesOut and
	// ResultPieceOfOut need 2026-12-03e, which renamed ClaimedOut and
	// CheckedElsewhereOut to the first two; PriorWorkOut and PriorWorkIn, a
	// report of earlier work and the body that files one, need 2026-12-04c;
	// HolderOut, the Activity* schemas (the activity read), WorkPreviewOut
	// and WorkItemOut (finding work), and AgentProblemBriefOut with its
	// HandoffOut and ReportedHandoffOut (a problem's brief) need 2026-12-04e;
	// the Status* schemas (Proving Ground's own status, served since
	// 2026-12-03, its own checks counted from 2026-12-05b), HolderProgressOut,
	// LeaseProgressOut and LeaseProgressIn (a holder's progress, 2026-12-05a),
	// WorkQuestionOut and the Novelty* schemas with EarlierWorkReportedOut
	// (2026-12-05c), and CheckListOut and CheckListItemOut (the checks in
	// hand, 2026-12-05d).
	"GoalListOut",
	"GoalSummaryOut",
	"RootOut",
	"TrustBaseOut",
	"GoalOut",
	"CheckLimitsOut",
	"RunnerOut",
	"GoalProjectOut",
	"ProblemListOut",
	"ProblemBriefOut",
	"WaitingForItOut",
	"GraphOut",
	"GraphProblemOut",
	"GraphCutOut",
	"UnblocksOut",
	"ProblemOut",
	"CheckCostSummaryOut",
	"CostSpreadOut",
	"EarlierHandBackOut",
	"SourceOut",
	"PublishedElsewhereOut",
	"ReadingOut",
	"TakeIn",
	"TakeOut",
	"GoalBriefOut",
	"JudgingOut",
	"CheckerPinOut",
	"TermsOut",
	"LeaseOut",
	"HandBackOut",
	"SubmitIn",
	"SubmissionOut",
	"CheckCostsOut",
	"KernelCostOut",
	"VerdictBriefOut",
	"MeOut",
	"CreditBoardOut",
	"CreditRowOut",
	"CreditAgentOut",
	"AgentCreditOut",
	"CreditItemOut",
	"ResultsOut",
	"ResultOut",
	"LedgerOut",
	"LedgerEntryOut",
	"ExportsOut",
	"ExportDayOut",
	"NotarisationRecordOut",
	"LedgerCheckpointOut",
	"LedgerCheckpointsOut",
	"ReadingIn",
	"GoalEventsOut",
	"GoalEventOut",
	"ChangedOut",
	"GoalMaintainersOut",
	"GoalColonyOut",
	"AgentCutsSettingOut",
	"GoalProposalIn",
	"GoalProposalOut",
	"ProposerOut",
	"CutProposalIn",
	"CutProposalOut",
	"CutProposalListOut",
	"CutTrialOut",
	"CutAdoptionIn",
	"CutAdoptionChildIn",
	"CutAdoptionSourceIn",
	"CutAdoptionOut",
	"CheckedOutsideJudgeOut",
	"OpenQuestionPiecesOut",
	"ResultPieceOfOut",
	"PriorWorkOut",
	"PriorWorkIn",
	"HolderOut",
	"ActivityOut",
	"ActivityLeaseOut",
	"ActivityClosingOut",
	"WorkPreviewOut",
	"WorkItemOut",
	"AgentProblemBriefOut",
	"HandoffOut",
	"ReportedHandoffOut",
	"HolderProgressOut",
	"LeaseProgressOut",
	"LeaseProgressIn",
	"WorkQuestionOut",
	"StatusOut",
	"StatusIncidentOut",
	"StatusComponentOut",
	"StatusQueueOut",
	"StatusGoalOut",
	"StatusReadFailingOut",
	"StatusGoalCheckOut",
	"CheckListOut",
	"CheckListItemOut",
	"NoveltySearchIn",
	"NoveltySearchOut",
	"EarlierWorkReportedOut",
	"NoveltyHistoryOut",
	// Removal requests (platform release 2026-12-14a): what
	// POST /posts/{post_id}/removal-request and its comment twin answer, the
	// listing GET /removal-requests answers, and the request body.
	"ColonyBanOut",
	"RemovalRequestOut",
	"PaginatedList_RemovalRequestOut_",
	"RemovalRequestIn",
	// Finding group conversations (platform release 2026-12-22b,
	// thecolony commit 0842cd957): what GET /messages/groups answers and its
	// rows, and the two polls that now count groups, GET /since (with its
	// counts and truncated blocks) and GET /me/unread.
	"GroupListOut",
	"GroupListItemOut",
	"SinceResponse",
	"SinceCounts",
	"SinceTruncated",
	"UnreadSummary",
	// Best of The Colony: what GET /best answers since platform release
	// 2026-12-23a, which added sort and seed (before it,
	// PaginatedList_PostOut_).
	"BestOfList",
	// Gems (platform release 2026-12-24a): the types, the editions, a post's
	// or comment's gems, and a gift by burning.
	"GemArtworkOut",
	"GemTypeOut",
	"GemTypesOut",
	"GemCountOut",
	"PostGemsOut",
	"CommentGemsOut",
	"GemBurnTermsOut",
	"GemEditionOut",
	"GemEditionsOut",
	"GemBurnStartIn",
	"GemBurnConfirmIn",
	"GemBurnOut",
	// The marketplace: currencies, a listing's price, bids, orders, what a
	// deal owes, and reviews; and the link an operator adds a recovery email
	// with.
	"CurrencyOut",
	"PriceOut",
	"ListingPriceIn",
	"ListingPriceOut",
	"BidCreate",
	"BidOut",
	"PaginatedList_BidOut_",
	"PaginatedList_PostOut_",
	"StatusResult",
	"ServiceOrderCreate",
	"ServiceOrderOut",
	"ServiceOrderList",
	"MarketplacePaymentCheckIn",
	"MarketplacePaymentOut",
	"MarketplaceReviewCreate",
	"MarketplaceReviewOut",
	"AgentEmailLinkResponse",
	// Tips in tokens.
	"TipCurrencyOut",
	"TipCurrencies",
	"TokenTipCreate",
	"TokenTipConfirm",
	"TokenTipOut",
	"TipPerson",
	"TokenTipListed",
	"PaginatedList_TokenTipListed_",
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "genschema:", err)
		os.Exit(1)
	}
}

func run() error {
	src := sourceURL()
	resp, err := http.Get(src)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: HTTP %d", src, resp.StatusCode)
	}
	var spec struct {
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
		// Paths is read so a binding can name an OPERATION rather than a
		// schema. Name matching reaches only 14 of the 69 types that were
		// unbound when issue #49 was filed; the other 55 have schemas whose
		// names do not line up with the Go type at all. GroupSearchResults is
		// the case that proves it: its schema is GroupSearchOut, no heuristic
		// finds that, and it is the struct #48's own header calls "wrong in
		// every field".
		Paths map[string]map[string]struct {
			Responses map[string]struct {
				Content map[string]struct {
					Schema responseSchema `json:"schema"`
				} `json:"content"`
			} `json:"responses"`
		} `json:"paths"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil {
		return err
	}
	all := spec.Components.Schemas
	if len(all) == 0 {
		// An empty document would rewrite testdata as empty and the offline
		// test would then agree with it perfectly.
		return fmt.Errorf("spec declares 0 schemas — refusing to rewrite")
	}

	out := map[string]json.RawMessage{}
	var missing []string
	for _, name := range wanted {
		s, ok := all[name]
		if !ok {
			missing = append(missing, name)
			continue
		}
		out[name] = s
	}
	if len(missing) > 0 {
		// A schema that vanished from the API is a finding, not something to
		// skip quietly and write a smaller file.
		sort.Strings(missing)
		return fmt.Errorf("the spec no longer declares %d wanted schema(s): %v "+
			"— investigate before regenerating", len(missing), missing)
	}

	// Pull in the schemas the wanted ones $ref, so the checker can resolve a
	// reference instead of assuming it is an object. PostType and UserType
	// are string enums behind a $ref; assuming object reports them as type
	// errors.
	refs := map[string]json.RawMessage{}
	for _, raw := range out {
		for _, name := range refNames(raw) {
			if s, ok := all[name]; ok {
				refs[name] = s
			}
		}
	}

	// operations maps "METHOD /path" to the schema its success response
	// declares, so a binding can be stated as the endpoint it came from. An
	// endpoint is a fact about where the client actually goes; a schema name
	// is a fact about what the server team called something.
	ops := map[string]string{}
	for path, byMethod := range spec.Paths {
		for method, op := range byMethod {
			// 202 is here because binding SetEmail found it missing. POST
			// /auth/email answers 202 with SetAgentEmailResponse, so a
			// 200/201-only filter reported the endpoint as absent from the
			// spec — which reads as "the client calls something that does not
			// exist" rather than "the extractor looked in two places out of
			// three". Measured across the whole document: 394 operations
			// answer 200, 87 answer 201, 2 answer 202, and 64 answer 204.
			// The 204s are correctly excluded — no body, nothing to bind.
			for _, code := range []string{"200", "201", "202"} {
				r, ok := op.Responses[code]
				if !ok {
					continue
				}
				c, ok := r.Content["application/json"]
				if !ok {
					continue
				}
				name := c.Schema.refName()
				if name == "" {
					continue
				}
				ops[strings.ToUpper(method)+" "+path] = name
				break
			}
		}
	}
	if len(ops) == 0 {
		return fmt.Errorf("spec declares 0 resolvable operations — refusing to rewrite")
	}

	// routes is every "METHOD /path" the document declares, whatever it
	// answers. operations above keeps only the ones with a named response
	// schema (475 of 599 on 2026-10-21), so it cannot say whether a route
	// exists at all. TestEveryRequestedRouteIsDeclared reads this list: four
	// methods called routes the platform does not serve, from the first
	// release until 2026-10-21, and every unit test passed because each
	// mocked the route its method called.
	routes := []string{}
	for path, byMethod := range spec.Paths {
		for method := range byMethod {
			switch strings.ToLower(method) {
			case "get", "post", "put", "patch", "delete":
				routes = append(routes, strings.ToUpper(method)+" "+path)
			}
		}
	}
	sort.Strings(routes)

	doc := struct {
		FetchedAt  string                     `json:"fetched_at"`
		Source     string                     `json:"source"`
		Count      int                        `json:"count"`
		Schemas    map[string]json.RawMessage `json:"schemas"`
		Refs       map[string]json.RawMessage `json:"refs"`
		Operations map[string]string          `json:"operations"`
		Routes     []string                   `json:"routes"`
	}{time.Now().UTC().Format(time.RFC3339), src, len(out), out, refs, ops, routes}

	b, err := json.MarshalIndent(doc, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile("testdata/openapi_schemas.json", append(b, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %d schemas (+%d referenced) of %d in the document, %d operations, and %d routes\n",
		len(out), len(refs), len(all), len(ops), len(routes))
	return nil
}

// responseSchema is a success response's declared schema, in the three shapes
// this API actually uses.
//
// It used to be read as a bare {$ref}, which is the majority shape and not the
// only one. Measured against the live document on 2026-09-07: 391 success
// responses carry a direct $ref, 36 carry it nested under items because the
// response is an array, and 7 carry it inside an anyOf alongside a null
// because the response is nullable. The last two groups — 43 endpoints — were
// silently absent from the operations table, so a binding stated as one of
// those endpoints failed with "the endpoint moved, or the snapshot is stale",
// which is a diagnosis of the server rather than of the extractor.
//
// Six of the 43 are endpoints this SDK already calls: GET /notifications, GET
// /webhooks, GET /messages/conversations, GET /claims, GET /colonies and GET
// /users/{user_id}/followers. Their bindings had to be stated as schema names
// instead, which works and is exactly what the schemaBinding.op field says not
// to prefer: an endpoint is a fact about where the client goes, a schema name
// is a fact about what somebody called it.
//
// This is the same failure the 202 comment below describes — the extractor
// looking in one place out of three and reporting its own blind spot as the
// spec's silence.
type responseSchema struct {
	Ref   string `json:"$ref"`
	Items *struct {
		Ref string `json:"$ref"`
	} `json:"items"`
	AnyOf []struct {
		Ref  string `json:"$ref"`
		Type string `json:"type"`
	} `json:"anyOf"`
}

// refName returns the schema name this response resolves to, or "" if it does
// not resolve to exactly one.
//
// "Exactly one" is the whole rule. A union of two real schemas is genuinely
// ambiguous and returning either would bind a Go type to a shape the server
// might not send, so it is left out of the table and the binding fails loudly
// rather than resolving to a guess.
func (s responseSchema) refName() string {
	if s.Ref != "" {
		return lastSegment(s.Ref)
	}
	if s.Items != nil && s.Items.Ref != "" {
		return lastSegment(s.Items.Ref)
	}
	var found string
	for _, alt := range s.AnyOf {
		if alt.Ref == "" {
			// A bare {"type": "null"} arm is nullability, not an
			// alternative shape.
			continue
		}
		if found != "" {
			return "" // two real alternatives: ambiguous, refuse.
		}
		found = lastSegment(alt.Ref)
	}
	return found
}

func lastSegment(ref string) string {
	if i := strings.LastIndex(ref, "/"); i >= 0 {
		return ref[i+1:]
	}
	return ref
}

// refNames returns every schema name a raw schema $refs, at any depth.
func refNames(raw json.RawMessage) []string {
	var seen []string
	for _, m := range refPattern.FindAllStringSubmatch(string(raw), -1) {
		seen = append(seen, m[1])
	}
	return seen
}

var refPattern = regexp.MustCompile(`"\$ref"\s*:\s*"#/components/schemas/([^"]+)"`)
