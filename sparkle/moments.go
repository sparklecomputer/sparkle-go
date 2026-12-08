package sparkle

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Above the 90 seconds the API gives one evaluation.
const evaluateTimeout = 100 * time.Second

// CustomMomentStatus is whether a custom moment runs.
type CustomMomentStatus string

// The custom moment statuses.
const (
	// CustomMomentDraft lasts until it is first made live.
	CustomMomentDraft    CustomMomentStatus = "draft"
	CustomMomentLive     CustomMomentStatus = "live"
	CustomMomentDisabled CustomMomentStatus = "disabled"
)

// Timing is how long a custom moment waits before it goes out.
type Timing string

// The timing profiles.
const (
	// TimingAct waits for the exchange to land.
	TimingAct Timing = "act"
	// TimingAnswer goes while a question still hangs.
	TimingAnswer Timing = "answer"
	// TimingIdeas lets one moment serve a brainstorm.
	TimingIdeas Timing = "ideas"
)

// Color is the color a custom moment is shown in.
type Color string

// The colors.
const (
	ColorViolet Color = "violet"
	ColorBlue   Color = "blue"
	ColorTeal   Color = "teal"
	ColorGreen  Color = "green"
	ColorYellow Color = "yellow"
	ColorOrange Color = "orange"
	ColorRed    Color = "red"
	ColorPink   Color = "pink"
	ColorGray   Color = "gray"
)

// MomentExamples are lines a custom moment should and should not fire on, up to 10 of each.
type MomentExamples struct {
	Fire []string `json:"fire,omitzero"`
	Skip []string `json:"skip,omitzero"`
}

// CustomMoment is a moment type written in plain English, as of its newest version.
type CustomMoment struct {
	ID string `json:"id"`
	// Name is the kind its moments carry.
	Name          string             `json:"name"`
	Label         string             `json:"label"`
	Color         Color              `json:"color"`
	When          string             `json:"when"`
	NotWhen       string             `json:"not_when"`
	Examples      MomentExamples     `json:"examples"`
	Timing        Timing             `json:"timing"`
	MinConfidence float64            `json:"min_confidence"`
	Status        CustomMomentStatus `json:"status"`
	// Version is 1, plus one for each edit made once it has a LiveVersion. Label and Color make none.
	Version int `json:"version"`
	// LiveVersion is what conversations run while Status is live; nil until it first goes live.
	LiveVersion *int `json:"live_version"`
	// ShadowVersion runs beside LiveVersion, its moments stored and never sent; nil when none does.
	ShadowVersion *int      `json:"shadow_version"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// CreateCustomMomentParams defines a custom moment.
type CreateCustomMomentParams struct {
	// Name is the kind its moments will carry: snake_case, unique in the organization and not a built-in
	// kind. It can't change later.
	Name string `json:"name"`
	// When says when it fires, in plain English.
	When string `json:"when"`
	// NotWhen says when it does not fire, though it might look like it should.
	NotWhen  string          `json:"not_when,omitzero"`
	Examples *MomentExamples `json:"examples,omitzero"`
	// Timing is TimingAct when empty.
	Timing Timing `json:"timing,omitzero"`
	// MinConfidence is the probability a turn needs to fire it, above 0 and up to 1; 0.5 when nil.
	MinConfidence *float64 `json:"min_confidence,omitzero"`
	// Label is its display name; the name in words when empty.
	Label string `json:"label,omitzero"`
	// Color is picked from the name when empty.
	Color Color `json:"color,omitzero"`
}

// UpdateCustomMomentParams changes the fields that are set.
type UpdateCustomMomentParams struct {
	When    *string `json:"when,omitzero"`
	NotWhen *string `json:"not_when,omitzero"`
	// Examples replaces both lists.
	Examples      *MomentExamples `json:"examples,omitzero"`
	Timing        Timing          `json:"timing,omitzero"`
	MinConfidence *float64        `json:"min_confidence,omitzero"`
	Label         *string         `json:"label,omitzero"`
	Color         Color           `json:"color,omitzero"`
	// Status is CustomMomentLive to run it on conversations, CustomMomentDisabled to stop it. A custom
	// moment never goes back to draft.
	Status CustomMomentStatus `json:"status,omitzero"`
}

// EvaluateCustomMomentParams tests a saved custom moment on Turns or on a stored conversation.
type EvaluateCustomMomentParams struct {
	// Turns holds up to 1,000 turns, of which only final ones are read. Send these or ConversationID.
	Turns          []TurnInput `json:"turns,omitzero"`
	ConversationID string      `json:"conversation_id,omitzero"`
	// Expected are your IDs of the turns it should fire on, every other turn being one it shouldn't. An
	// empty list expects no fire; nil leaves the result unscored.
	Expected []string `json:"expected,omitzero"`
	// Version is the newest one when 0.
	Version int `json:"version,omitzero"`
}

// EvaluateCustomMomentDraftParams tests a definition that isn't saved on Turns or on a stored
// conversation.
type EvaluateCustomMomentDraftParams struct {
	Definition CreateCustomMomentParams `json:"definition"`
	// Turns holds up to 1,000 turns, of which only final ones are read. Send these or ConversationID.
	Turns          []TurnInput `json:"turns,omitzero"`
	ConversationID string      `json:"conversation_id,omitzero"`
	// Expected are your IDs of the turns it should fire on, every other turn being one it shouldn't. An
	// empty list expects no fire; nil leaves the result unscored.
	Expected []string `json:"expected,omitzero"`
}

// CustomMomentEvaluation is where a custom moment fired on a transcript. Hits, Expected, FalseFires,
// Precision, Misses and False are nil when the evaluation had no Expected turns to score against.
type CustomMomentEvaluation struct {
	// Hits counts the expected turns it fired on.
	Hits *int `json:"hits"`
	// Expected counts the turns it should have fired on.
	Expected *int `json:"expected"`
	// FalseFires counts the fires on other turns, which False lists.
	FalseFires *int `json:"false_fires"`
	// Precision is the share of fires on expected turns; nil with no fire either.
	Precision *float64 `json:"precision"`
	// Misses are the expected turns it did not fire on.
	Misses []EvaluatedTurn `json:"misses"`
	False  []EvaluatedTurn `json:"false"`
	// Fires are in the order they were let go.
	Fires []EvaluationFire `json:"fires"`
	// Threshold is the score a turn needed: the evaluated version's MinConfidence.
	Threshold float64 `json:"threshold"`
	// NearMisses are up to 3 turns that scored highest without firing, highest first.
	NearMisses []NearMiss `json:"near_misses"`
	// Suggestion is a change to the wording that would fix the most common mistake.
	Suggestion *string         `json:"suggestion"`
	Stats      EvaluationStats `json:"stats"`
}

// EvaluatedTurn is a turn an evaluation got wrong.
type EvaluatedTurn struct {
	// Turn is your ID of it.
	Turn string `json:"turn"`
	Text string `json:"text"`
}

// EvaluationFire is where a custom moment fired in an evaluation.
type EvaluationFire struct {
	// Turn is your ID of the turn that completed Text.
	Turn string `json:"turn"`
	// At is when that turn ended, in seconds on the transcript's clock.
	At float64 `json:"at"`
	// Text is the turn, merged with the same speaker's turns just before it.
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
}

// NearMissReason is why a turn that scored high did not fire.
type NearMissReason string

// The near miss reasons.
const (
	// NearMissBelowThreshold fell short of the threshold.
	NearMissBelowThreshold NearMissReason = "below_threshold"
	// NearMissSettledAway cleared the threshold, but a later turn of the exchange fired instead or a
	// cooldown held it.
	NearMissSettledAway NearMissReason = "settled_away"
)

// NearMiss is a turn that scored high without firing.
type NearMiss struct {
	// TurnID is your ID of it.
	TurnID    string  `json:"turn_id"`
	Score     float64 `json:"score"`
	Threshold float64 `json:"threshold"`
	// Reason is empty when the score cleared the threshold but the classifier picked another kind.
	Reason NearMissReason `json:"reason,omitzero"`
}

// EvaluationStats is what an evaluation read.
type EvaluationStats struct {
	// Turns counts the final turns read.
	Turns int `json:"turns"`
	Fires int `json:"fires"`
	// MS is how long it took, in milliseconds.
	MS int `json:"ms"`
}

// MomentService calls the custom moment operations.
type MomentService struct {
	Templates *MomentTemplateService
	Packs     *MomentPackService
	Versions  *MomentVersionService
	Fires     *MomentFireService
	client    *Client
}

// Create defines a custom moment, a draft at version 1 until an update makes it live.
func (s *MomentService) Create(
	ctx context.Context, params CreateCustomMomentParams, opts ...RequestOption,
) (*CustomMoment, error) {
	return call[CustomMoment](ctx, s.client, http.MethodPost, endpoint("moments"), nil, params, opts)
}

// Get returns one custom moment.
func (s *MomentService) Get(ctx context.Context, id string, opts ...RequestOption) (*CustomMoment, error) {
	return call[CustomMoment](ctx, s.client, http.MethodGet, endpoint("moments", id), nil, nil, opts)
}

// List yields the organization's custom moments, newest first.
func (s *MomentService) List(
	ctx context.Context, params *ListParams, opts ...RequestOption,
) iter.Seq2[CustomMoment, error] {
	return listAll[CustomMoment](ctx, s.client, endpoint("moments"), params.query(), opts)
}

// ListPage returns one page of List.
func (s *MomentService) ListPage(
	ctx context.Context, params *ListParams, opts ...RequestOption,
) (*Page[CustomMoment], error) {
	return listPage[CustomMoment](ctx, s.client, endpoint("moments"), params.query(), opts)
}

// Update changes a custom moment. Until it first goes live, an edit changes the draft in place. After
// that, a change to anything but Label, Color and Status makes a new version, which runs on no
// conversation until Versions.Shadow or Versions.Promote.
func (s *MomentService) Update(
	ctx context.Context, id string, params UpdateCustomMomentParams, opts ...RequestOption,
) (*CustomMoment, error) {
	return call[CustomMoment](ctx, s.client, http.MethodPut, endpoint("moments", id), nil, params, opts)
}

// Delete deletes a custom moment and its versions. Moments it detected keep its name as their kind.
func (s *MomentService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	return s.client.do(ctx, http.MethodDelete, endpoint("moments", id), nil, nil, nil, opts)
}

// Evaluate runs a saved custom moment over a transcript as it would run live.
//
// An attempt may take 100 seconds unless [WithRequestTimeout] says otherwise. A timeout is never
// retried: the first run may still be going, and a retry would only conflict with it. Other retryable
// failures retry as usual.
func (s *MomentService) Evaluate(
	ctx context.Context, id string, params EvaluateCustomMomentParams, opts ...RequestOption,
) (*CustomMomentEvaluation, error) {
	return s.evaluate(ctx, endpoint("moments", id, "evaluate"), params, opts)
}

// EvaluateDraft is [MomentService.Evaluate] for a definition that isn't saved.
func (s *MomentService) EvaluateDraft(
	ctx context.Context, params EvaluateCustomMomentDraftParams, opts ...RequestOption,
) (*CustomMomentEvaluation, error) {
	return s.evaluate(ctx, endpoint("moments", "evaluate"), params, opts)
}

func (s *MomentService) evaluate(
	ctx context.Context, path string, params any, opts []RequestOption,
) (*CustomMomentEvaluation, error) {
	defaults := func(o *requestOptions) {
		o.timeout = evaluateTimeout
		o.noTimeoutRetry = true
	}
	opts = append([]RequestOption{defaults}, opts...)
	return call[CustomMomentEvaluation](ctx, s.client, http.MethodPost, path, nil, params, opts)
}

// CustomMomentTemplate is a ready-made custom moment.
type CustomMomentTemplate struct {
	// Name is what Enable takes, and the name of the custom moment it creates.
	Name  string `json:"name"`
	Label string `json:"label"`
	Color Color  `json:"color"`
	// Description says what it catches, in one line.
	Description string `json:"description"`
	// Example is a line it catches.
	Example string `json:"example"`
	// IncludedInPlan is whether your plan can enable it. When false, When, NotWhen, Examples and
	// MinConfidence are empty.
	IncludedInPlan bool           `json:"included_in_plan"`
	When           string         `json:"when"`
	NotWhen        string         `json:"not_when"`
	Examples       MomentExamples `json:"examples"`
	Timing         Timing         `json:"timing"`
	MinConfidence  float64        `json:"min_confidence"`
	// CustomMomentID and Status are those of the organization's custom moment of this name; nil until it
	// has one.
	CustomMomentID *string             `json:"custom_moment_id"`
	Status         *CustomMomentStatus `json:"status"`
}

// MomentTemplateService calls the template operations.
type MomentTemplateService struct{ client *Client }

// List returns the ready-made custom moments.
func (s *MomentTemplateService) List(ctx context.Context, opts ...RequestOption) ([]CustomMomentTemplate, error) {
	templates, err := call[[]CustomMomentTemplate](
		ctx, s.client, http.MethodGet, endpoint("moments", "templates"), nil, nil, opts)
	if err != nil {
		return nil, err
	}
	return *templates, nil
}

// Enable creates the organization's custom moment from a template, live at once. It is a 409 when the
// organization already has a custom moment of that name. One your plan doesn't include is refused with the
// code plan.capability_required.
func (s *MomentTemplateService) Enable(ctx context.Context, name string, opts ...RequestOption) (*CustomMoment, error) {
	path := endpoint("moments", "templates", name, "enable")
	return call[CustomMoment](ctx, s.client, http.MethodPost, path, nil, nil, opts)
}

// MomentPack is a set of templates for one kind of call, enabled together.
type MomentPack struct {
	// Name is what Enable takes.
	Name  string `json:"name"`
	Label string `json:"label"`
	// Description says what it catches, in one line.
	Description string `json:"description"`
	// IncludedInPlan is whether your plan can enable it. The meetings pack is on every plan.
	IncludedInPlan bool                   `json:"included_in_plan"`
	Moments        []CustomMomentTemplate `json:"moments"`
}

// EnabledMomentPack is what enabling a pack did.
type EnabledMomentPack struct {
	// Enabled are the custom moments it created, live now.
	Enabled []CustomMoment `json:"enabled"`
	// Kept are those the organization already had, left as they were: one that is a draft or disabled
	// still isn't running.
	Kept []CustomMoment `json:"kept"`
}

// MomentPackService calls the pack operations.
type MomentPackService struct{ client *Client }

// List returns every pack, those your plan doesn't include too.
func (s *MomentPackService) List(ctx context.Context, opts ...RequestOption) ([]MomentPack, error) {
	var list struct {
		Packs []MomentPack `json:"packs"`
	}
	err := s.client.do(ctx, http.MethodGet, endpoint("moments", "packs"), nil, nil, &list, opts)
	return list.Packs, err
}

// Enable creates the custom moments of a pack that the organization doesn't have yet, live at once.
// Enabling a pack again changes nothing. When the new ones don't all fit the plan's custom moments, or
// the 25 an organization can have live, it creates none and returns an error.
// A pack your plan doesn't include is refused with the code plan.capability_required.
func (s *MomentPackService) Enable(ctx context.Context, name string, opts ...RequestOption) (*EnabledMomentPack, error) {
	path := endpoint("moments", "packs", name, "enable")
	return call[EnabledMomentPack](ctx, s.client, http.MethodPost, path, nil, nil, opts)
}

// VersionStatus is whether a custom moment's version runs.
type VersionStatus string

// The version statuses.
const (
	VersionDraft  VersionStatus = "draft"
	VersionLive   VersionStatus = "live"
	VersionShadow VersionStatus = "shadow"
	// VersionArchived was live until another was promoted.
	VersionArchived VersionStatus = "archived"
)

// CustomMomentVersions are a custom moment's versions, and how the shadow does.
type CustomMomentVersions struct {
	// Versions are newest first.
	Versions []CustomMomentVersion `json:"versions"`
	// Comparison is the shadow version against the live one; nil with no shadow.
	Comparison *CustomMomentComparison `json:"comparison"`
}

// CustomMomentVersion is one wording of a custom moment.
type CustomMomentVersion struct {
	Version       int            `json:"version"`
	Status        VersionStatus  `json:"status"`
	When          string         `json:"when"`
	NotWhen       string         `json:"not_when"`
	Examples      MomentExamples `json:"examples"`
	Timing        Timing         `json:"timing"`
	MinConfidence float64        `json:"min_confidence"`
	// Fires counts the moments it detected in the window; ShadowFires those of them never sent.
	Fires       int       `json:"fires"`
	ShadowFires int       `json:"shadow_fires"`
	CreatedAt   time.Time `json:"created_at"`
}

// CustomMomentComparison is what the live and the shadow version fired on, on the same conversations.
type CustomMomentComparison struct {
	LiveVersion   int `json:"live_version"`
	ShadowVersion int `json:"shadow_version"`
	// Since is when the shadow started, or the Since asked for if later.
	Since      time.Time      `json:"since"`
	Both       []ComparedFire `json:"both"`
	OnlyLive   []ComparedFire `json:"only_live"`
	OnlyShadow []ComparedFire `json:"only_shadow"`
}

// ComparedFire is where a version fired.
type ComparedFire struct {
	ConversationID string   `json:"conversation_id"`
	TurnIDs        []string `json:"turn_ids"`
	// At is when the turn ended, in seconds from the conversation's StartedAt.
	At   float64 `json:"at"`
	Text string  `json:"text"`
}

// ListVersionsParams sets the window a custom moment's versions are counted in.
type ListVersionsParams struct {
	// Since is a week ago when zero.
	Since time.Time
}

// MomentVersionService calls the operations on a custom moment's versions. An edit to a live custom
// moment makes a draft version; run it in shadow beside the live one to compare what each detects,
// then promote it.
type MomentVersionService struct{ client *Client }

// List returns every version with the moments each detected, and the shadow compared with the live
// version while one runs.
func (s *MomentVersionService) List(
	ctx context.Context, momentID string, params *ListVersionsParams, opts ...RequestOption,
) (*CustomMomentVersions, error) {
	query := url.Values{}
	if params != nil {
		setSince(query, params.Since)
	}
	path := endpoint("moments", momentID, "versions")
	return call[CustomMomentVersions](ctx, s.client, http.MethodGet, path, query, nil, opts)
}

// Shadow runs a version beside the live one on live conversations. Its moments are stored for the
// comparison and never sent to streams or webhooks.
func (s *MomentVersionService) Shadow(
	ctx context.Context, momentID string, version int, opts ...RequestOption,
) (*CustomMoment, error) {
	path := endpoint("moments", momentID, "versions", strconv.Itoa(version), "shadow")
	return call[CustomMoment](ctx, s.client, http.MethodPost, path, nil, nil, opts)
}

// StopShadow stops a version running in shadow without promoting it. It returns to draft, and the
// moments it detected stay for the comparison. Stopping a version not in shadow changes nothing.
func (s *MomentVersionService) StopShadow(
	ctx context.Context, momentID string, version int, opts ...RequestOption,
) error {
	path := endpoint("moments", momentID, "versions", strconv.Itoa(version), "shadow")
	return s.client.do(ctx, http.MethodDelete, path, nil, nil, nil, opts)
}

// Promote makes a version the live one. The version that was live is archived and a shadow ends.
func (s *MomentVersionService) Promote(
	ctx context.Context, momentID string, version int, opts ...RequestOption,
) (*CustomMoment, error) {
	path := endpoint("moments", momentID, "versions", strconv.Itoa(version), "promote")
	return call[CustomMoment](ctx, s.client, http.MethodPost, path, nil, nil, opts)
}

// CustomMomentFire is a moment a custom moment detected, with its conversation's title.
type CustomMomentFire struct {
	MomentID          string `json:"moment_id"`
	ConversationID    string `json:"conversation_id"`
	ConversationTitle string `json:"conversation_title"`
	// TurnIDs are your IDs of the turns in Text.
	TurnIDs []string `json:"turn_ids"`
	Text    string   `json:"text"`
	// Title is nil when none was written in time.
	Title   *string       `json:"title"`
	Speaker MomentSpeaker `json:"speaker"`
	// At is when the turn ended, in seconds from the conversation's StartedAt.
	At         float64 `json:"at"`
	Confidence float64 `json:"confidence"`
	Version    int     `json:"version"`
	// Shadow marks a moment a version in shadow detected, which was never sent.
	Shadow    bool      `json:"shadow"`
	CreatedAt time.Time `json:"created_at"`
}

// ListFiresParams pages and filters where a custom moment fired.
type ListFiresParams struct {
	ListParams
	// Since is a week ago when zero.
	Since time.Time
	// Version keeps one version's moments; every version's when 0.
	Version int
	// IncludeShadow adds the moments a version in shadow detected.
	IncludeShadow bool
}

func (p *ListFiresParams) query() url.Values {
	if p == nil {
		return url.Values{}
	}
	query := p.ListParams.query()
	setSince(query, p.Since)
	if p.Version != 0 {
		query.Set("version", strconv.Itoa(p.Version))
	}
	if p.IncludeShadow {
		query.Set("include_shadow", "true")
	}
	return query
}

func setSince(query url.Values, since time.Time) {
	if !since.IsZero() {
		query.Set("since", since.Format(time.RFC3339Nano))
	}
}

// MomentFireService lists where a custom moment fired, across the organization's conversations.
type MomentFireService struct{ client *Client }

// List yields the moments a custom moment detected, newest first.
func (s *MomentFireService) List(
	ctx context.Context, momentID string, params *ListFiresParams, opts ...RequestOption,
) iter.Seq2[CustomMomentFire, error] {
	return listAll[CustomMomentFire](ctx, s.client, endpoint("moments", momentID, "fires"), params.query(), opts)
}

// ListPage returns one page of List.
func (s *MomentFireService) ListPage(
	ctx context.Context, momentID string, params *ListFiresParams, opts ...RequestOption,
) (*Page[CustomMomentFire], error) {
	return listPage[CustomMomentFire](ctx, s.client, endpoint("moments", momentID, "fires"), params.query(), opts)
}
