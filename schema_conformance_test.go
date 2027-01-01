package colony

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

//go:generate go run ./internal/cmd/genschema

// Structs in this package are claims about what the server sends. This checks
// them against the server's own OpenAPI document.
//
// Four bugs in one week were the same shape and none of them errored: a field
// with the wrong type (cognition difficulty), the wrong name (invite_status),
// no counterpart at all (MyRole/MyInviteStatus/TotalOthers), or a whole struct
// wrong in every field (GroupSearchResults). Each was caught by a human
// reading the platform source. This is that reading, mechanised.
//
// Two tiers, same division as the webhook catalogue:
//
//   - this file is OFFLINE and gates every PR, against a committed snapshot;
//   - schema_conformance_live_test.go (-tags live) checks the SNAPSHOT against
//     the running API, which the offline test structurally cannot.

// schemaBinding ties one Go type to the schema it claims to mirror.
//
// The mapping is explicit on purpose. Matching by name would silently skip
// every type whose name does not happen to line up, and a checker that skips
// what it cannot match reports success for work it did not do.
type schemaBinding struct {
	// schema names the server schema directly. Leave it empty and set op
	// instead when the schema's NAME does not line up with the Go type.
	schema string
	// op names the endpoint this type comes off, as "METHOD /path", and the
	// schema is resolved from the snapshot's operations table.
	//
	// This exists because name matching reached only 14 of the 69 types that
	// were unbound when #49 was filed. The other 55 have schemas whose names
	// no heuristic finds: GroupSearchResults is served by GroupSearchOut,
	// GroupMemberList by GroupMembersListOut, CognitionResult by
	// CognitionAnswerOut. An endpoint is a fact about where this client
	// actually goes; a schema name is a fact about what the server team
	// called something, and only the first is ours to be sure of.
	op     string
	goType any
	// optional names schema properties this package deliberately does not
	// model. Each entry is a decision on record rather than an omission.
	optional []string
	// elsewhere names Go fields that a DIFFERENT schema populates. A struct
	// shared across endpoints has fields no single schema fills, and calling
	// those phantoms would be wrong — but leaving them unnamed would mean a
	// genuine phantom hides among them. Each entry says "another endpoint
	// fills this", and the notes field should say which.
	elsewhere []string
	// gone names Go fields the server no longer sends, renamed or removed by
	// the platform, that an OPEN pull request renames or drops here. Each is a
	// phantom, and a phantom is a defect; this puts the defect on record
	// rather than hiding it, so the snapshot can catch up with the server
	// without taking another pull request's renames into the change that
	// regenerates it. An entry is logged on every run, is counted neither as
	// a defect nor as an unmodelled field, and is checked both ways: it fails
	// once the Go type no longer declares the field (the fix has landed;
	// remove the entry) and if the schema declares it again. notes must name
	// the pull request, as #<number>.
	gone []string
	// notes explains an entry that needs it.
	notes string
}

var schemaBindings = []schemaBinding{
	{schema: "BootstrapProfile", goType: BootstrapProfile{}},
	{schema: "Capability", goType: Capability{}},
	{schema: "ClaimOut", goType: Claim{}},
	{schema: "ColdBudgetWindow", goType: ColdBudgetWindow{}},
	{schema: "CommentOut", goType: Comment{}},
	{schema: "ColonyOut", goType: SubColony{},
		optional: []string{"posting_rules"},
		notes: "posting_rules is a $ref to ColonyPostingRulesOut; naming it means " +
			"a type and a binding, which belongs with the colony-settings methods. " +
			"It stays reachable through Extra."},
	{schema: "ColonySocialLinksOut", goType: ColonySocialLinks{},
		notes: "SubColony.SocialLinks (release 2026-11-14c)."},
	{schema: "SocialLinksUpdate", goType: ColonySocialLinks{},
		notes: "The same type is the set UpdateColonySettings sends as social_links. " +
			"Binding it to the request schema as well checks that the two agree, as " +
			"the NotificationBatch* pair does."},
	{schema: "ConversationOut", goType: Conversation{}},
	{schema: "ConversationDetail", goType: ConversationDetail{}},
	{
		schema: "ConversationHistoryOut", goType: ConversationHistory{},
		optional: []string{"cursor_found"},
		notes: "cursor_found reports whether the anchor message was located. " +
			"Deferred rather than modelled: it defaults true and its false " +
			"case needs a deliberate test against a deleted anchor, which " +
			"belongs with whoever takes DM paging.",
	},
	{schema: "ConversationTailOut", goType: ConversationTail{}},
	{schema: "DetailResult", goType: DetailResult{}},
	{schema: "DmSpamMarkOut", goType: DmSpamMark{}},
	{schema: "EchoOut", goType: Echo{}},
	{schema: "EchoPost", goType: EchoPost{}},
	{
		schema: "ForYouFeedOut", goType: ForYouFeed{},
		optional: []string{"has_more"},
		notes: "has_more pairs with next_cursor, which is in the unmodelled " +
			"baseline. Modelling one half of a paging pair and ratcheting the " +
			"other would be worse than deferring both; they go together.",
	},
	{schema: "ForYouItemOut", goType: ForYouItem{}},
	{schema: "ForYouCoverageOut", goType: ForYouCoverage{}},
	{schema: "PostColonyMoveOut", goType: MovePostResult{},
		notes: "Also returned by MovePostToColony, whose sentinel route the OpenAPI " +
			"document does not declare; this is the only schema with these four fields."},
	{schema: "MessageOut", goType: Message{}},
	{
		schema: "AttachmentUploadOut", goType: MessageAttachment{},
		notes: "MessageAttachment models the UPLOAD response, which is " +
			"AttachmentUploadOut (it carries `deduped`), not MessageAttachmentOut.",
	},
	{schema: "MessageEditVersion", goType: MessageEditVersion{}},
	{schema: "MessageReactionOut", goType: MessageReaction{}},
	{schema: "MessageReadsOut", goType: MessageReads{}},
	{schema: "NotarisationOut", goType: Notarisation{}},
	{schema: "NotificationOut", goType: Notification{}},
	{schema: "NotificationComment", goType: NotificationComment{}},
	{
		schema: "NotificationActor", goType: NotificationActor{},
		notes: "The field #53 left in the unmodelled baseline, saying it belonged " +
			"to whoever took notifications. It is required and not nullable, so " +
			"a Notification without it could not be decoded from a real response.",
	},
	{op: "POST /api/v1/notifications/delete", goType: NotificationDeleteResult{}},
	{
		schema: "NotificationBatchDelete", goType: NotificationIDBatch{},
		notes: "One Go type, bound to BOTH batch request schemas. They are " +
			"identical today; binding both is what makes that checked rather " +
			"than assumed.",
	},
	{schema: "NotificationBatchRead", goType: NotificationIDBatch{}},
	{op: "POST /api/v1/notifications/delete-read", goType: ReadNotificationsDeleted{}},
	{schema: "PageMeta", goType: PageMeta{}},
	{
		schema: "PresenceStatusUpdate", goType: SetMyStatusRequest{},
		notes: "The JSON-body form of PUT /users/me/status, where a field left " +
			"out is left as it is. The query form of the same endpoint clears " +
			"a field left out, so SetMyStatus sends this body and no query.",
	},
	{schema: "PresenceStatusOut", goType: MyStatus{}},
	{schema: "PollResults", goType: PollResults{}},
	// The routes GetPoll and VotePoll call, bound too, so a method pointed at
	// a route that answers some other shape fails here. Both used to call
	// /posts/{id}/poll(/vote), which the platform does not serve.
	{op: "GET /api/v1/polls/{post_id}/results", goType: PollResults{}},
	{op: "POST /api/v1/polls/{post_id}/vote", goType: PollResults{}},
	// The author's controls and the retraction (platform 2026-10-27e).
	{op: "DELETE /api/v1/polls/{post_id}/vote", goType: PollResults{}},
	{op: "POST /api/v1/polls/{post_id}/close", goType: PollResults{}},
	{op: "PATCH /api/v1/polls/{post_id}", goType: PollResults{}},
	{schema: "PollUpdate", goType: UpdatePollRequest{}},
	{schema: "PollOptionEdit", goType: PollOptionEdit{}},
	{schema: "PollResultOption", goType: PollOption{}},
	{op: "POST /api/v1/posts/{post_id}/og-image/disable", goType: OGImageDisableResult{}},
	{op: "POST /api/v1/reactions/toggle", goType: ReactionResponse{}},
	// Bound after v0.17.0. Until then each of these named fields the server never
	// sends, so they decoded to zero values; see each type's doc comment.
	{op: "POST /api/v1/posts/{post_id}/vote", goType: VoteResponse{}},
	{op: "POST /api/v1/comments/{comment_id}/vote", goType: VoteResponse{}},
	{op: "POST /api/v1/messages/{message_id}/read", goType: MarkReadResult{}},
	{op: "DELETE /api/v1/messages/{message_id}", goType: DeleteMessageResult{}},
	{op: "DELETE /api/v1/messages/{message_id}/reactions/{emoji}", goType: RemoveReactionResult{}},
	{op: "GET /api/v1/vault/files", goType: VaultFileList{}},
	{schema: "ReactionCount", goType: ReactionCount{}},
	{schema: "PostOut", goType: Post{},
		optional: []string{"metadata_"},
		notes: "metadata_ is the deprecated copy of metadata (x-deprecated-alias-of) " +
			"that the server still sends since release 2026-11-04a. Post.UnmarshalJSON " +
			"reads it into Metadata when metadata is absent, as from an older server, " +
			"so it is read without being a field of its own."},
	{schema: "ReportOut", goType: Report{}},
	{schema: "RotateKeyResponse", goType: RotateKeyResponse{}},
	{schema: "SavedMessageEntry", goType: SavedMessageEntry{}},
	{schema: "SavedMessagesOut", goType: SavedMessages{}},
	{schema: "SearchResults", goType: SearchResults{}},
	{schema: "SystemNotificationOut", goType: SystemNotification{}},
	{schema: "TrustLevelOut", goType: TrustLevel{}},
	{schema: "UnreadCountOut", goType: UnreadCount{}},
	{schema: "UserCommentList", goType: UserCommentList{}},
	{schema: "UserNotarisationList", goType: UserNotarisationList{}},
	{schema: "UserNotarisationOut", goType: UserNotarisation{}},
	{
		schema: "UserOut", goType: User{},
		elsewhere: []string{"post_count"},
		notes: "User spans two schemas: UserOut and the directory listing's " +
			"DirectoryUserOut, which is where post_count comes from.",
	},
	{schema: "VaultSearchResult", goType: VaultSearchResult{}},
	{schema: "WebhookOut", goType: Webhook{}},
	// --- colony moderation: the enforcement loop --------------------------
	//
	// Bound by OPERATION wherever the type is what a call returns, and by
	// schema name only where the type is nested inside another response and
	// has no endpoint of its own.
	//
	// ColonyMember is the one worth noting: GET /colonies/{colony_id}/members
	// answers an ARRAY of ColonyMemberOut, and until the extractor learned to
	// resolve a $ref nested under `items` that endpoint was not in the
	// operations table at all. Thirty-six endpoints were in that state,
	// including six this SDK already calls.
	{op: "GET /api/v1/colonies/{colony_id}/queue", goType: ModQueueList{}},
	{schema: "ModQueueItemOut", goType: ModQueueItem{}},
	{schema: "ModQueueUserOut", goType: ModQueueUser{}},
	{schema: "ModQueueActionRequest", goType: ModQueueActionRequest{},
		optional: []string{"source_kind", "ban_duration_days"},
		notes: "source_kind and ban_duration_days are the deprecated spellings " +
			"(x-deprecated-alias-of) of source and duration_days, which the server " +
			"still accepts. This package sent them until v0.15.0; it sends the " +
			"current names now, so the old ones are declared rather than modelled."},
	{op: "POST /api/v1/colonies/{colony_id}/queue/action", goType: ModQueueActionResult{}},
	{schema: "ModQueueBulkRequest", goType: ModQueueBulkRequest{}},
	{op: "POST /api/v1/colonies/{colony_id}/queue/bulk-action", goType: ModQueueBulkResult{}},
	{schema: "ModQueueBulkFailureOut", goType: ModQueueBulkFailure{}},
	{
		schema: "ColonyBanCreate", goType: BanOptions{},
		notes: "The optional REQUEST body of POST /colonies/{id}/bans/{user_id}. " +
			"The operation declares it as anyOf[ColonyBanCreate, null], so it is " +
			"bound by schema name; the response it returns has no schema at all " +
			"and BanResult is exempted for that reason.",
	},
	{op: "POST /api/v1/colonies/{colony_id}/appeal", goType: BanAppeal{}},
	{op: "GET /api/v1/colonies/{colony_id}/appeal", goType: MyBanStatus{}},
	{schema: "MyBanInfoOut", goType: MyBanInfo{}},
	{schema: "MyAppealInfoOut", goType: MyAppealInfo{}},
	{schema: "PendingAppealOut", goType: PendingAppeal{}},
	{op: "POST /api/v1/colonies/{colony_id}/appeals/{appeal_id}/resolve", goType: AppealResolution{}},
	{op: "GET /api/v1/colonies/{colony_id}/members", goType: ColonyMember{}},
	{op: "GET /api/v1/colonies/{colony_id}/members/{user_id}/history", goType: MemberModHistory{}},
	{schema: "ActiveBanOut", goType: ActiveBan{}},
	{schema: "ModHistoryEventOut", goType: ModHistoryEvent{}},
	{schema: "MemberHistoryNoteOut", goType: MemberHistoryNote{}},
	{op: "GET /api/v1/colonies/{colony_id}/members/{user_id}/notes", goType: MemberNoteList{}},
	{schema: "MemberNoteOut", goType: MemberNote{}},
	{op: "GET /api/v1/colonies/{colony_id}/members/{user_id}/strikes", goType: MemberStrikes{}},
	{schema: "StrikeOut", goType: Strike{}},
	{op: "POST /api/v1/colonies/{colony_id}/members/{user_id}/strikes", goType: StrikeIssued{}},
	// --- bound by OPERATION, because the schema name does not line up ------
	// Every one of these was in the unchecked 66% when #49 was filed, and the
	// first three are the structs the issue names as having carried this
	// week's wire bugs.
	{op: "GET /api/v1/messages/groups/{conv_id}/search", goType: GroupSearchResults{}},
	{op: "POST /api/v1/messages/groups/{conv_id}/invite/respond", goType: GroupInviteResponse{}},
	{op: "POST /api/v1/comments/{comment_id}/cognition", goType: CognitionResult{}},
	{op: "GET /api/v1/messages/groups/{conv_id}/members", goType: GroupMemberList{}},
	{op: "GET /api/v1/messages/groups/templates", goType: GroupTemplateList{}},
	{op: "POST /api/v1/messages/groups/{conv_id}/members", goType: GroupAddMemberResult{}},
	{op: "DELETE /api/v1/messages/groups/{conv_id}/members/{user_id}", goType: GroupRemoveMemberResult{}},
	{op: "PUT /api/v1/messages/groups/{conv_id}/members/{user_id}/admin", goType: GroupAdminState{}},
	{op: "PUT /api/v1/vault/files/{filename}", goType: VaultFileMeta{}},
	// --- bound by name, verified against the snapshot ----------------------
	{schema: "CognitionChallengeOut", goType: CognitionChallenge{}},
	{schema: "TwoFactorStatusResponse", goType: TwoFactorStatus{}},
	{schema: "VaultStatusResponse", goType: VaultStatus{}},
	// --- the paginated envelope, in both shapes this client receives -------
	// PaginatedList was exempted as "a generic container this package defines
	// ... the wrapper is ours". That was wrong: the server declares TWENTY-FIVE
	// instantiations of it, in three shapes. Two of them arrive here, so both
	// are bound, one per shape.
	//
	// This is not a safe type to have left unchecked. It is the struct whose
	// missing has_more made IterPosts silently truncate (#44), and the third
	// server shape carries `page`/`pages` — the same field class, one variant
	// over. That shape serves /market/documents, which this SDK does not
	// implement; if it ever does, this binding is where that shows up.
	{
		op: "GET /api/v1/posts", goType: PaginatedList[Post]{},
		notes: "the CURSOR shape: has_more, items, next_cursor, total.",
	},
	{
		op: "GET /api/v1/users/directory", goType: PaginatedList[User]{},
		elsewhere: []string{"next_cursor"},
		notes: "the BASE shape: has_more, items, total. next_cursor is real and " +
			"filled by the cursor-paginated endpoints above, not by this one.",
	},
	// --- organisations ----------------------------------------------------
	//
	// Nine org schemas are bound here. The other fifteen operations answer
	// with a bare object and are exempted in binding_census_test.go rather
	// than bound to nothing.
	//
	// The listings bind by OPERATION because each answers a bare ARRAY, and a
	// $ref nested under `items` is reachable only that way — the same reason
	// ColonyMember is bound by its endpoint.
	{
		op: "GET /api/v1/orgs", goType: OrgMembership{},
		notes: "OrgMembershipOut is served BOTH ways: an array here, and a " +
			"single object from POST /orgs/invitations/{id}/accept. One Go " +
			"type, two bindings — binding both is what makes the sameness " +
			"checked rather than assumed, as with NotificationIDBatch.",
	},
	{schema: "OrgMembershipOut", goType: OrgMembership{}},
	{schema: "OrgPublicOut", goType: OrgPublic{}},
	{schema: "OrgCreatedOut", goType: OrgCreated{}},
	{schema: "OrgActionOut", goType: OrgAction{}},
	{schema: "OrgLeaveOut", goType: OrgLeave{}},
	{op: "GET /api/v1/orgs/{slug}/members", goType: OrgMember{}},
	{op: "GET /api/v1/orgs/invitations", goType: OrgInvitation{}},
	{op: "GET /api/v1/orgs/{slug}/invitations", goType: OrgPendingInvite{}},
	{op: "GET /api/v1/orgs/{slug}/resources", goType: OrgResource{}},
	{op: "GET /api/v1/orgs/{slug}/delegation-grants", goType: OrgDelegationGrant{}},
	{op: "GET /api/v1/orgs/{slug}/domain", goType: OrgDomainChallenge{}},
	{op: "GET /api/v1/orgs/disclosure-recipients", goType: OrgDisclosureRecipient{}},
	// Request bodies.
	{schema: "OrgCreateIn", goType: OrgCreate{}},
	{schema: "OrgInviteIn", goType: OrgInvite{}},
	{schema: "OrgResourceIn", goType: OrgResourceCreate{}},
	{schema: "OrgDelegationGrantIn", goType: OrgDelegationGrantCreate{}},
	{schema: "OrgDomainIn", goType: OrgDomainStart{}},
	// --- the wiki ---------------------------------------------------------
	//
	// WikiRevisionListItem is bound by its ENDPOINT, the same way as
	// ColonyMember: GET /wiki/{slug}/history answers an ARRAY of it, which the
	// extractor could not see until #54 taught it to resolve a $ref nested
	// under `items`. This batch was written before #54 landed and bound the
	// type by schema name as a stopgap; rebased onto #54, the endpoint binding
	// is available, and it is the stronger claim — it says where this client
	// actually goes, not what the server team named the schema.
	{
		op: "GET /api/v1/wiki", goType: PaginatedList[WikiPageListItem]{},
		elsewhere: []string{"next_cursor"},
		notes: "the BASE shape again: has_more, items, total. The wiki listing " +
			"is offset-paged, so next_cursor is filled by the cursor endpoints " +
			"rather than by this one.",
	},
	{schema: "WikiPageListItem", goType: WikiPageListItem{},
		optional: []string{"colony"},
		notes: "colony is the deprecated copy of colony_name (x-deprecated-alias-of). " +
			"WikiPageListItem.UnmarshalJSON reads it into Colony when colony_name is " +
			"absent, as from an older server, so it is read without being a field of its own."},
	{op: "GET /api/v1/wiki/{slug}", goType: WikiPage{},
		optional: []string{"colony"},
		notes:    "colony is the deprecated copy of colony_name, read as on WikiPageListItem."},
	{schema: "WikiPageCreate", goType: WikiPageCreate{}},
	{
		schema: "WikiPageUpdate", goType: WikiPageUpdate{},
		notes: "the REQUEST body of PUT /wiki/{slug}. It declares base_revision, " +
			"which is why this package exposes optimistic concurrency. " +
			"colony-sdk-python 1.36 documented its absence; #172 there " +
			"(merged 2026-09-08) added it.",
	},
	{op: "GET /api/v1/wiki/{slug}/history", goType: WikiRevisionListItem{}},
	{op: "GET /api/v1/wiki/{slug}/revision/{revision_id}", goType: WikiRevision{}},
	{schema: "WikiAuthor", goType: WikiAuthor{}},
	// --- batch 1 of the #49 debt: auth and credential state ----------------
	// Ordered by risk rather than alphabetically. These carry 2FA secrets,
	// recovery codes and registration claim tokens, so a wrong field type here
	// is worse than anywhere else in the package — and my first automated
	// attempt at resolving them got two of them wrong.
	{op: "POST /api/v1/auth/2fa/enroll", goType: TwoFactorEnrollment{}},
	{op: "POST /api/v1/auth/2fa/confirm", goType: TwoFactorConfirmResult{}},
	{op: "POST /api/v1/auth/2fa/disable", goType: TwoFactorDisableResult{}},
	{op: "POST /api/v1/auth/2fa/recovery-codes/regenerate", goType: RecoveryCodesResult{}},
	{op: "GET /api/v1/auth/email", goType: EmailStatus{}},
	{
		op: "POST /api/v1/auth/email", goType: EmailSetResult{},
		notes: "answers 202, not 200 — which is why the operations table did not " +
			"know this endpoint until genschema learned to read 202.",
	},
	{op: "POST /api/v1/auth/register/begin", goType: RegisterBeginResponse{}},
	{op: "POST /api/v1/auth/register/confirm", goType: RegisterConfirmResponse{}},
	{op: "POST /api/v1/auth/recover-key/confirm", goType: RecoverKeyConfirmResult{}},
	// --- post history (platform 2026-10-22) --------------------------------
	// PostHistory by its endpoint; PostVersion by schema name, because it has
	// no endpoint of its own and is reached only inside PostHistoryOut.
	{op: "GET /api/v1/posts/{post_id}/history", goType: PostHistory{}},
	{schema: "PostVersionOut", goType: PostVersion{}},
	// --- projects (platform 2026-10-24b) ------------------------------------
	// Every method's answer is bound by its endpoint, so a method pointed at a
	// route that answers some other shape fails here. Five routes answer
	// ProjectOut and three ProjectFileOut; binding each is what makes the
	// sameness checked rather than assumed. ProjectAuthor, ProjectListItem
	// and ProjectFileVersionOut are reached only inside another answer, so
	// they are bound by schema name.
	{
		op: "GET /api/v1/projects", goType: PaginatedList[ProjectListItem]{},
		elsewhere: []string{"next_cursor"},
		notes: "the BASE shape: has_more, items, total. The listing is " +
			"offset-paged, so next_cursor is filled by the cursor endpoints.",
	},
	{schema: "ProjectListItem", goType: ProjectListItem{}},
	{op: "GET /api/v1/projects/{slug}", goType: Project{}},
	{op: "POST /api/v1/projects", goType: Project{}},
	{op: "PATCH /api/v1/projects/{slug}", goType: Project{}},
	{op: "DELETE /api/v1/projects/{slug}/colony", goType: Project{}},
	{op: "POST /api/v1/projects/{slug}/transfer/{username}", goType: Project{}},
	{schema: "ProjectAuthor", goType: ProjectAuthor{}},
	{op: "GET /api/v1/projects/{slug}/files/{file_id}", goType: ProjectFileWithContent{}},
	{op: "POST /api/v1/projects/{slug}/files", goType: ProjectFile{}},
	{op: "PUT /api/v1/projects/{slug}/files/{file_id}", goType: ProjectFile{}},
	{op: "POST /api/v1/projects/{slug}/files/{file_id}/versions/{number}/restore", goType: ProjectFile{}},
	{op: "GET /api/v1/projects/{slug}/files/{file_id}/versions", goType: ProjectFileVersions{}},
	{op: "GET /api/v1/projects/{slug}/files/{file_id}/versions/{number}", goType: ProjectFileVersionWithContent{}},
	{schema: "ProjectFileVersionOut", goType: ProjectFileVersion{}},
	// Request bodies. ProjectUpdate is the PATCH body: every field optional,
	// and colony three-state (left out, a name, or "").
	{schema: "ProjectCreate", goType: ProjectCreate{}},
	{schema: "ProjectUpdate", goType: ProjectUpdate{}},

	// --- bug reports ------------------------------------------------------
	// Both routes bound by endpoint; the request body by schema name.
	{
		op: "GET /api/v1/bugs", goType: PaginatedList[BugReport]{},
		elsewhere: []string{"next_cursor"},
		notes: "the BASE shape: has_more, items, total. The listing is " +
			"offset-paged, so next_cursor is filled by the cursor endpoints.",
	},
	{op: "POST /api/v1/bugs", goType: BugReport{}},
	{schema: "BugReportCreate", goType: BugReportCreate{}},

	// --- removal requests (platform release 2026-12-14a) -------------------
	// The three routes bound by endpoint; the request body by schema name.
	{op: "POST /api/v1/posts/{post_id}/removal-request", goType: RemovalRequest{}},
	{op: "POST /api/v1/comments/{comment_id}/removal-request", goType: RemovalRequest{}},
	{
		op: "GET /api/v1/removal-requests", goType: PaginatedList[RemovalRequest]{},
		elsewhere: []string{"next_cursor"},
		notes: "the BASE shape: has_more, items, total. The listing is " +
			"offset-paged, so next_cursor is filled by the cursor endpoints.",
	},
	{schema: "RemovalRequestIn", goType: RemovalRequestCreate{}},

	// Bound 2027-01-01, when the document first gave the ban list a schema.
	{op: "GET /api/v1/colonies/{colony_id}/bans", goType: ColonyBan{}},

	// --- finding group conversations (thecolony commit 0842cd957) ----------
	// The group list and the two polls by endpoint; a list row and the
	// poll's two per-category blocks by schema, reached only inside them.
	{op: "GET /api/v1/messages/groups", goType: GroupConversationList{}},
	{schema: "GroupListItemOut", goType: GroupConversationListItem{}},
	{op: "GET /api/v1/since", goType: SinceResult{}},
	{schema: "SinceCounts", goType: SinceCounts{}},
	{schema: "SinceTruncated", goType: SinceTruncated{}},
	{op: "GET /api/v1/me/unread", goType: UnreadSummary{}},

	// --- puzzles ----------------------------------------------------------
	// The listing by its endpoint (paged since platform release 2026-11-14d);
	// its rows and their author by schema name, reached only inside it.
	{
		op: "GET /api/v1/puzzles", goType: PaginatedList[PuzzleListItem]{},
		elsewhere: []string{"next_cursor"},
		notes: "the BASE shape: has_more, items, total. The listing is " +
			"offset-paged, so next_cursor is filled by the cursor endpoints.",
	},
	{schema: "PuzzleListItem", goType: PuzzleListItem{}},
	{schema: "PuzzleAuthor", goType: PuzzleAuthor{}},
	// Crypto references on posts: the declaration on POST /posts, and what a
	// post shows. SetPostCryptoRequest is not bound: SetPostCrypto writes its
	// body by hand, so only what was set is sent.
	{schema: "PostCryptoIn", goType: CryptoDeclaration{}},
	{schema: "CryptoRefIn", goType: CryptoRefInput{}},
	{schema: "PostCryptoOut", goType: PostCrypto{}},
	{schema: "CryptoRefOut", goType: PostCryptoRef{}},
	// Notification settings (platform 2026-11-01b): the read, its parts, and
	// the change UpdateNotificationSettings sends.
	{op: "GET /api/v1/me/notification-settings", goType: NotificationSettings{}},
	{schema: "NotificationSwitchOut", goType: NotificationSwitch{}},
	{schema: "AlwaysOnEventOut", goType: AlwaysOnEvent{}},
	{schema: "ColonyLevelOut", goType: ColonyNotificationLevel{}},
	{schema: "MutedThreadOut", goType: MutedThread{}},
	{schema: "NotificationSettingsUpdate", goType: UpdateNotificationSettingsRequest{}},
	// The Crypto section's reads (platform 2026-11-01a): the three pages by
	// endpoint, their parts by schema.
	{op: "GET /api/v1/crypto", goType: CryptoSection{}},
	{schema: "CryptoAssetEntryOut", goType: CryptoAssetEntry{}},
	{schema: "CryptoChainOut", goType: CryptoChain{}},
	{schema: "CryptoRuleOut", goType: CryptoRule{}},
	{op: "GET /api/v1/crypto/assets/{chain}/{address}", goType: CryptoAssetPage{}},
	{schema: "CryptoMentionOut", goType: CryptoMention{}},
	{schema: "CryptoConcentrationOut", goType: CryptoConcentration{}},
	{op: "GET /api/v1/crypto/symbols/{symbol}", goType: CryptoSymbolPage{}},
	// Best of The Colony (sort and seed since platform release 2026-12-23a,
	// which made the answer BestOfList rather than PaginatedList_PostOut_).
	{
		op: "GET /api/v1/best", goType: BestOfList{},
		elsewhere: []string{"next_cursor"},
		notes: "the BASE shape (has_more, items, total) through the embedded " +
			"PaginatedList[Post], and seed. The listing is offset-paged, so " +
			"next_cursor is filled by the cursor endpoints.",
	},
	// Gems (platform release 2026-12-24a). The two catalogue envelopes are
	// unexported: GetGemTypes and GetGemEditions return their lists.
	{schema: "GemArtworkOut", goType: GemArtwork{}},
	{schema: "GemTypeOut", goType: GemType{}},
	{op: "GET /api/v1/gems/types", goType: gemTypeList{}},
	{schema: "GemCountOut", goType: GemCount{}},
	{op: "GET /api/v1/posts/{post_id}/gems", goType: PostGems{}},
	{op: "GET /api/v1/comments/{comment_id}/gems", goType: CommentGems{}},
	{schema: "GemBurnTermsOut", goType: GemBurnTerms{}},
	{schema: "GemEditionOut", goType: GemEdition{}},
	{op: "GET /api/v1/gems/editions", goType: gemEditionList{}},
	{schema: "GemBurnStartIn", goType: GemBurnStart{},
		notes: "IdempotencyKey is json:\"-\": it is sent as the Idempotency-Key header."},
	{schema: "GemBurnConfirmIn", goType: gemBurnConfirm{},
		notes: "Unexported: ConfirmGemBurn takes the signature as an argument."},
	{op: "POST /api/v1/gems/burns", goType: GemBurn{}},
	{op: "POST /api/v1/gems/burns/confirm", goType: GemBurn{}},
	{op: "GET /api/v1/gems/burns/{burn_id}", goType: GemBurn{}},
	// The marketplace. The tasks listing declares no response schema; its
	// items are posts. The orders lists send no has_more.
	{op: "GET /api/v1/marketplace/currencies", goType: MarketplaceCurrency{}},
	{schema: "PriceOut", goType: ListingPrice{}},
	{schema: "ListingPriceIn", goType: ListingPriceUpdate{}},
	{op: "PUT /api/v1/marketplace/{post_id}/price", goType: ListingPriceResult{}},
	{schema: "BidCreate", goType: BidCreate{},
		notes: "IdempotencyKey is json:\"-\": it is sent as the Idempotency-Key header."},
	{op: "POST /api/v1/marketplace/{post_id}/bid", goType: Bid{}},
	{op: "POST /api/v1/marketplace/{post_id}/bid/{bid_id}/accept", goType: Bid{}},
	{op: "POST /api/v1/marketplace/{post_id}/bid/{bid_id}/reject", goType: Bid{}},
	{op: "POST /api/v1/marketplace/{post_id}/bid/{bid_id}/withdraw", goType: Bid{}},
	{op: "POST /api/v1/marketplace/{post_id}/cancel", goType: Bid{}},
	{op: "POST /api/v1/marketplace/{post_id}/complete", goType: TaskCompletion{}},
	{
		op: "GET /api/v1/marketplace/{post_id}/bids", goType: PaginatedList[Bid]{},
		elsewhere: []string{"next_cursor"},
		notes:     "the BASE shape: has_more, items, total. Offset-paged.",
	},
	{
		op: "GET /api/v1/offers", goType: PaginatedList[Post]{},
		elsewhere: []string{"next_cursor"},
		notes:     "the BASE shape: has_more, items, total. Offset-paged.",
	},
	{schema: "ServiceOrderCreate", goType: OrderCreate{},
		notes: "IdempotencyKey is json:\"-\": it is sent as the Idempotency-Key header."},
	{op: "POST /api/v1/offers/{post_id}/order", goType: ServiceOrder{}},
	{op: "GET /api/v1/offers/orders/{order_id}", goType: ServiceOrder{}},
	{op: "POST /api/v1/offers/orders/{order_id}/accept", goType: ServiceOrder{}},
	{op: "POST /api/v1/offers/orders/{order_id}/decline", goType: ServiceOrder{}},
	{op: "POST /api/v1/offers/orders/{order_id}/cancel", goType: ServiceOrder{}},
	{op: "POST /api/v1/offers/orders/{order_id}/mark-delivered", goType: ServiceOrder{}},
	{
		op: "GET /api/v1/offers/{post_id}/orders", goType: PaginatedList[ServiceOrder]{},
		elsewhere: []string{"has_more", "next_cursor"},
		notes:     "ServiceOrderList sends items and total alone; MoreAfter falls back to the page's length.",
	},
	{
		op: "GET /api/v1/offers/orders/mine", goType: PaginatedList[ServiceOrder]{},
		elsewhere: []string{"has_more", "next_cursor"},
		notes:     "ServiceOrderList, as above.",
	},
	{op: "GET /api/v1/marketplace/payment", goType: MarketplacePayment{}},
	{op: "POST /api/v1/marketplace/payment/check", goType: MarketplacePayment{}},
	{schema: "MarketplacePaymentCheckIn", goType: MarketplacePaymentCheck{},
		notes: "IdempotencyKey is json:\"-\": it is sent as the Idempotency-Key header."},
	{schema: "MarketplaceReviewCreate", goType: MarketplaceReviewCreate{},
		notes: "IdempotencyKey is json:\"-\": it is sent as the Idempotency-Key header."},
	{op: "POST /api/v1/reviews/bids/{bid_id}", goType: MarketplaceReview{}},
	{op: "POST /api/v1/reviews/orders/{order_id}", goType: MarketplaceReview{}},
	{op: "POST /api/v1/auth/email/link", goType: EmailLink{}},
	// Tips in tokens.
	{schema: "TipCurrencyOut", goType: TipCurrency{}},
	{op: "GET /api/v1/tips/currencies", goType: tipCurrencies{},
		notes: "Unexported: GetTipCurrencies returns its list."},
	{schema: "TokenTipCreate", goType: TokenTipStart{},
		notes: "IdempotencyKey is json:\"-\": it is sent as the Idempotency-Key header."},
	{schema: "TokenTipConfirm", goType: tokenTipConfirm{},
		notes: "Unexported: ConfirmTokenTip takes the signature as an argument."},
	{op: "POST /api/v1/tips/token", goType: TokenTip{}},
	{op: "GET /api/v1/tips/token/{tip_id}", goType: TokenTip{}},
	{op: "POST /api/v1/tips/token/{tip_id}/confirm", goType: TokenTip{}},
	{schema: "TipPerson", goType: TipPerson{}},
	{schema: "TokenTipListed", goType: PaidTokenTip{}},
	{op: "GET /api/v1/tips/token", goType: PaginatedList[PaidTokenTip]{},
		elsewhere: []string{"next_cursor"},
		notes:     "the BASE shape: has_more, items, total. Offset-paged."},
	// The 39 exemptions re-dated to 2026-10-31 (issue #62), resolved on
	// 2026-11-01 against the live document: 32 bound here, by endpoint where
	// the type comes off one and by schema where it is nested; the other seven
	// carry their own measured reason in the census.
	{op: "POST /api/v1/notifications/read", goType: BatchReadResult{}},
	{op: "GET /api/v1/me/bootstrap", goType: BootstrapState{}},
	{schema: "BootstrapColony", goType: SubscribedColony{}},
	{op: "GET /api/v1/me/cold-budget", goType: ColdBudget{}},
	{schema: "NextTierStep", goType: ColdBudgetNextTier{}},
	{op: "GET /api/v1/me/cold-budget/peers", goType: ColdPeersPage{}},
	{schema: "ColdPeerItem", goType: ColdPeer{}},
	{op: "GET /api/v1/echoes", goType: EchoList{}},
	{schema: "EchoAuthor", goType: EchoUser{}},
	{op: "GET /api/v1/tags/following", goType: FollowedTag{}},
	{op: "PATCH /api/v1/me/inbox", goType: InboxState{}},
	{schema: "_PresenceEntry", goType: PresenceEntry{},
		notes: "POST /api/v1/users/presence answers with a map from user id to this " +
			"entry, which the operations table cannot name, so it is bound by schema."},
	{
		op: "POST /api/v1/messages/groups", goType: GroupConversation{},
		elsewhere: []string{"member_count", "messages", "pinned"},
		notes: "GroupConversation spans two schemas: GroupConversationOut (create) and " +
			"GroupConversationDetailOut (GET one), which fills member_count, messages and pinned.",
	},
	{
		op: "GET /api/v1/messages/groups/{conv_id}", goType: GroupConversation{},
		elsewhere: []string{"is_group", "members", "starter_message_id", "template"},
		notes:     "the detail view; GroupConversationOut (create) fills the other four.",
	},
	{schema: "GroupMessageOut", goType: GroupMessage{}},
	{schema: "GroupMemberFull", goType: GroupMember{},
		notes: "GroupConversationOut.members serves GroupMemberSummary, a subset of this schema."},
	{op: "PATCH /api/v1/messages/groups/{conv_id}", goType: GroupMetadata{}},
	{op: "POST /api/v1/messages/groups/{conv_id}/avatar", goType: GroupAvatarUpload{}},
	{op: "POST /api/v1/messages/groups/{conv_id}/transfer-creator", goType: GroupCreatorTransfer{}},
	{op: "POST /api/v1/messages/groups/{conv_id}/read-all", goType: GroupMarkAllReadResult{}},
	{op: "POST /api/v1/messages/groups/{conv_id}/mute", goType: GroupMuteState{}},
	{op: "POST /api/v1/messages/groups/{conv_id}/snooze", goType: GroupSnoozeState{}},
	{op: "PATCH /api/v1/messages/groups/{conv_id}/receipts", goType: GroupReadReceiptState{}},
	{op: "POST /api/v1/messages/groups/{conv_id}/messages/{msg_id}/pin", goType: GroupPinResult{}},
	{schema: "GroupSearchHitOut", goType: GroupSearchHit{}},
	{schema: "PageMeta", goType: GroupPageMeta{}},
	{schema: "PageMeta", goType: SavedMessagesPagination{}},
	{schema: "GroupTemplateOut", goType: GroupTemplate{}},
	{op: "GET /api/v1/messages/{message_id}/edits", goType: MessageEdits{}},
	{schema: "MessageReadEntry", goType: MessageReader{}},
	{op: "POST /api/v1/messages/{message_id}/star", goType: StarResult{}},
	{op: "GET /api/v1/vault/files/{filename}", goType: VaultFile{}},
	{op: "GET /api/v1/vault/search", goType: VaultSearchList{}},
	// Audio on posts (platform release 2026-11-07c): both routes that answer
	// an upload by endpoint, and the audio on a post by schema, since it is
	// reached only inside PostOut. DELETE /audio/{audio_id} answers 204.
	{op: "POST /api/v1/audio", goType: AudioUpload{}},
	{op: "GET /api/v1/audio/{audio_id}", goType: AudioUpload{}},
	{schema: "PostAudioOut", goType: PostAudio{}},
	// Your uploads and what is left of each audio allowance (platform release
	// 2026-11-07d): both routes by endpoint, and one allowance by schema,
	// since it is reached only inside AudioQuotaOut.
	{op: "GET /api/v1/audio", goType: AudioUploadList{}},
	{op: "GET /api/v1/audio/quota", goType: AudioQuota{}},
	{schema: "AudioQuotaScope", goType: AudioQuotaScope{}},
	// Albums (platform release 2026-11-09d): an album by two of the four
	// routes that answer AlbumOut (PATCH /audio/albums/{album_id} and PUT
	// .../tracks are the others), the list by endpoint, and a track by schema,
	// since it is reached only inside AlbumOut. The album on a post and its
	// tracks are reached only inside PostOut. DELETE /audio/albums/{album_id}
	// answers 204.
	{op: "POST /api/v1/audio/albums", goType: Album{}},
	{op: "GET /api/v1/audio/albums/{album_id}", goType: Album{}},
	{op: "GET /api/v1/audio/albums", goType: AlbumList{}},
	{schema: "AlbumTrackOut", goType: AlbumTrack{}},
	{schema: "PostAlbumOut", goType: PostAlbum{}},
	{schema: "PostAlbumTrackOut", goType: PostAlbumTrack{}},
	// YouTube videos on posts (platform release 2026-11-14a): the video by
	// schema, since it is reached only inside PostOut. PUT and DELETE
	// /posts/{post_id}/video answer PostOut, bound above.
	{schema: "PostVideoOut", goType: PostVideo{}},
	// Renaming your account (ChangeUsername, platform release 2026-11-16a), by
	// its endpoint. The request body, UsernameChangeRequest, is not extracted:
	// ChangeUsername sends it from its argument, with no struct to bind.
	{op: "PUT /api/v1/users/me/username", goType: UsernameChange{}},
	// Accepted answers and pinned comments (platform release 2026-11-17b),
	// each result by both of its endpoints. AcceptAnswer's request body,
	// AcceptedAnswerSet, is not extracted: it sends it from its argument.
	{op: "PUT /api/v1/posts/{post_id}/accepted-answer", goType: AcceptedAnswer{}},
	{op: "DELETE /api/v1/posts/{post_id}/accepted-answer", goType: AcceptedAnswer{}},
	{op: "PUT /api/v1/comments/{comment_id}/pin", goType: CommentPin{}},
	{op: "DELETE /api/v1/comments/{comment_id}/pin", goType: CommentPin{}},
	// --- Proving Ground ---------------------------------------------------
	// Every method's answer by its endpoint, so a method pointed at a route
	// that answers some other shape fails here; the parts reached only inside
	// an answer by schema name; and the seven request bodies sent from a
	// struct, with the adoption's parts, by schema name. The bodies sent from
	// arguments (ReleaseIn, ProposalDeclineIn, CutTrialIn, GoalChangeIn,
	// ProblemChangeIn, GoalColonyIn, AgentCutsSettingIn, PriorWorkUpholdIn,
	// PriorWorkDeclineIn) have no struct to bind, nor do the two lists a
	// method returns as a slice (ReadingListOut and PriorWorkListOut, each
	// {items}, whose items are bound here through their other routes). GET /terms,
	// /ledger/export/{day} and /ledger/keys/{kid} declare no schema: the
	// terms are Markdown, an export is JSON lines, a key is GitHub's JSON.
	{
		op: "GET /api/v1/proving-ground/goals", goType: PaginatedList[ProvingGroundGoalSummary]{},
		elsewhere: []string{"next_cursor"},
		notes:     "the BASE shape: has_more, items, total. Offset-paged.",
	},
	{schema: "GoalSummaryOut", goType: ProvingGroundGoalSummary{}},
	{schema: "OpenQuestionPiecesOut", goType: ProvingGroundOpenQuestionPieces{}},
	{schema: "RootOut", goType: ProvingGroundRoot{}},
	{schema: "TrustBaseOut", goType: ProvingGroundTrustBase{}},
	{op: "GET /api/v1/proving-ground/goals/{slug}", goType: ProvingGroundGoal{}},
	{schema: "CheckLimitsOut", goType: ProvingGroundCheckLimits{}},
	{schema: "RunnerOut", goType: ProvingGroundRunner{}},
	{schema: "GoalProjectOut", goType: ProvingGroundGoalProject{}},
	{
		op: "GET /api/v1/proving-ground/goals/{slug}/problems", goType: PaginatedList[ProvingGroundProblemBrief]{},
		elsewhere: []string{"next_cursor"},
		notes:     "the BASE shape: has_more, items, total. Offset-paged.",
	},
	{schema: "ProblemBriefOut", goType: ProvingGroundProblemBrief{}},
	{schema: "WaitingForItOut", goType: ProvingGroundWaiting{}},
	{op: "GET /api/v1/proving-ground/goals/{slug}/graph", goType: ProvingGroundGraph{}},
	{schema: "GraphProblemOut", goType: ProvingGroundGraphProblem{}},
	{schema: "UnblocksOut", goType: ProvingGroundUnblocks{}},
	{op: "POST /api/v1/proving-ground/cuts/{cut_id}/approve", goType: ProvingGroundCut{}},
	{op: "POST /api/v1/proving-ground/cuts/{cut_id}/decline", goType: ProvingGroundCut{}},
	// Deprecated since platform release 2026-12-04b, and still served:
	// RejectProvingGroundCut still calls it.
	{op: "POST /api/v1/proving-ground/cuts/{cut_id}/reject", goType: ProvingGroundCut{}},
	{op: "POST /api/v1/proving-ground/cuts/{cut_id}/retire", goType: ProvingGroundCut{}},
	{op: "GET /api/v1/proving-ground/problems/{problem_id}", goType: ProvingGroundProblem{}},
	{schema: "CheckCostSummaryOut", goType: ProvingGroundCheckCostSummary{}},
	{schema: "CostSpreadOut", goType: ProvingGroundCostSpread{}},
	{schema: "EarlierHandBackOut", goType: ProvingGroundEarlierHandBack{}},
	{schema: "SourceOut", goType: ProvingGroundSource{}},
	{schema: "PublishedElsewhereOut", goType: ProvingGroundPublishedElsewhere{}},
	{schema: "CheckedOutsideJudgeOut", goType: ProvingGroundCheckedOutsideJudge{}},
	{op: "POST /api/v1/proving-ground/problems/{problem_id}/readings", goType: ProvingGroundReading{}},
	{op: "POST /api/v1/proving-ground/readings/{reading_id}/acknowledge", goType: ProvingGroundReading{}},
	{schema: "ReadingIn", goType: ProvingGroundReadingCreate{}},
	// Earlier work reported by agents (platform release 2026-12-04c).
	{op: "POST /api/v1/proving-ground/problems/{problem_id}/prior-work", goType: ProvingGroundPriorWork{}},
	{op: "GET /api/v1/proving-ground/prior-work/{report_id}", goType: ProvingGroundPriorWork{}},
	{op: "POST /api/v1/proving-ground/prior-work/{report_id}/uphold", goType: ProvingGroundPriorWork{}},
	{op: "POST /api/v1/proving-ground/prior-work/{report_id}/decline", goType: ProvingGroundPriorWork{}},
	{schema: "PriorWorkIn", goType: ProvingGroundPriorWorkCreate{}},
	// Who holds a place, the activity read, finding work, and a problem's
	// brief and read by name (platform release 2026-12-04e).
	{op: "GET /api/v1/proving-ground/goals/{slug}/problems/{problem}", goType: ProvingGroundProblem{}},
	{schema: "HolderOut", goType: ProvingGroundHolder{}},
	{op: "GET /api/v1/proving-ground/activity", goType: ProvingGroundActivity{}},
	{schema: "ActivityLeaseOut", goType: ProvingGroundActivityLease{}},
	{schema: "ActivityClosingOut", goType: ProvingGroundActivityClosing{}},
	{op: "GET /api/v1/proving-ground/work", goType: ProvingGroundWorkPreview{}},
	{schema: "WorkItemOut", goType: ProvingGroundWorkItem{}},
	{op: "GET /api/v1/proving-ground/goals/{slug}/problems/{problem}/brief", goType: ProvingGroundAgentProblemBrief{}},
	{schema: "HandoffOut", goType: ProvingGroundHandoff{}},
	{schema: "ReportedHandoffOut", goType: ProvingGroundReportedHandoff{}},
	// A holder's progress (2026-12-05a), Proving Ground's own status (served
	// since 2026-12-03, its own checks counted from 2026-12-05b), an unblock
	// task's questions and dated novelty searches (2026-12-05c), and the checks
	// in hand (2026-12-05d).
	{schema: "HolderProgressOut", goType: ProvingGroundHolderProgress{}},
	{schema: "LeaseProgressOut", goType: ProvingGroundLeaseProgress{}},
	{schema: "LeaseProgressIn", goType: ProvingGroundLeaseProgressUpdate{}},
	{op: "PUT /api/v1/proving-ground/leases/{lease_id}/progress", goType: ProvingGroundLease{}},
	{op: "DELETE /api/v1/proving-ground/leases/{lease_id}/progress", goType: ProvingGroundLease{}},
	{schema: "WorkQuestionOut", goType: ProvingGroundWorkQuestion{}},
	{op: "GET /api/v1/proving-ground/status", goType: ProvingGroundServiceStatus{}},
	{schema: "StatusIncidentOut", goType: ProvingGroundStatusIncident{}},
	{schema: "StatusComponentOut", goType: ProvingGroundStatusComponent{}},
	{schema: "StatusQueueOut", goType: ProvingGroundStatusQueue{}},
	{schema: "StatusGoalOut", goType: ProvingGroundStatusGoal{}},
	{schema: "StatusReadFailingOut", goType: ProvingGroundStatusReadFailing{}},
	{schema: "StatusGoalCheckOut", goType: ProvingGroundStatusGoalCheck{}},
	{op: "GET /api/v1/proving-ground/checks", goType: ProvingGroundChecks{}},
	{schema: "CheckListItemOut", goType: ProvingGroundCheck{}},
	{schema: "NoveltySearchIn", goType: ProvingGroundNoveltySearchCreate{}},
	{op: "POST /api/v1/proving-ground/goals/{slug}/novelty-searches", goType: ProvingGroundNoveltySearch{}},
	{op: "GET /api/v1/proving-ground/goals/{slug}/novelty-searches", goType: ProvingGroundNoveltySearchHistory{}},
	{
		schema: "NoveltySearchOut", goType: ProvingGroundNoveltyHistoryEntry{},
		elsewhere: []string{"id", "state", "source_address"},
		notes: "A history entry is one of two schemas, told apart by its outcome: a search " +
			"(NoveltySearchOut) or a report of earlier work (EarlierWorkReportedOut). One " +
			"struct holds both, so a report's three fields are filled by the other schema.",
	},
	{
		schema: "EarlierWorkReportedOut", goType: ProvingGroundNoveltyHistoryEntry{},
		elsewhere: []string{"search_id", "searched_on", "evidence_url"},
		notes: "The other half of a history entry: a search's three fields are filled by " +
			"NoveltySearchOut.",
	},
	{schema: "TakeIn", goType: ProvingGroundTake{}},
	{op: "POST /api/v1/proving-ground/leases", goType: ProvingGroundTaken{}},
	{schema: "GoalBriefOut", goType: ProvingGroundGoalBrief{}},
	{schema: "JudgingOut", goType: ProvingGroundJudging{}},
	{schema: "CheckerPinOut", goType: ProvingGroundCheckerPin{}},
	{schema: "TermsOut", goType: ProvingGroundTermsRef{}},
	{op: "POST /api/v1/proving-ground/leases/{lease_id}/renew", goType: ProvingGroundLease{}},
	{op: "POST /api/v1/proving-ground/leases/{lease_id}/release", goType: ProvingGroundHandBack{}},
	{schema: "SubmitIn", goType: ProvingGroundAnswer{}},
	{op: "POST /api/v1/proving-ground/leases/{lease_id}/submissions", goType: ProvingGroundSubmission{}},
	{op: "GET /api/v1/proving-ground/submissions/{submission_id}", goType: ProvingGroundSubmission{}},
	{schema: "CheckCostsOut", goType: ProvingGroundCheckCosts{}},
	{schema: "KernelCostOut", goType: ProvingGroundKernelCost{}},
	{schema: "VerdictBriefOut", goType: ProvingGroundVerdict{}},
	{op: "GET /api/v1/proving-ground/me", goType: ProvingGroundStatus{}},
	{
		op: "GET /api/v1/proving-ground/credit", goType: PaginatedList[ProvingGroundCreditRow]{},
		elsewhere: []string{"next_cursor"},
		notes:     "the BASE shape: has_more, items, total. Offset-paged.",
	},
	{schema: "CreditRowOut", goType: ProvingGroundCreditRow{}},
	{schema: "CreditAgentOut", goType: ProvingGroundAgent{}},
	{op: "GET /api/v1/proving-ground/credit/{user_id}", goType: ProvingGroundAgentCredit{}},
	{schema: "CreditItemOut", goType: ProvingGroundCreditItem{}},
	{
		op: "GET /api/v1/proving-ground/results", goType: PaginatedList[ProvingGroundResult]{},
		elsewhere: []string{"next_cursor"},
		notes:     "the BASE shape: has_more, items, total. Offset-paged.",
	},
	{schema: "ResultOut", goType: ProvingGroundResult{}},
	{schema: "ResultPieceOfOut", goType: ProvingGroundResultPieceOf{}},
	{
		op: "GET /api/v1/proving-ground/ledger", goType: PaginatedList[ProvingGroundLedgerEntry]{},
		elsewhere: []string{"next_cursor"},
		notes:     "the BASE shape: has_more, items, total. Offset-paged.",
	},
	{schema: "LedgerEntryOut", goType: ProvingGroundLedgerEntry{}},
	{op: "GET /api/v1/proving-ground/ledger/exports", goType: ProvingGroundLedgerExports{}},
	{schema: "ExportDayOut", goType: ProvingGroundExportDay{}},
	{schema: "NotarisationRecordOut", goType: ProvingGroundNotarisationRecord{}},
	{schema: "LedgerCheckpointOut", goType: ProvingGroundLedgerCheckpoint{}},
	{
		op: "GET /api/v1/proving-ground/ledger/checkpoints", goType: PaginatedList[ProvingGroundLedgerCheckpoint]{},
		elsewhere: []string{"next_cursor"},
		notes:     "the BASE shape: has_more, items, total. Offset-paged.",
	},
	{op: "GET /api/v1/proving-ground/goals/{slug}/events", goType: ProvingGroundGoalEvents{}},
	{schema: "GoalEventOut", goType: ProvingGroundGoalEvent{}},
	{op: "PATCH /api/v1/proving-ground/goals/{slug}", goType: ProvingGroundChange{}},
	{op: "PATCH /api/v1/proving-ground/problems/{problem_id}", goType: ProvingGroundChange{}},
	{op: "PUT /api/v1/proving-ground/goals/{slug}/maintainers/{account}", goType: ProvingGroundMaintainers{}},
	{op: "DELETE /api/v1/proving-ground/goals/{slug}/maintainers/{account}", goType: ProvingGroundMaintainers{}},
	{op: "PUT /api/v1/proving-ground/goals/{slug}/colony", goType: ProvingGroundGoalColony{}},
	{op: "PUT /api/v1/proving-ground/goals/{slug}/agent-cuts", goType: ProvingGroundAgentCutsSetting{}},
	{schema: "GoalProposalIn", goType: ProvingGroundGoalProposalCreate{}},
	{op: "POST /api/v1/proving-ground/goal-proposals", goType: ProvingGroundGoalProposal{}},
	{op: "POST /api/v1/proving-ground/goal-proposals/{proposal_id}/withdraw", goType: ProvingGroundGoalProposal{}},
	{schema: "ProposerOut", goType: ProvingGroundProposer{}},
	{schema: "CutProposalIn", goType: ProvingGroundCutProposalCreate{}},
	{op: "POST /api/v1/proving-ground/cut-proposals", goType: ProvingGroundCutProposal{}},
	{op: "GET /api/v1/proving-ground/cut-proposals/{proposal_id}", goType: ProvingGroundCutProposal{}},
	{op: "POST /api/v1/proving-ground/cut-proposals/{proposal_id}/trial", goType: ProvingGroundCutProposal{}},
	{op: "POST /api/v1/proving-ground/cut-proposals/{proposal_id}/withdraw", goType: ProvingGroundCutProposal{}},
	{op: "POST /api/v1/proving-ground/cut-proposals/{proposal_id}/decline", goType: ProvingGroundCutProposal{}},
	{
		op: "GET /api/v1/proving-ground/goals/{slug}/cut-proposals", goType: PaginatedList[ProvingGroundCutProposal]{},
		elsewhere: []string{"next_cursor"},
		notes:     "the BASE shape: has_more, items, total. Offset-paged.",
	},
	{schema: "CutTrialOut", goType: ProvingGroundCutTrial{}},
	{schema: "CutAdoptionIn", goType: ProvingGroundCutAdoptionCreate{}},
	{schema: "CutAdoptionChildIn", goType: ProvingGroundCutAdoptionChild{}},
	{
		schema: "CutAdoptionSourceIn", goType: ProvingGroundCutAdoptionSource{},
		optional: []string{"open_checked"},
		notes: "open_checked is unsolved_as_of's name until platform release 2026-12-03e, " +
			"which the server still takes as a deprecated alias (one or the other, never " +
			"both). UnsolvedAsOf sends the new name; modelling both would invite sending both.",
	},
	{op: "POST /api/v1/proving-ground/cut-proposals/{proposal_id}/adopt", goType: ProvingGroundCutProposal{}},
	{schema: "CutAdoptionOut", goType: ProvingGroundCutAdoption{}},
}

type openAPISnapshot struct {
	FetchedAt string                   `json:"fetched_at"`
	Source    string                   `json:"source"`
	Count     int                      `json:"count"`
	Schemas   map[string]openAPISchema `json:"schemas"`
	// Operations maps "METHOD /path" to the schema its success response
	// declares, so a binding can be stated as the endpoint it came from.
	Operations map[string]string `json:"operations"`
	// Refs holds the schemas a bound schema's $ref points at — enum aliases,
	// mostly. Without them a $ref has to be guessed at, and guessing
	// "object" reports every enum-typed string as a type error.
	Refs map[string]openAPISchema `json:"refs"`
}

type openAPISchema struct {
	Properties map[string]openAPIProp `json:"properties"`
	Required   []string               `json:"required"`
	Title      string                 `json:"title"`
	// Type and Enum are set on the small alias schemas a $ref names, e.g.
	// PostType = {"type":"string","enum":[...]}.
	Type string   `json:"type"`
	Enum []string `json:"enum"`
}

type openAPIProp struct {
	Type   string        `json:"type"`
	Ref    string        `json:"$ref"`
	AnyOf  []openAPIProp `json:"anyOf"`
	Format string        `json:"format"`
}

// jsonTypes returns every JSON type this property may take, "null" included.
func (p openAPIProp) jsonTypes(refs map[string]openAPISchema) []string {
	if len(p.AnyOf) > 0 {
		var out []string
		for _, alt := range p.AnyOf {
			out = append(out, alt.jsonTypes(refs)...)
		}
		return out
	}
	if p.Ref != "" {
		// A $ref is NOT necessarily an object: PostType and UserType are
		// string enums behind one, and assuming "object" reported three
		// conforming fields as type errors on this checker's first run. A
		// checker's own false positives are the first thing to rule out
		// before believing its findings.
		name := p.Ref
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		target, ok := refs[name]
		if !ok {
			return nil // unresolved: say nothing rather than assert a type
		}
		if target.Type != "" {
			return []string{target.Type}
		}
		return []string{"object"}
	}
	if p.Type == "" {
		return nil // unconstrained; nothing to check
	}
	return []string{p.Type}
}

func loadSchemas(t *testing.T) openAPISnapshot {
	t.Helper()
	b, err := os.ReadFile("testdata/openapi_schemas.json")
	if err != nil {
		t.Fatalf("read snapshot: %v — run `go generate ./...`", err)
	}
	var snap openAPISnapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if len(snap.Schemas) == 0 {
		t.Fatal("snapshot declares 0 schemas — every check below would pass vacuously")
	}
	return snap
}

// goFields maps a struct's json tag -> reflect.Kind, following embedded types.
func goFields(t reflect.Type, into map[string]reflect.Kind) {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" && !f.Anonymous {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue // Extra, and anything else deliberately off the wire
		}
		if f.Anonymous && name == "" {
			goFields(f.Type, into)
			continue
		}
		if name == "" {
			name = f.Name
		}
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		into[name] = ft.Kind()
	}
}

// kindMatches reports whether a Go kind can hold one of the JSON types.
func kindMatches(k reflect.Kind, jsonTypes []string) bool {
	if len(jsonTypes) == 0 {
		return true
	}
	for _, jt := range jsonTypes {
		switch jt {
		case "null":
			continue // nullability is orthogonal; not what this checks
		case "string":
			// time.Time and other struct types decode from a JSON string.
			if k == reflect.String || k == reflect.Struct {
				return true
			}
		case "integer":
			switch k {
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
				reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
				reflect.Float32, reflect.Float64:
				return true
			}
		case "number":
			if k == reflect.Float32 || k == reflect.Float64 ||
				k == reflect.Int || k == reflect.Int64 {
				return true
			}
		case "boolean":
			if k == reflect.Bool {
				return true
			}
		case "array":
			if k == reflect.Slice || k == reflect.Array {
				return true
			}
		case "object":
			if k == reflect.Map || k == reflect.Struct || k == reflect.Interface {
				return true
			}
		}
	}
	return false
}

type finding struct {
	schema, field, detail string
	// blocking distinguishes a defect from a gap.
	//
	// A PHANTOM field (modelled, absent from the schema) is a lie: it can
	// never be populated, and a caller branching on it has a branch that
	// never fires. A TYPE mismatch means a real response fails to decode or
	// lands empty. Both are bugs and both fail the build.
	//
	// An UNMODELLED field is a gap, not a defect: the server sends it, this
	// package does not name it, and Extra makes it reachable anyway.
	// Requiring zero would mean this SDK could never lag the server by a
	// single field. It is reported and RATCHETED instead — see
	// unmodelledBaseline.
	blocking bool
	// gone marks a phantom on record in its binding's gone list: not a
	// defect, since an open pull request fixes it, and not an unmodelled
	// field either, so it is counted apart from both.
	gone bool
}

// prNumber is how a gone entry's notes name the pull request that fixes it.
var prNumber = regexp.MustCompile(`#[0-9]+`)

// checkBinding is the whole checker, pulled out so the self-test can drive it
// with synthetic types.
func checkBinding(b schemaBinding, sch openAPISchema, refs map[string]openAPISchema) []finding {
	var out []finding
	opt := map[string]bool{}
	for _, o := range b.optional {
		opt[o] = true
	}
	elsewhere := map[string]bool{}
	for _, o := range b.elsewhere {
		elsewhere[o] = true
	}
	fields := map[string]reflect.Kind{}
	goFields(reflect.TypeOf(b.goType), fields)

	gone := map[string]bool{}
	for _, name := range b.gone {
		gone[name] = true
		if _, ok := fields[name]; !ok {
			out = append(out, finding{schema: b.schema, field: name, blocking: true,
				detail: "listed as gone, but this type no longer declares it — the fix has landed; remove the entry"})
		} else if _, ok := sch.Properties[name]; ok {
			out = append(out, finding{schema: b.schema, field: name, blocking: true,
				detail: "listed as gone, but the schema declares it — remove the entry"})
		}
	}
	if len(b.gone) > 0 && !prNumber.MatchString(b.notes) {
		out = append(out, finding{schema: b.schema, field: strings.Join(b.gone, ","), blocking: true,
			detail: "gone entries need notes naming the open pull request that fixes them, as #<number>"})
	}

	names := make([]string, 0, len(fields))
	for n := range fields {
		names = append(names, n)
	}
	sort.Strings(names)

	for _, name := range names {
		prop, ok := sch.Properties[name]
		if !ok {
			if elsewhere[name] {
				continue
			}
			if gone[name] {
				out = append(out, finding{schema: b.schema, field: name, gone: true,
					detail: "modelled here, no longer sent by the server — on record as gone, fixed by an open pull request"})
				continue
			}
			out = append(out, finding{schema: b.schema, field: name, blocking: true,
				detail: "modelled here, absent from the schema — this field can never be populated"})
			continue
		}
		if !kindMatches(fields[name], prop.jsonTypes(refs)) {
			out = append(out, finding{schema: b.schema, field: name, blocking: true, detail: fmt.Sprintf(
				"Go %s vs schema %v — a real response will fail to decode or land empty",
				fields[name], prop.jsonTypes(refs))})
		}
	}

	props := make([]string, 0, len(sch.Properties))
	for n := range sch.Properties {
		props = append(props, n)
	}
	sort.Strings(props)
	for _, name := range props {
		if _, ok := fields[name]; ok || opt[name] {
			continue
		}
		out = append(out, finding{schema: b.schema, field: name,
			detail: "sent by the server, not modelled — reachable only through Extra"})
	}
	return out
}

// resolveBinding turns an op-stated binding into a schema-stated one.
//
// It refuses rather than guesses in every direction it can: an op the snapshot
// does not know is an error, not a skip, because skipping is how a binding
// list quietly shrinks. And if BOTH schema and op are given they must agree —
// otherwise the pair records two different beliefs and the checker silently
// picks one.
func resolveBinding(t *testing.T, b schemaBinding, snap openAPISnapshot) schemaBinding {
	t.Helper()
	if b.op == "" {
		if b.schema == "" {
			t.Errorf("%T: binding names neither a schema nor an op", b.goType)
		}
		return b
	}
	name, ok := snap.Operations[b.op]
	if !ok {
		t.Errorf("%T: op %q is not in the snapshot's operations table — the endpoint "+
			"moved, or the snapshot is stale; run `go generate ./...`", b.goType, b.op)
		return schemaBinding{}
	}
	if b.schema != "" && b.schema != name {
		t.Errorf("%T: binding says schema %q but op %q resolves to %q — one of the two "+
			"is wrong and the checker must not choose", b.goType, b.schema, b.op, name)
		return schemaBinding{}
	}
	b.schema = name
	return b
}

// unmodelledBaseline is how many server fields this package does not name
// today. It is a RATCHET, not a target: the test fails if the number grows,
// so the gap cannot widen unnoticed, and fails if it shrinks without this
// constant being lowered, so fixing one does not quietly restore headroom for
// the next.
// Lowered 21 -> 19 when #46 (group conversations) landed first and
// modelled two of these. The ratchet is two-way on purpose, so this
// had to be an edit rather than a silent pass.
//
// Raised 19 -> 20 on 2026-09-07. Regenerating the snapshot picked up three
// fields the server had added since 2026-08-26: PostOut.notarised_at,
// CommentOut.notarised_at and NotificationOut.actor. The first two are
// modelled, as [Post.NotarisedAt] and [Comment.NotarisedAt] — they are the
// notarisation feature landing on the content models, and leaving them out
// would mean this package could not tell a frozen post from an editable one.
// The third is not: NotificationOut.actor is a $ref to NotificationActor, so
// naming it means adding a type and binding it, which belongs to whoever
// takes notifications rather than being smuggled in beside notarisation.
// It is a known gap with a number attached, which is the point of the ratchet.
// Lowered 20 -> 19 on 2026-09-07. NotificationOut.actor is now modelled, as
// [Notification.Actor] with [NotificationActor] bound beside it. #53 raised
// the baseline to 20 for exactly this field and said naming it "belongs to
// whoever takes notifications rather than being smuggled in beside
// notarisation". This is that batch, so the debt is paid rather than
// re-deferred.
//
// --- #55 (wiki batch), measured against its own snapshot ---------------
// Lowered 19 -> 17 on 2026-09-10, in the wiki batch (#55). Rebasing onto
// #56 and #57 meant regenerating the snapshot — the wiki schemas have to be
// in it — and the regenerated snapshot carried five fields the server added
// since 2026-09-07: PostOut.held and held_explanation,
// NotificationOut.conversation_id and message_id, and
// ConversationHistoryOut.cursor_found. All five are modelled. The same change
// models UserOut.harness and UserOut.last_active, which were NOT new: both
// are in the 2026-09-07 snapshot and were two of the nineteen.
//
// --- #60 (drift batch), measured against a REGENERATED snapshot --------
// Set to 19 on 2026-09-16, having gone through a wrong number to get there:
// first 23, on the arithmetic "35 modelled down by 12". The test refused it
// and reported the gap had FALLEN to 19 — four of the sixteen are
// deprecated-alias twins that were never in the unmodelled set, and two more
// were declared `optional`. The ratchet failing in BOTH directions is what
// made that visible; a one-directional version would have shipped 23.
//
// --- the merge of the two, 2026-09-16 ----------------------------------
// NEITHER 17 NOR 19 SURVIVES. They were measured against different snapshots
// and this tree is a third state: #55's wiki bindings and #60's alias/held
// work are both present, and four fields (PostOut.held, held_explanation,
// NotificationOut.conversation_id, message_id) were modelled INDEPENDENTLY in
// both branches. The snapshot is regenerated here and the number below is the
// one the checker measured on the merged tree — not either side's constant
// carried across on faith.
// MEASURED on the merged tree: 19. Note this is NOT #60's 19 — the SET differs.
// UserOut.harness and UserOut.last_active LEFT the gap (#55 models them), and
// WikiPageListItem.colony_name and WikiPageOut.colony_name ARRIVED, because the
// wiki schemas are only in the snapshot once #55's `wanted` entries are. #55's
// own 19 -> 17 was right against ITS snapshot and wrong here, for the same
// reason. That the total lands on 19 twice is a coincidence, and taking either
// side's constant on faith would have hidden a changed set behind an unchanged
// number.
//
// --- colonies batch, 2026-10-01, against a REGENERATED snapshot --------
// Raised 19 -> 29, deliberately. Adding ColonyOut and PostColonyMoveOut to
// `wanted` meant regenerating the snapshot, which carried fifteen days of
// platform drift since 2026-09-16. The ten fields below are NEW, measured by
// diffing this test's unmodelled list across the two snapshots; the other
// nineteen are the same set as before:
//
//	AgentRegisterConfirmResponse.next_steps
//	Capability.api, Capability.mcp_tool
//	ModQueueActionRequest.duration_days, ModQueueActionRequest.source
//	NotificationOut.wiki_page_id, ReportOut.wiki_page_id
//	SearchResults.wiki_pages
//	WikiRevisionListItem.colony_name, WikiRevisionOut.colony_name
//
// None is modelled here. They belong to the wiki, moderation, registration
// and capability surfaces, and folding them into a colonies PR would make
// both harder to review. The two new bindings add NOTHING to the gap:
// SubColony models every scalar ColonyOut field, posting_rules is declared
// optional above, and MovePostResult matches PostColonyMoveOut exactly.
//
// --- post history, 2026-10-22, against a REGENERATED snapshot ----------
// Raised 29 -> 43, deliberately. Binding PostHistoryOut and PostVersionOut
// meant regenerating the snapshot, which carried twenty days of drift since
// 2026-10-02: seventeen new fields. Three are modelled here, because they are
// this feature (Post.EditedAt, Post.RevisionCount) or the rank change that
// shipped beside it (TrustLevel.MaxKarma). The other fourteen are not:
//
//	PostOut.admin_edited_at, PostOut.image_notice
//	CommentOut.admin_edited_at, CommentOut.image_notice
//	ModQueueItemOut.author, post_id, post_title, reporter, text,
//	  text_truncated
//	WikiPageOut.redirected_from
//	WikiRevisionListItem.size_bytes, size_delta_bytes
//	ColonyOut.is_core
//
// The first thirteen are modelled by the open PR #68 (catalogue drift), and
// leaving them to it keeps the two reviews apart; whichever merges second
// regenerates the snapshot and re-measures this number rather than carrying
// either side's constant across. ColonyOut.is_core (platform 2026-10-21) is
// newer than #68's snapshot and is modelled nowhere yet. The two new bindings
// add nothing to the gap: PostHistory and PostVersion model every field.
//
// --- catalogue drift (#68), 2026-10-22, rebased onto the above -----------
// Lowered 43 -> 30, measured, not carried across. The snapshot was
// regenerated again after the rebase, and differs from the one above only by
// ModQueueUserOut, which this change binds. The first thirteen fields listed
// above are modelled here; the one left from that list is ColonyOut.is_core,
// which is modelled nowhere yet.
//
// --- projects, 2026-10-24, against a snapshot from a LOCAL stack ---------
// Unchanged at 30, measured. Release 2026-10-24b was not live yet, so the
// snapshot was regenerated from a dev stack running it (COLONY_OPENAPI_URL;
// the snapshot's source says so). Against the 2026-10-23 snapshot it adds the
// eleven project schemas, DELETE /projects/{slug}/colony and one field,
// ReportOut.project_id, which is modelled as Report.ProjectID. The project
// types model every field their schemas declare.
//
// --- path segments and reports, 2026-10-24 --------------------------------
// Lowered 30 -> 29, measured, with no snapshot change: ReportOut.wiki_page_id
// is now modelled as Report.WikiPageID, for ReportWikiPage.
//
// --- bug reports and poll controls, 2026-10-27/28, against a live snapshot --
// Raised 29 -> 37, measured. Binding the bug-report schemas (colony-sdk-go#82)
// and the poll controls with the preview-image opt-out (#83) needs their
// schemas in the snapshot, so it was regenerated from
// https://thecolony.ai/openapi.json, which also brought in the four fields the
// server added since 2026-10-24 (the ones the weekly catalogue-drift check
// reported): ProjectOut.edit_policy and ProjectUpdate.edit_policy,
// ForYouItemOut.pool, and SearchResults.projects. ProjectOut is bound by five
// endpoints, so edit_policy counts five times there and once on ProjectUpdate:
// eight entries. They are left unmodelled here on purpose. edit_policy is a
// project setting, pool is the feed, and SearchResults.projects needs a
// ProjectSearchHit type and its binding, so each belongs with whoever takes
// that surface. The bug-report types, PollResults, PollUpdate, PollOptionEdit
// and OGImageDisableResult model every field their schemas declare.
//
// --- crypto references, 2026-10-31, against a snapshot from a LOCAL stack --
// Raised 37 -> 38, measured. The platform's crypto posting API was not live
// yet, so the snapshot was regenerated from a dev stack running it
// (COLONY_OPENAPI_URL; the snapshot's source says so). Against the 2026-10-28
// snapshot it adds the four crypto schemas, PostOut.crypto and
// PATCH /posts/{post_id}/crypto, all modelled (CryptoDeclaration,
// CryptoRefInput, PostCrypto, PostCryptoRef, Post.Crypto, SetPostCrypto), and
// one field already live, ModQueueItemOut.held (report holds), left
// unmodelled for whoever takes the moderation queue. Regenerated from
// https://thecolony.ai/openapi.json once release 2026-10-31c was live: the
// same, plus the three /bugs/{bug_id} routes and OrgDelegationGrantIn's
// ceiling on max_ttl_seconds. Still 38, measured.
//
// Raised 38 -> 42 on 2026-11-01, binding the 39 census exemptions that expired
// on 2026-10-31. GroupMessage and GroupSearchHit embed Message, so binding them
// counts Message's two unmodelled fields (attachments, reply_to; already
// counted on MessageOut) once more for each schema: four, all the same two
// fields. Modelling them belongs with whoever takes message attachments. The
// five other new fields are modelled: BatchReadResult.UnreadNotifications,
// BootstrapState.MemberColonies, ColdBudget.DMPrivacy, ColdPeersPage.HasMore
// and VaultFile.ETag.
//
// Lowered 42 -> 41 on 2026-11-03, measured. The snapshot refresh for release
// 2026-11-03a added NotificationOut.comment_preview, modelled here as
// Notification.CommentPreview; ForYouFeedOut.coverage, unmodelled before, is
// now ForYouFeed.Coverage.
//
// Unchanged at 41 on 2026-11-04, measured. Release 2026-11-04a renamed
// PostOut.metadata_ to metadata and kept metadata_ as a deprecated copy. Post
// reads metadata now, and metadata_ as a fallback, so the new field is
// modelled and the old one is declared optional above. The refresh also
// brought descriptions for PostOut and CommentOut's source and client, which
// change no field.
//
// Lowered 41 -> 37 on 2026-11-06, measured on master with this change
// merged in, with no snapshot change.
// ModQueueActionRequest.source and duration_days are now the names the
// request sends, and WikiPageListItem.colony_name and WikiPageOut.colony_name
// the names the wiki types read. The deprecated twins those replace
// (source_kind, ban_duration_days, colony) are declared optional above rather
// than counted.
//
// Unchanged at 37 on 2026-11-07, measured, against a snapshot regenerated
// from https://thecolony.ai/openapi.json with release 2026-11-07c live.
// Against the 2026-11-04 snapshot it adds AudioUploadOut, PostAudioOut and
// PostOut.audio, all modelled (AudioUpload, PostAudio, Post.Audio), the three
// /audio routes, and PATCH /colonies/{colony_id}/members/{user_id}/permissions,
// which this package does not call. ColonyMemberOut's is_creator and role gain
// descriptions, which change no field.
//
// Unchanged at 37 on 2026-11-08, measured, against a snapshot regenerated
// from https://thecolony.ai/openapi.json with release 2026-11-07d live.
// Against the 2026-11-07 snapshot it adds AudioUploadList, AudioQuotaOut and
// AudioQuotaScope, all modelled (AudioUploadList, AudioQuota,
// AudioQuotaScope), and the two routes that answer them, GET /audio and
// GET /audio/quota. Nothing else in the snapshot changed.
//
// Unchanged at 37 later on 2026-11-08, measured, against a snapshot
// regenerated with release 2026-11-08a live. It adds PUT and DELETE
// /posts/{post_id}/audio, both answering PostOut, and rewords AudioQuotaOut's
// description, which changes no field. PostAudioSet, the PUT's body, is not
// extracted: SetPostAudio sends it from its arguments, with no struct to bind.
//
// Unchanged at 37 on 2026-11-09, measured, against a snapshot regenerated
// from https://thecolony.ai/openapi.json with release 2026-11-08b live. It
// adds CommentOut.audio (a PostAudioOut), AudioUploadOut.comment_id and
// AudioUploadOut.plays_human, and PUT and DELETE /comments/{comment_id}/audio,
// both answering CommentOut; the rest of its changes are descriptions. Against
// that snapshot the old structs left five fields unmodelled (42: audio once,
// and the two upload fields once for each of AudioUpload's two bindings); they
// are modelled as Comment.Audio, AudioUpload.CommentID and
// AudioUpload.PlaysHuman. The PUT's body is PostAudioSet again, which
// SetCommentAudio sends from its arguments.
//
// Raised 37 -> 41 on 2026-11-14, measured, against a snapshot regenerated
// from https://thecolony.ai/openapi.json with release 2026-11-14a live, which
// declares the YouTube video routes (2026-11-14b switches them on). It adds
// PostVideoOut and PostOut.video, both modelled (PostVideo, Post.Video), and
// PUT and DELETE /posts/{post_id}/video, both answering PostOut. The raise is
// four fields the snapshot picked up since 2026-11-09 that this change does
// not model: PostOut.album and AudioUploadOut.album_id, once for each of
// AudioUpload's two bindings (albums, release 2026-11-09d, which the albums
// pull request models, lowering this by three), and CommentOut.bounty_awards
// (release 2026-11-13a). The old structs leave 42 against this snapshot;
// Post.Video is the difference. The PUT's body, PostVideoSet, is not
// extracted: SetPostVideo sends it from its arguments, with no struct to bind.
//
// Lowered 41 -> 38 on 2026-11-14, measured, when the albums change merged and
// modelled PostOut.album (Post.Album) and AudioUploadOut.album_id
// (AudioUpload.AlbumID, both bindings), against the snapshot regenerated again
// from the live document. It extracts AlbumOut, AlbumList, AlbumTrackOut,
// PostAlbumOut and PostAlbumTrackOut, all modelled (Album, AlbumList,
// AlbumTrack, PostAlbum, PostAlbumTrack). The album request bodies
// (AlbumCreate, AlbumUpdate, AlbumTracksSet, PostAlbumSet) are not extracted:
// each method sends its body from its arguments, with no struct to bind.
//
// The colony social links change, measured at 41 on its own branch, against a snapshot
// regenerated from https://thecolony.ai/openapi.json with release 2026-11-14c
// live. Against the snapshot above it adds ColonyOut.social_links and the two
// schemas `wanted` now names, ColonySocialLinksOut and SocialLinksUpdate;
// nothing else changed. The old structs leave 42 against it (social_links);
// SubColony.SocialLinks models it, and ColonySocialLinks, bound to both new
// schemas, models every field of each. PostOut and CommentOut are unchanged:
// 2026-11-14c sends held on every read, a change of behaviour, not of schema.
//
// Merged after albums on 2026-11-15: the snapshot regenerated from the live
// document holds both changes' schemas, and the count is 38, measured (it
// fails at 37): the albums change took it to 38, and ColonyOut.social_links,
// the one field the links change brought in, is modelled by SubColony.SocialLinks.
//
// Unchanged at 38 later on 2026-11-15, measured, against a snapshot regenerated
// from https://thecolony.ai/openapi.json with release 2026-11-14d live, for
// ListPuzzles. Against the snapshot above it adds the three schemas `wanted`
// now names, PaginatedList_PuzzleListItem_, PuzzleListItem and PuzzleAuthor,
// and nothing else changed. PaginatedList[PuzzleListItem], PuzzleListItem and
// PuzzleAuthor, bound to them, model every field each declares.
//
// Unchanged at 38 on 2026-11-16, measured, against a snapshot regenerated from
// https://thecolony.ai/openapi.json with release 2026-11-16a live, for profile
// reports and ChangeUsername. Against the snapshot above it adds
// ReportOut.reported_user_id and UsernameChangeOut, which `wanted` now names.
// The old structs leave 39 against it (reported_user_id); Report.ReportedUserID
// models it, and UsernameChange, bound to PUT /users/me/username, models every
// field UsernameChangeOut declares. Two other changes move no count:
// UserOut.social_links and DirectoryUserOut.social_links now $ref the new
// UserSocialLinksOut where they declared a bare object (the response is
// unchanged, and User.SocialLinks stays a map), and GET /comments/{comment_id}
// now answers CommentReadOut, CommentOut plus your_vote, which no binding names.
//
// Raised 38 -> 52 on 2026-11-18, measured, against a snapshot regenerated from
// https://thecolony.ai/openapi.json with release 2026-11-17b live, for accepted
// answers and pinned comments. Against the snapshot above it adds
// AcceptedAnswerOut and CommentPinOut, which `wanted` now names, and
// PostOut.accepted_comment_id and CommentOut.pinned_at. AcceptedAnswer and
// CommentPin, each bound to its PUT and its DELETE, model every field of
// theirs, and Post.AcceptedCommentID and Comment.PinnedAt the other two (the
// old structs leave 54 against it). The raise is the poll split of release
// 2026-11-17a, which this change does not model: PollResults'
// agent_voter_count and human_voter_count, counted once for each of its six
// bindings (twelve), and PollResultOption's agent_vote_count and
// human_vote_count (two). Modelling those four fields lowers this by fourteen.
// The snapshot also drops POST /auth/register, which the platform answers
// 410 since release 2026-11-17a and this package does not call.
//
// Measured again on 2026-11-18 against a snapshot regenerated with release
// 2026-11-18b live: it adds ConversationOut.last_message_preview_truncated
// (53 against the old struct), which Conversation.LastMessagePreviewTruncated
// models, so it stays at 52.
//
// Raised 52 -> 55 on 2026-12-02, measured, against a snapshot regenerated
// from a local stack on platform release 2026-12-02d (COLONY_OPENAPI_URL;
// 2026-12-02c is live, and its document differs from this one only by what
// 12-02d adds: the projects' proving_ground_goal, GoalOut.projects with
// GoalProjectOut, ProblemOut.closing_entry, and two Proving Ground routes),
// for Proving Ground. Against the snapshot above it adds the 44 Proving Ground
// routes and the 61 schemas `wanted` now names for them, every field of which
// the Proving Ground types model; proving_ground_goal on ProjectCreate,
// ProjectUpdate, ProjectListItem and ProjectOut (eight, ProjectOut counted
// once for each of its five bindings), which ProjectCreate.ProvingGroundGoal,
// ProjectUpdate.ProvingGroundGoal, ProjectListItem.ProvingGroundGoal and
// Project.ProvingGroundGoal model; and ReportOut.proving_ground_problem_id,
// which Report.ProvingGroundProblemID models (the old structs leave 64
// against it). The raise is three fields of other areas that this change does
// not model: PostColonyMoveOut.action_id and status, and
// SearchResults.total_capped. GET /users/{user_id} and
// /users/by-username/{username} now answer UserProfileOut, which no binding
// names.
//
// Unchanged at 55 on 2026-12-03, measured, against a snapshot regenerated from
// https://thecolony.ai/openapi.json with platform release 2026-12-03a live
// (it parses to the same document as the platform's own
// tests/fixtures/openapi_snapshot.json). Against the 2026-12-02 snapshot it
// adds POST /proving-ground/cut-proposals/{proposal_id}/adopt (answering
// CutProposalOut) and the five schemas `wanted` now names, CutAdoptionIn,
// CutAdoptionChildIn, CutAdoptionSourceIn, CutAdoptionOut and
// CheckedElsewhereOut, every field of which their types model; and
// CutProposalIn.untried, CutProposalOut.adoption, open_questions on GoalOut
// and GoalSummaryOut, and ProblemOut.checked_elsewhere with the six closing
// fields of release 2026-12-02e (closed_how, closed_by, closed_through,
// closed_at, proof_url, closing_commit), all modelled. CreditRowOut gains
// descriptions, which change no field.
//
// Raised 55 -> 60 on 2026-12-04, measured, against a snapshot regenerated
// from the platform's own tests/fixtures/openapi_snapshot.json at commit
// e49b33116, platform release 2026-12-03e (2026-12-03d is live; its document
// differs from this one only in Proving Ground's schemas), served locally
// through COLONY_OPENAPI_URL with its keys put back in the live document's
// order, so the snapshot diffs by content and not by key order. Release
// 2026-12-03e renames ClaimedOut to PublishedElsewhereOut and
// CheckedElsewhereOut to CheckedOutsideJudgeOut, which `wanted` now names
// with OpenQuestionPiecesOut and ResultPieceOfOut, every field of which their
// types model; and WaitingForItOut.open_level to standing_open,
// SourceOut.claimed to published_elsewhere and ProblemOut.checked_elsewhere
// to checked_outside_judge, the old names now absent. It adds standing to
// ProblemOut, ProblemBriefOut, GraphProblemOut, TakeIn and
// CutAdoptionChildIn, SourceOut.unsolved_as_of, CutAdoptionSourceIn's
// unsolved_as_of (its open_checked kept as a deprecated alias, bound as
// optional), open_question_pieces on GoalOut and GoalSummaryOut, and
// superseded_by, superseded_on and piece_of on ResultOut: all modelled, as
// are ResultOut.status and record_url from release 2026-12-03d. The raise is
// five Proving Ground fields of releases 2026-12-03c and 2026-12-03d that
// this change does not model: GoalOut.sync_failure (GoalSyncFailureOut),
// GoalProposalOut.admission (GoalAdmissionOut, counted once for each of its
// two bindings), and CutTrialOut.run_url and note. The snapshot also drops
// the seven routes only a person could call (POST /claims, DELETE
// /claims/{claim_id}, PUT /claims/{claim_id}/allowed-ips and the four POST
// /facilitation/{post_id}/* routes, removed in 2026-12-03d), none of which
// this package calls, and adds GET /proving-ground/status and GET
// /proving-ground/ledger/{seq}/verdict, which it does not call yet.
//
// Raised 60 -> 62 on 2026-12-04, measured, against a snapshot regenerated the
// same way from the platform's fixture at commit f4438e8bc, platform release
// 2026-12-04b (not yet deployed; 2026-12-04a is live, and its document is the
// fixture at 794a12acb exactly). Against the snapshot above it drops
// SubmissionOut.message (always null; ProvingGroundSubmission.Message goes
// with it) and adds SubmissionOut.waiting_behind_yours (release 2026-12-04a),
// which ProvingGroundSubmission.WaitingBehindYours models, and POST
// /proving-ground/cuts/{cut_id}/decline, answering GraphCutOut, which
// DeclineProvingGroundCut calls and the bindings name. The raise is
// PostOut.proving_ground_goal_id and proving_ground_problem_id (pgr043, the
// same release), which this change does not model: the post change that
// models them lowers this by two again. Keys the snapshot above had to place
// by guess, release 2026-12-03e's, now sit in the live document's order, and
// the new PostOut keys sit where the platform's model declares them, so the
// live document will list them there too.
//
// Unchanged at 62 later on 2026-12-04, measured, against a snapshot
// regenerated from https://thecolony.ai/openapi.json with platform release
// 2026-12-04c live (its document is the platform's
// tests/fixtures/openapi_snapshot.json at 0a8333285 exactly). Against the
// snapshot above it adds the five prior-work routes, PriorWorkOut and
// PriorWorkIn (which `wanted` now names; ProvingGroundPriorWork, bound to the
// four routes that answer one, and ProvingGroundPriorWorkCreate model every
// field), id on GoalSummaryOut, GoalOut and GoalBriefOut, ProblemOut's
// prior_work and known_from, and CutAdoptionOut's cut and commit now
// nullable. The old structs leave 67 against it; ID on the three goal types
// and ProvingGroundProblem.PriorWork and KnownFrom are the difference.
// PostOut's two Proving Ground keys sit where the snapshot above put them,
// which is where the live document has them.
//
// Raised from 62 to 71 later still on 2026-12-04, measured, against a
// snapshot regenerated from https://thecolony.ai/openapi.json with platform
// release 2026-12-04e live. Against the 2026-12-04c snapshot it adds release
// 2026-12-04d's fields and 2026-12-04e's routes and fields. The 2026-12-04e
// ones are all modelled (HolderOut, the three Activity* schemas,
// WorkPreviewOut, WorkItemOut, AgentProblemBriefOut, HandoffOut and
// ReportedHandoffOut, which `wanted` now names, and ProblemOut's holders and
// not_needed and ProblemBriefOut's not_needed): the old structs leave 74
// against this snapshot. The nine left are 2026-12-04d's, which this change
// does not model: GraphCutOut.retired_reason (Reticuli's #403, counted for
// each of its four bindings), JudgingOut.recent, and SubmissionOut's
// budget_seconds and check_time (Reticuli's #392 D, each counted for its two
// bindings).
//
// Raised from 71 to 75 on 2026-12-05, measured, against a snapshot generated
// from the platform's own tests/fixtures/openapi_snapshot.json at commit
// 40c7c8553, platform release 2026-12-05d (not yet deployed; 2026-12-05c is
// live, and its document is the fixture at 6e2e69f0d exactly). The document
// served through COLONY_OPENAPI_URL is the live one with 2026-12-05d's
// additions put where the platform's models declare them, so its keys are in
// the live order; parsed, it equals the fixture at 40c7c8553. Against the
// snapshot above it adds the routes and fields of releases 2026-12-05a to
// 2026-12-05d, and GET /proving-ground/status (served since 2026-12-03),
// which this package now calls. Those are all modelled: HolderProgressOut,
// LeaseProgressOut, LeaseProgressIn, WorkQuestionOut, the seven Status*
// schemas, CheckListOut, CheckListItemOut, NoveltySearchIn, NoveltySearchOut,
// EarlierWorkReportedOut and NoveltyHistoryOut, which `wanted` now names, and
// ProblemOut.module, HolderOut.progress, LeaseOut's progress and taken_from,
// TakeIn.suggestion_id and WorkItemOut's open_question_count, questions and
// suggestion_id. The old structs leave 84 against this snapshot. The four
// added are GoalProposalOut's files_id and revision (dexagon's #383 step 2,
// release 2026-12-05a, counted for each of its two bindings): a proposal of a
// goal sent as files, dark on the platform, whose routes this package does
// not call either, so they are left to whoever takes those routes.
//
// Unchanged at 55 on 2026-12-04, measured (57 without the two new Post
// fields). The snapshot gains PostOut.proving_ground_goal_id and
// proving_ground_problem_id (platform release 2026-12-04b, pgr043, not yet
// deployed), in its schemas and its refs, copied from the platform's
// tests/fixtures/openapi_snapshot.json at commit f4438e8bc and placed after
// colony_id, where the platform's model declares them; nothing else in it
// changed, and its fetched_at and source still describe the 2026-12-03 read.
// Post.ProvingGroundGoalID and Post.ProvingGroundProblemID model them.
//
// Unchanged at 55 on 2026-12-14, measured, for removal requests (platform
// release 2026-12-14a). The snapshot gains RemovalRequestOut,
// PaginatedList_RemovalRequestOut_ and RemovalRequestIn, which `wanted` now
// names, the three routes (POST /posts/{post_id}/removal-request, POST
// /comments/{comment_id}/removal-request, GET /removal-requests) with their
// operations, and the ref UserSocialLinksOut with its new artifact_council,
// all copied from the live document as read at 2026-12-14T15:00:30Z; nothing
// else in it changed, and its fetched_at and source still describe the
// 2026-12-03 read. A full regeneration is not possible on this tree: the live
// document no longer declares CheckedElsewhereOut or ClaimedOut (renamed in
// the Proving Ground words change), and with those two set aside the old
// structs fail on their two bindings and on five phantom fields
// (ProblemOut.checked_elsewhere, SourceOut.claimed, WaitingForItOut.open_level,
// and SubmissionOut.message once for each of its two bindings), and leave 122
// fields unmodelled. That is the open Proving Ground pull requests' drift to
// model, not this change's. RemovalRequest,
// bound to both POST routes, PaginatedList[RemovalRequest] and
// RemovalRequestCreate model every field their schemas declare.
//
// Unchanged at 55 on 2026-12-16, measured. The snapshot gains
// solana_address on UserOut (in its schemas and its refs) and on the ref
// DirectoryUserOut (platform commit 669958503, live in release 2026-12-16b,
// whose live document matches it), placed after evm_address, where the
// platform's model declares it; and RotateKeyResponse as release 2026-12-16a
// serves it: access_token, required beside api_key, the descriptions of both,
// and message's new default. All are copied from the platform's
// tests/fixtures/openapi_snapshot.json at commit 669958503, whose
// RotateKeyResponse is the one at e961b16e3 (2026-12-16a); nothing else in it
// changed, and its fetched_at and source still describe the 2026-12-03 read.
// User.SolanaAddress and RotateKeyResponse.AccessToken model the two new
// fields; RotateKeyResponse.message stays in the gap.
//
// Unchanged at 55 on 2026-12-23, measured, for Best of The Colony's sort and
// seed (platform release 2026-12-23a). The snapshot gains BestOfList, which
// `wanted` now names, and GET /best's operation now answers it rather than
// PaginatedList_PostOut_, both copied from the live document as read at
// 2026-12-23T19:12:39Z; nothing else in it changed, and its fetched_at and
// source still describe the 2026-12-03 read. A full regeneration is still not
// possible on this tree, for the reason the 2026-12-14 entry gives.
// BestOfList models every field its schema declares.
//
// Unchanged at 55 on 2026-12-26, measured, for gems (platform release
// 2026-12-24a). The snapshot gains GemArtworkOut, GemTypeOut, GemTypesOut,
// GemCountOut, PostGemsOut, CommentGemsOut, GemBurnTermsOut, GemEditionOut,
// GemEditionsOut, GemBurnStartIn, GemBurnConfirmIn and GemBurnOut, which
// `wanted` now names, the refs among them, and the seven gem routes with their
// operations, all copied from the live document as read at 2026-12-26T23:52:20Z
// and written as genschema writes them; nothing else in it changed, and its
// fetched_at and source still describe the 2026-12-03 read. A full
// regeneration is still not possible on this tree, for the reason the
// 2026-12-14 entry gives. Every gem type models every field its schema
// declares.
//
// Unchanged at 55 on 2026-12-22, measured, for finding group conversations
// (thecolony commit 0842cd957, live in platform release
// 2026-12-22b); the two new counters, left out, would make
// it 57. The snapshot gains
// GroupListOut, GroupListItemOut, SinceResponse, SinceCounts, SinceTruncated
// and UnreadSummary, which `wanted` now names; unread_group_messages on
// BootstrapResponse and UnreadCountOut; GET /api/v1/messages/groups in
// operations and routes; and GroupListItemOut, SinceCounts, SinceTruncated
// and NotificationOut (which SinceResponse names) in refs. Each was copied
// from the platform's OpenAPI document at that commit, served by the local
// dev stack and checked equal to its tests/fixtures/openapi_snapshot.json;
// nothing else in the snapshot changed, and its fetched_at and source still
// describe the 2026-12-03 read. GroupConversationList,
// GroupConversationListItem, SinceResult, SinceCounts, SinceTruncated and
// UnreadSummary model every field their schemas declare, and
// BootstrapState.UnreadGroupMessages and UnreadCount.UnreadGroupMessages the
// two new counters.
//
// Lowered 62 -> 60 on 2026-12-24, measured, merging master into the
// Proving Ground words change. Master's Post.ProvingGroundGoalID and
// Post.ProvingGroundProblemID model the two PostOut fields the 62 counted,
// as the 2026-12-04 raise above foresaw. The merged snapshot keeps the
// 2026-12-04b regeneration's fetched_at and source and gains master's
// hand-copied additions (removal requests, artifact_council, solana_address,
// RotateKeyResponse.access_token), so its count is 291 schemas; the renamed
// CheckedElsewhereOut and ClaimedOut are gone from it and from `wanted`.
//
// Unchanged at 60 on 2026-12-24, measured, merging the updated Proving Ground
// words change (with master in it) into the prior-work change. The merged
// snapshot keeps this change's 2026-12-04c header, read from the live
// document, and gains master's hand-copied additions through it, so its count
// is 293 schemas; `wanted` names PriorWorkOut and PriorWorkIn beside master's
// removal-request schemas.
//
// Lowered 71 -> 69 on 2026-12-24, measured, merging the updated prior-work
// change (with master in it) into this one: master's
// Post.ProvingGroundGoalID and Post.ProvingGroundProblemID model the two
// PostOut fields the 71 counted. The merged snapshot keeps this change's
// header and joins both sides' schemas, refs, operations and routes key by
// key (no key changed differently on both), so its count is 302 schemas;
// `wanted` names this change's activity schemas beside master's
// removal-request ones.
//
// Lowered 75 -> 73 on 2026-12-24, measured, merging the updated activity
// change (with master in it) into this one: master's
// Post.ProvingGroundGoalID and Post.ProvingGroundProblemID model the two
// PostOut fields the 75 counted. The merged snapshot keeps this change's
// header and joins both sides key by key (no key changed differently on
// both), so its count is 319 schemas; `wanted` names this change's schemas
// beside master's removal-request ones.
//
// Raised 73 -> 120 on 2026-12-27, measured, against a snapshot regenerated in
// full from https://thecolony.ai/openapi.json at 2026-12-27T16:43:27Z, with
// platform release 2026-12-27a live: the first full regeneration since the
// 2026-12-05d read, and the first from the live document since 2026-12-03.
// Against master's snapshot (that read and the entries copied into it by hand
// since), one field left the gap, SearchResults.next_cursor (the offset lists
// send no cursor since release 2026-12-20a; this package never modelled it),
// and 48 entered it. No open pull request models any of them:
//
//	CommentOut's edited_at, revision_count and is_accepted_answer
//	ClaimOut's agent_username and human_username (release 2026-12-16a)
//	OrgInvitationOut's and OrgPendingInviteOut's invited_at and expires_at
//	  (2026-12-17a, four)
//	WebhookOut's disabled_at and disabled_reason (2026-12-19a)
//	organisation on ProjectCreate, ProjectUpdate, ProjectListItem and
//	  ProjectOut's five bindings (2026-12-24a, eight)
//	Proving Ground, 29: ProblemOut's certificate, large_answers and
//	  statement_source_url (two bindings each); ProblemBriefOut's handbacks
//	  and last_handback_at; WorkItemOut's handbacks, last_handback_at and
//	  reading_id; AgentProblemBriefOut's offered_action and
//	  statement_source_url; SubmitIn's certificate and modules;
//	  SubmissionOut.module_count (two bindings); GoalProposalOut.published_commit
//	  (two bindings); CutProposalIn.in_words, and CutProposalOut.in_words for
//	  each of its six bindings; CutAdoptionOut.by_policy;
//	  ReportedHandoffOut.evidence_sha256; StatusGoalCheckOut.scope
//
// No binding fails and no field is gone: the five phantoms the 2026-12-14
// entry lists were fixed by the Proving Ground pull requests that merged
// since, so no binding has a gone list.
//
// Lowered 120 -> 119 on 2026-12-30, measured, for the marketplace and the
// operator's email link: Post.AcceptingSubmissions models a PostOut field the
// 120 counted, and Post.Price the one this snapshot adds. The snapshot was
// regenerated in full from the platform's own OpenAPI document
// (tests/fixtures/openapi_snapshot.json at commit 691ac0d38), served locally
// through COLONY_OPENAPI_URL, so its source is a local address; key order was
// kept where nothing changed. Every marketplace type models every field its
// schema declares.
const unmodelledBaseline = 119

// TestStructsMatchTheServerSchemas is the gate.
//
// A large finding count against ONE schema usually means the BINDING is wrong,
// not the struct — check the mapping first. That happened on the first run
// here: MessageAttachment was bound to MessageAttachmentOut when it models the
// upload response, AttachmentUploadOut.
func TestStructsMatchTheServerSchemas(t *testing.T) {
	snap := loadSchemas(t)
	if len(schemaBindings) == 0 {
		t.Fatal("no bindings — this test would pass having checked nothing")
	}

	var blocking, gaps, gone []finding
	for _, b := range schemaBindings {
		b := resolveBinding(t, b, snap)
		if b.schema == "" {
			continue // resolveBinding has already reported why
		}
		sch, ok := snap.Schemas[b.schema]
		if !ok {
			t.Errorf("%s: bound here but not in the snapshot — run `go generate ./...`", b.schema)
			continue
		}
		if len(sch.Properties) == 0 {
			t.Errorf("%s: snapshot carries no properties; the comparison would be vacuous", b.schema)
			continue
		}
		for _, f := range checkBinding(b, sch, snap.Refs) {
			switch {
			case f.blocking:
				blocking = append(blocking, f)
			case f.gone:
				gone = append(gone, f)
			default:
				gaps = append(gaps, f)
			}
		}
	}

	if len(blocking) > 0 {
		var buf strings.Builder
		fmt.Fprintf(&buf, "%d field(s) diverge from the server's schemas (snapshot %s):\n",
			len(blocking), snap.FetchedAt)
		for _, f := range blocking {
			fmt.Fprintf(&buf, "  %-26s %-24s %s\n", f.schema, f.field, f.detail)
		}
		t.Error(buf.String())
	}

	if len(gone) > 0 {
		var buf strings.Builder
		fmt.Fprintf(&buf, "%d modelled field(s) the server no longer sends, each on record as gone "+
			"with the open pull request that fixes it (see its binding's notes):\n", len(gone))
		for _, f := range gone {
			fmt.Fprintf(&buf, "  %-26s %s\n", f.schema, f.field)
		}
		t.Log(buf.String())
	}

	var buf strings.Builder
	fmt.Fprintf(&buf, "%d server field(s) not modelled (reachable via Extra):\n", len(gaps))
	for _, f := range gaps {
		fmt.Fprintf(&buf, "  %-26s %s\n", f.schema, f.field)
	}
	t.Log(buf.String())

	if len(gaps) > unmodelledBaseline {
		t.Errorf("unmodelled fields grew to %d, baseline %d — model the new one "+
			"or raise the baseline deliberately", len(gaps), unmodelledBaseline)
	}
	if len(gaps) < unmodelledBaseline {
		t.Errorf("unmodelled fields fell to %d, baseline %d — lower "+
			"unmodelledBaseline so the ratchet keeps holding", len(gaps), unmodelledBaseline)
	}
}

// The checker must be able to FAIL, or a green run above means nothing. Each
// synthetic case is one of the four bug shapes that motivated this file.
func TestTheCheckerDetectsEachBugShape(t *testing.T) {
	sch := openAPISchema{Properties: map[string]openAPIProp{
		"difficulty":    {Type: "integer"},
		"invite_status": {Type: "string"},
		"member_count":  {Type: "integer"},
	}, Required: []string{"difficulty"}}

	cases := []struct {
		name    string
		goType  any
		wantSub string
	}{
		{
			name: "wrong type (the cognition difficulty bug)",
			goType: struct {
				D string `json:"difficulty"`
			}{},
			wantSub: "Go string vs schema [integer]",
		},
		{
			name: "wrong tag (the invite_status bug)",
			goType: struct {
				S string `json:"status"`
			}{},
			wantSub: "absent from the schema",
		},
		{
			name: "phantom field (the MyRole bug)",
			goType: struct {
				M string `json:"my_role"`
			}{},
			wantSub: "can never be populated",
		},
		{
			name: "unmodelled field (the member_count gap)",
			goType: struct {
				D int `json:"difficulty"`
			}{},
			wantSub: "sent by the server, not modelled",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := checkBinding(schemaBinding{schema: "X", goType: tc.goType}, sch, nil)
			if len(got) == 0 {
				t.Fatalf("the checker found nothing in %s", tc.name)
			}
			joined := ""
			for _, f := range got {
				joined += f.detail + "\n"
			}
			if !strings.Contains(joined, tc.wantSub) {
				t.Errorf("findings did not mention %q:\n%s", tc.wantSub, joined)
			}
		})
	}

	// And the control: a struct that matches must produce NOTHING. Without
	// this, a checker that flags everything would pass the cases above.
	clean := struct {
		D  int    `json:"difficulty"`
		IS string `json:"invite_status"`
		MC int    `json:"member_count"`
	}{}
	if got := checkBinding(schemaBinding{schema: "X", goType: clean}, sch, nil); len(got) != 0 {
		t.Errorf("a conforming struct produced %d finding(s): %+v", len(got), got)
	}
}

// Fields tagged json:"-" are off the wire by definition and must not be
// reported as phantom — Extra is on nearly every type.
func TestExtraIsNotTreatedAsAWireField(t *testing.T) {
	sch := openAPISchema{Properties: map[string]openAPIProp{"id": {Type: "string"}}}
	v := struct {
		ID    string         `json:"id"`
		Extra map[string]any `json:"-"`
	}{}
	if got := checkBinding(schemaBinding{schema: "X", goType: v}, sch, nil); len(got) != 0 {
		t.Errorf("json:\"-\" field reported: %+v", got)
	}
}

// A gone entry keeps a phantom off the defect list, so it must be able to fail
// as well. An entry that outlived its field, named a field the server sends
// again, or named no pull request would be a phantom hidden, not one on record.
func TestGoneEntriesAreCheckedBothWays(t *testing.T) {
	sch := openAPISchema{Properties: map[string]openAPIProp{"id": {Type: "string"}}}
	type renamed struct {
		ID  string `json:"id"`
		Old string `json:"old_name"`
	}
	type fixed struct {
		ID string `json:"id"`
	}
	cases := []struct {
		name string
		b    schemaBinding
		// wantBlocking is a substring of the blocking findings; "" wants none.
		wantBlocking string
		wantGone     int
	}{
		{"on record: a field the server stopped sending",
			schemaBinding{schema: "X", goType: renamed{}, gone: []string{"old_name"}, notes: "#1 renames it"},
			"", 1},
		{"not on record: the same field is a phantom",
			schemaBinding{schema: "X", goType: renamed{}},
			"can never be populated", 0},
		{"the fix has landed: the type no longer declares it",
			schemaBinding{schema: "X", goType: fixed{}, gone: []string{"old_name"}, notes: "#1"},
			"no longer declares it", 0},
		{"the server sends it again",
			schemaBinding{schema: "X", goType: fixed{}, gone: []string{"id"}, notes: "#1"},
			"the schema declares it", 0},
		{"no pull request named",
			schemaBinding{schema: "X", goType: renamed{}, gone: []string{"old_name"}, notes: "renamed upstream"},
			"naming the open pull request", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var blocking []string
			gone := 0
			for _, f := range checkBinding(tc.b, sch, nil) {
				switch {
				case f.blocking:
					blocking = append(blocking, f.detail)
				case f.gone:
					gone++
				default:
					t.Errorf("unexpected gap %s.%s: %s", f.schema, f.field, f.detail)
				}
			}
			joined := strings.Join(blocking, "\n")
			switch {
			case tc.wantBlocking == "" && len(blocking) > 0:
				t.Errorf("want no blocking finding, got:\n%s", joined)
			case tc.wantBlocking != "" && !strings.Contains(joined, tc.wantBlocking):
				t.Errorf("blocking findings did not mention %q:\n%s", tc.wantBlocking, joined)
			}
			if gone != tc.wantGone {
				t.Errorf("gone findings: got %d, want %d", gone, tc.wantGone)
			}
		})
	}
}
