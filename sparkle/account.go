package sparkle

import (
	"context"
	"iter"
	"net/http"
	"time"
)

// PrincipalType is what kind of credential a request used.
type PrincipalType string

// The principal types.
const (
	PrincipalAPIKey              PrincipalType = "api_key"
	PrincipalPersonalAccessToken PrincipalType = "personal_access_token"
)

// Role is what an API key may do in its organization.
type Role string

// The roles.
const (
	RoleOwner  Role = "owner"
	RoleEditor Role = "editor"
	RoleViewer Role = "viewer"
)

// Principal is the credential a request used and where it acts. Role and Scopes are an API key's;
// UserID, Email and AllowedOrganizationIDs a personal access token's.
type Principal struct {
	Type PrincipalType `json:"type"`
	// PrincipalID is the API key, or the token's user.
	PrincipalID    string `json:"principal_id"`
	TenantID       string `json:"tenant_id"`
	OrganizationID string `json:"organization_id,omitzero"`
	Role           Role   `json:"role,omitzero"`
	// Scopes are resource:action; empty when the key acts with its whole role.
	Scopes                 []string `json:"scopes,omitzero"`
	UserID                 string   `json:"user_id,omitzero"`
	Email                  string   `json:"email,omitzero"`
	AllowedOrganizationIDs []string `json:"allowed_organization_ids,omitzero"`
}

// MeService describes the credential in use.
type MeService struct{ client *Client }

// Get returns the API key or token the client uses, with the company and organization it acts in.
func (s *MeService) Get(ctx context.Context, opts ...RequestOption) (*Principal, error) {
	return call[Principal](ctx, s.client, http.MethodGet, endpoint("me"), nil, nil, opts)
}

// Organization is one the credential in use can act in.
type Organization struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// OrganizationService lists the organizations the credential in use can act in.
type OrganizationService struct{ client *Client }

// List yields the organizations you can use, by name; with an API key, the one it belongs to. It works
// without [WithOrganizationID].
func (s *OrganizationService) List(ctx context.Context, opts ...RequestOption) iter.Seq2[Organization, error] {
	return listAll[Organization](ctx, s.client, endpoint("organizations"), nil, opts)
}

// ListPage returns List's one page, which holds every organization.
func (s *OrganizationService) ListPage(ctx context.Context, opts ...RequestOption) (*Page[Organization], error) {
	return listPage[Organization](ctx, s.client, endpoint("organizations"), nil, opts)
}

// PlanID names a plan.
type PlanID string

// The plans.
const (
	PlanFree       PlanID = "free"
	PlanPro        PlanID = "pro"
	PlanScale      PlanID = "scale"
	PlanEnterprise PlanID = "enterprise"
)

// PlanOverview is the company's plan, its limits and the usage counted against them.
type PlanOverview struct {
	Plan PlanRef `json:"plan"`
	// Limits have the company's overrides and bonus minutes applied.
	Limits       PlanLimits       `json:"limits"`
	Capabilities PlanCapabilities `json:"capabilities"`
	Usage        PlanUsage        `json:"usage"`
	// Bonuses are the bonus minutes running, the soonest to end first.
	Bonuses []PlanBonus `json:"bonuses"`
	// UpgradeRequested reports whether an owner asked for Enterprise since this plan was assigned.
	UpgradeRequested bool `json:"upgrade_requested"`
}

// PlanRef is a plan in the catalog.
type PlanRef struct {
	ID      PlanID `json:"id"`
	Name    string `json:"name"`
	Version int    `json:"version"`
}

// PlanBonus is live minutes added to the plan's for a while.
type PlanBonus struct {
	Name string `json:"name"`
	// Source is what gave them, such as campaign.
	Source string `json:"source"`
	// LiveMinutes are added each month.
	LiveMinutes int       `json:"live_minutes"`
	EndsAt      time.Time `json:"ends_at"`
}

// PlanCapabilities are what a plan includes beside its limits.
type PlanCapabilities struct {
	// MeteredOverage bills live minutes past the included ones instead of refusing them.
	MeteredOverage bool `json:"metered_overage"`
	ShadowMode     bool `json:"shadow_mode"`
	// MomentPacks is whether every template and pack can be enabled. Without it, only the meetings pack
	// and its templates can.
	MomentPacks       bool `json:"moment_packs"`
	SLA               bool `json:"sla"`
	PrivateDeployment bool `json:"private_deployment"`
	CustomDataTerms   bool `json:"custom_data_terms"`
}

// PlanLimits are a plan's limits; -1 is unlimited, or billed instead of refused. Minutes, turns and
// answers are per month.
type PlanLimits struct {
	// LiveMinutes is when new conversations are refused; IncludedLiveMinutes when overage starts.
	LiveMinutes         int `json:"live_minutes"`
	IncludedLiveMinutes int `json:"included_live_minutes"`
	TestMinutes         int `json:"test_minutes"`
	// TranscriptionMinutes count each audio stream.
	TranscriptionMinutes     int `json:"transcription_minutes"`
	TestTranscriptionMinutes int `json:"test_transcription_minutes"`
	AudioSessionMinutes      int `json:"audio_session_minutes"`
	// BotMinutes run from a meeting bot joining to it leaving; 0 sends no live bot.
	BotMinutes              int `json:"bot_minutes"`
	BotSessionMinutes       int `json:"bot_session_minutes"`
	TestBotMinutes          int `json:"test_bot_minutes"`
	TestBotSessionMinutes   int `json:"test_bot_session_minutes"`
	ConcurrentConversations int `json:"concurrent_conversations"`
	// ConcurrentTestConversations counts the dashboard's conversations too.
	ConcurrentTestConversations int `json:"concurrent_test_conversations"`
	ConcurrentImports           int `json:"concurrent_imports"`
	// AudioStreams is audio sockets open at once; a microphone and a tab are two.
	AudioStreams int `json:"audio_streams"`
	// MeetingBots is bots out at once.
	MeetingBots int `json:"meeting_bots"`
	// ImportTurns is the turns in one imported transcript.
	ImportTurns int `json:"import_turns"`
	// EvaluationTurns is the turns custom moment evaluations read.
	EvaluationTurns int `json:"evaluation_turns"`
	// CustomMoments is per organization, drafts and disabled ones included.
	CustomMoments int `json:"custom_moments"`
	// WebhookEndpoints is per organization, conversations' own webhooks not counted.
	WebhookEndpoints int `json:"webhook_endpoints"`
	// APIKeys is per organization.
	APIKeys int `json:"api_keys"`
	// RequestsPerMinute is per API key.
	RequestsPerMinute int `json:"requests_per_minute"`
	// SSEConnections is event streams open at once. It isn't enforced yet.
	SSEConnections int `json:"sse_connections"`
	// RetentionDays is how long turns and moments are kept.
	RetentionDays int `json:"retention_days"`
	// Members counts pending invitations too.
	Members       int `json:"members"`
	Organizations int `json:"organizations"`
	// AssistantAnswers is the answers the dashboard's assistant gives.
	AssistantAnswers int `json:"assistant_answers"`
}

// PlanUsage is what the company uses of its limits. CustomMoments, WebhookEndpoints and APIKeys are
// the organization's.
type PlanUsage struct {
	// PeriodStart and PeriodEnd bound the month the minutes count, in UTC.
	PeriodStart time.Time `json:"period_start"`
	PeriodEnd   time.Time `json:"period_end"`
	LiveMinutes int       `json:"live_minutes"`
	// OverageMinutes are the live minutes past the included ones.
	OverageMinutes           int `json:"overage_minutes"`
	TestMinutes              int `json:"test_minutes"`
	TranscriptionMinutes     int `json:"transcription_minutes"`
	TestTranscriptionMinutes int `json:"test_transcription_minutes"`
	BotMinutes               int `json:"bot_minutes"`
	TestBotMinutes           int `json:"test_bot_minutes"`
	ConcurrentConversations  int `json:"concurrent_conversations"`
	EvaluationTurns          int `json:"evaluation_turns"`
	CustomMoments            int `json:"custom_moments"`
	WebhookEndpoints         int `json:"webhook_endpoints"`
	APIKeys                  int `json:"api_keys"`
	Members                  int `json:"members"`
	Organizations            int `json:"organizations"`
	AssistantAnswers         int `json:"assistant_answers"`
}

// PlanService reads the company's plan.
type PlanService struct{ client *Client }

// Get returns the company's plan, its limits and its usage.
func (s *PlanService) Get(ctx context.Context, opts ...RequestOption) (*PlanOverview, error) {
	return call[PlanOverview](ctx, s.client, http.MethodGet, endpoint("plan"), nil, nil, opts)
}
