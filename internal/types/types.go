// Package types holds request/response DTOs shared by handlers and services.
package types

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"travel-service/internal/models"
)

// Date binds a JSON "2006-01-02" string to a date. Avoids the RFC3339 that
// time.Time expects by default, which rejects plain calendar dates.
type Date time.Time

func (d *Date) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		return nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return err
	}
	*d = Date(t)
	return nil
}

func (d Date) MarshalJSON() ([]byte, error) {
	return []byte(`"` + time.Time(d).Format("2006-01-02") + `"`), nil
}

func (d Date) Time() time.Time { return time.Time(d) }

// DateFromPtr converts an optional time.Time into an optional output Date.
func DateFromPtr(t *time.Time) *Date {
	if t == nil {
		return nil
	}
	d := Date(*t)
	return &d
}

// DatePtr converts an optional request Date into an optional time.Time.
func DatePtr(d *Date) *time.Time {
	if d == nil {
		return nil
	}
	t := time.Time(*d)
	return &t
}

// ─── Auth & profile ─────────────────────────────────────────────────────────

type RegisterInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
}

type LoginInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// GoogleLoginInput carries the ID token the frontend obtains from the Google
// Sign-In SDK. The backend verifies it; one endpoint logs in or signs up.
type GoogleLoginInput struct {
	IDToken string `json:"id_token"`
}

type UpdateProfileInput struct {
	Name     string  `json:"name"`
	PhotoURL *string `json:"photo_url"`
	Bio      *string `json:"bio"`
}

type PublicUser struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Email    string    `json:"email"`
	PhotoURL *string   `json:"photo_url"`
	Bio      *string   `json:"bio"`
	// Set only by GET /me.
	IsModerator *bool        `json:"is_moderator,omitempty"`
	Restriction *Restriction `json:"restriction,omitempty"`
	// How they like to be paid back. Set only by GET /me; others see it per trip.
	// A QR linked from another site; an uploaded QR's address names its uploader, so it's served at PaymentQRPath.
	PaymentQR     *string `json:"payment_qr,omitempty"`
	PaymentQRPath *string `json:"payment_qr_path,omitempty"`
	PaymentNote   *string `json:"payment_note,omitempty"`
	// When the account was made. Set only by GET /me.
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// PaymentInput sets both payment fields; an empty or missing value clears that one.
type PaymentInput struct {
	PaymentQR   *string `json:"payment_qr"`
	PaymentNote *string `json:"payment_note"`
}

// PaymentDetails is how one trip member likes to be paid back.
type PaymentDetails struct {
	UserID      uuid.UUID `json:"user_id"`
	PaymentQR   *string   `json:"payment_qr,omitempty"`
	PaymentNote *string   `json:"payment_note,omitempty"`
}

type AuthResponse struct {
	Token string     `json:"token"`
	User  PublicUser `json:"user"`
}

// ─── Trips ──────────────────────────────────────────────────────────────────

type TripInput struct {
	Title         string   `json:"title"`
	CoverImage    *string  `json:"cover_image"`
	Description   *string  `json:"description"`
	StartDate     *Date    `json:"start_date"`
	EndDate       *Date    `json:"end_date"`
	StartLocation *string  `json:"start_location"`
	TripType      *string  `json:"trip_type"`
	Currency      *string  `json:"currency"`
	StartLat      *float64 `json:"start_lat"` // map pin; set only when pinned, wins over name lookup
	StartLng      *float64 `json:"start_lng"`
}

type DestinationInput struct {
	Name        string   `json:"name"`
	ArrivalDate *Date    `json:"arrival_date"`
	SortOrder   int32    `json:"sort_order"`
	Lat         *float64 `json:"lat"`
	Lng         *float64 `json:"lng"`
}

type SetPublicInput struct {
	IsPublic        bool `json:"is_public"`
	ShowCostsPublic bool `json:"show_costs_public"`
}

type CategoryBudget struct {
	Category string `json:"category"`
	Amount   int64  `json:"amount"` // as entered: per person when the trip's budget is per person
	// The group figure: amount × budget_people.
	EffectiveAmount int64 `json:"effective_amount"`
}

// TripResponse is a trip plus the fields every trip response carries: owner_name
// (no email) and category_budgets ([] when none). budget_amount and start coords
// are trip columns, promoted from the embedded Trip.
type TripResponse struct {
	models.Trip
	OwnerName       string           `json:"owner_name"`
	CategoryBudgets []CategoryBudget `json:"category_budgets"`
	Headcount       *Headcount       `json:"headcount"`
	// Who the group budget counts: headcount members (at least 1) when budget_per_person, else 1.
	BudgetPeople int `json:"budget_people"`
	// The group figure: budget_amount × budget_people. Null when there's no total.
	EffectiveBudgetAmount *int64 `json:"effective_budget_amount"`
}

// Headcount is who's on a trip at a glance. Going, Maybe and Spots come from the
// invite link and are null when the trip has none.
type Headcount struct {
	Members int    `json:"members"` // accepted participants, plus the owner unless only organising
	Going   *int   `json:"going"`   // owner included unless only organising
	Maybe   *int   `json:"maybe"`
	Spots   *int32 `json:"spots"`
}

type SharedTripResponse struct {
	Trip TripResponse `json:"trip"`
	Role string       `json:"role"`
}

type TripsListResponse struct {
	Owned  []TripResponse       `json:"owned"`
	Shared []SharedTripResponse `json:"shared"`
}

type TripDetailResponse struct {
	Trip         TripResponse             `json:"trip"`
	Destinations []models.TripDestination `json:"destinations"`
	YourRole     string                   `json:"your_role"`
	// Others' chat messages you haven't read yet.
	ChatUnread int `json:"chat_unread"`
}

// BudgetInput fully replaces a trip's budget. Amounts are minor units, > 0.
type CategoryBudgetInput struct {
	Category string `json:"category"`
	Amount   int64  `json:"amount"`
}

type BudgetInput struct {
	BudgetAmount    *int64                `json:"budget_amount"`
	CategoryBudgets []CategoryBudgetInput `json:"category_budgets"`
	// The amounts are per person; the group figure follows who's on the trip. Absent = whole group.
	BudgetPerPerson bool `json:"budget_per_person"`
}

type ActivityResponse struct {
	Events []models.TripEvent `json:"events"`
}

// ─── Participants ───────────────────────────────────────────────────────────

// InviteInput invites either an existing user (UserID) or an email (InvitedEmail).
// ReplaceMemberInput names the account that takes over a member's money records.
type ReplaceMemberInput struct {
	ToUserID uuid.UUID `json:"to_user_id"`
}

// ReplaceMemberResult says what moved, so the owner can see the change was made.
type ReplaceMemberResult struct {
	ExpensesPaid       int64 `json:"expenses_paid"`
	Shares             int64 `json:"shares"`
	Settlements        int64 `json:"settlements"`
	SettlementsRemoved int64 `json:"settlements_removed"`
	PoolCollector      bool  `json:"pool_collector"`
}

type InviteInput struct {
	UserID       *uuid.UUID `json:"user_id"`
	InvitedEmail *string    `json:"invited_email"`
	Role         string     `json:"role"`
}

type AcceptInviteInput struct {
	Token string `json:"token"`
}

type UpdateRoleInput struct {
	Role string `json:"role"`
}

// ─── Timeline & photos ──────────────────────────────────────────────────────

type EntryInput struct {
	Title       string        `json:"title"`
	Description *string       `json:"description"`
	EntryDate   Date          `json:"entry_date"`
	EntryTime   *string       `json:"entry_time"` // "HH:MM"
	Location    *string       `json:"location"`
	Lat         *float64      `json:"lat"`
	Lng         *float64      `json:"lng"`
	Expense     *ExpenseInput `json:"expense"` // optional: create an expense linked to this entry in the same tx
	// Part of the plan, not done yet. On update, planned and estimated_cost change only when
	// planned is sent (then a missing estimated_cost clears it).
	Planned       *bool  `json:"planned"`
	EstimatedCost *int64 `json:"estimated_cost"` // minor units, > 0; only an estimate, never an expense
}

type PhotoInput struct {
	EntryID   *uuid.UUID `json:"entry_id"`
	URL       string     `json:"url"`
	Caption   *string    `json:"caption"`
	TakenDate *Date      `json:"taken_date"`
}

// ─── Transportation ─────────────────────────────────────────────────────────

type TransportInput struct {
	EntryID        *uuid.UUID `json:"entry_id"`
	ExpenseID      *uuid.UUID `json:"expense_id"`
	Type           string     `json:"type"`
	StartPoint     *string    `json:"start_point"`
	Destination    *string    `json:"destination"`
	DepartAt       *time.Time `json:"depart_at"` // RFC3339
	DistanceKm     *float64   `json:"distance_km"`
	DurationMin    *int32     `json:"duration_min"`
	CostAmount     *int64     `json:"cost_amount"` // minor units
	Notes          *string    `json:"notes"`
	StartLat       *float64   `json:"start_lat"`
	StartLng       *float64   `json:"start_lng"`
	DestinationLat *float64   `json:"destination_lat"`
	DestinationLng *float64   `json:"destination_lng"`
	// Part of the plan, not travelled yet: cost_amount is then only an estimate, and no expense can be
	// attached. On update it changes only when sent.
	Planned *bool `json:"planned"`
	// Optional nested expense: created first, then the journey is saved with
	// expense_id set to it (overriding any expense_id above), in one transaction.
	Expense *ExpenseInput `json:"expense"`
}

// ─── Expenses ───────────────────────────────────────────────────────────────

// PartyRef points at a user, an existing external payer, or (for payers) a new
// external payer created inline by name. Exactly one identity must resolve.
type PartyRef struct {
	UserID          *uuid.UUID `json:"user_id"`
	ExternalID      *uuid.UUID `json:"external_id"`
	ExternalName    *string    `json:"external_name"`
	ExternalContact *string    `json:"external_contact"`
}

// ShareInput is one party's slice of an expense. For "equal" split the amounts
// are computed and these are ignored. For "custom" supply amount OR percent.
type ShareInput struct {
	UserID     *uuid.UUID `json:"user_id"`
	ExternalID *uuid.UUID `json:"external_id"`
	Amount     *int64     `json:"amount"`
	Percent    *float64   `json:"percent"`
}

type ExpenseInput struct {
	Title          string       `json:"title"`
	Amount         int64        `json:"amount"` // minor units, > 0
	Currency       *string      `json:"currency"`
	Category       *string      `json:"category"`
	Date           Date         `json:"date"`
	PaidBy         PartyRef     `json:"paid_by"`
	SplitMethod    string       `json:"split_method"` // "equal" | "custom"
	SharedAmong    []ShareInput `json:"shared_among"`
	Notes          *string      `json:"notes"`
	ReceiptURL     *string      `json:"receipt_url"`
	HideFromPublic bool         `json:"hide_from_public"`
	EntryID        *uuid.UUID   `json:"entry_id"` // links the expense to a timeline entry; omit for standalone
	// Foreign currency: supply all three or none. amount stays in the trip
	// currency and drives splits/balances; these record the original.
	OriginalCurrency *string  `json:"original_currency"`
	OriginalAmount   *int64   `json:"original_amount"` // minor units of original_currency
	ExchangeRate     *float64 `json:"exchange_rate"`   // trip-currency units per 1 original unit, > 0
	FromPool         bool     `json:"from_pool"`       // spent from the pool; paid_by must be the collector
}

type Party struct {
	Type string    `json:"type"` // "user" | "external"
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type ShareOut struct {
	Party  Party `json:"party"`
	Amount int64 `json:"amount"`
	// Percent is a share's slice of the expense total, to 2 dp. Set only for custom
	// splits (derived from the amount); omitted for equal splits, where every slice
	// is just 100/n and carries no extra information.
	Percent *float64 `json:"percent,omitempty"`
}

type ExpenseResponse struct {
	Expense models.Expense `json:"expense"`
	PaidBy  Party          `json:"paid_by"`
	Shares  []ShareOut     `json:"shares"`
}

// ExpenseListItem is one row of GET /trips/:id/expenses: the existing flat expense
// fields (promoted from the embedded Expense, incl. last_modified_by) plus the
// payer and shares, so the client needn't fetch each expense for the person filter
// and CSV export. Same embed pattern as TripResponse.
type ExpenseListItem struct {
	models.Expense
	PaidBy Party      `json:"paid_by"`
	Shares []ShareOut `json:"shares"`
}

// ─── Settlements & balances ─────────────────────────────────────────────────

type SettlementInput struct {
	From        PartyRef `json:"from"`
	To          PartyRef `json:"to"`
	Amount      int64    `json:"amount"` // minor units, > 0
	SettledDate Date     `json:"settled_date"`
	Status      *string  `json:"status"` // "completed" (default) | "pending"
	Notes       *string  `json:"notes"`
	Kind        *string  `json:"kind"` // "repayment" (default) | "contribution" (to = collector)
}

type BalanceEntry struct {
	Party           Party `json:"party"`
	TotalPaid       int64 `json:"total_paid"`
	TotalShare      int64 `json:"total_share"`
	SettledPaid     int64 `json:"settled_paid"`
	SettledReceived int64 `json:"settled_received"`
	Net             int64 `json:"net"` // + should receive, - owes, 0 settled
}

type BalancesResponse struct {
	Currency string         `json:"currency"`
	Balances []BalanceEntry `json:"balances"`
}

// ─── Summary ────────────────────────────────────────────────────────────────

type SummaryResponse struct {
	Currency          string                         `json:"currency"`
	StartDate         *time.Time                     `json:"start_date"`
	EndDate           *time.Time                     `json:"end_date"`
	TravelDays        int                            `json:"travel_days"`
	Destinations      []models.TripDestination       `json:"destinations"`
	TimelineEntries   int                            `json:"timeline_entries"`
	Photos            int64                          `json:"photos"`
	TotalExpenses     int64                          `json:"total_expenses"`
	CategoryBreakdown []models.CategoryBreakdownRow  `json:"category_breakdown"`
	Transportation    []models.TransportBreakdownRow `json:"transportation"`
	Balances          []BalanceEntry                 `json:"balances"`
}

// ─── Public (unauthenticated) ────────────────────────────────────────────────

// PublicTripSafe is the whitelist of trip fields safe to expose publicly.
// Nothing financial or personal beyond these appears in public responses.
type PublicTripSafe struct {
	ID            uuid.UUID `json:"id"`
	OwnerID       uuid.UUID `json:"owner_id"` // web app links owner names to /u/<owner_id>
	Title         string    `json:"title"`
	Description   *string   `json:"description"`
	CoverImage    *string   `json:"cover_image"`
	StartDate     *Date     `json:"start_date"`
	EndDate       *Date     `json:"end_date"`
	StartLocation *string   `json:"start_location"`
	TripType      *string   `json:"trip_type"`
	Currency      string    `json:"currency"`
	IsPublic      bool      `json:"is_public"`
	StartLat      *float64  `json:"start_lat"`
	StartLng      *float64  `json:"start_lng"`
}

type PublicTripListItem struct {
	Trip         PublicTripSafe `json:"trip"`
	Destinations []string       `json:"destinations"`
	OwnerName    string         `json:"owner_name"`
	// cost_per_person is total spent ÷ travellers in the trip's currency, or null
	// when the owner keeps costs private. converted is set only when a different
	// `currency` was requested (approximate; the web app labels it "≈").
	CostPerPerson          *int64         `json:"cost_per_person"`
	CostPerPersonConverted *ConvertedCost `json:"cost_per_person_converted,omitempty"`
	// Likes & saves (stage 6). Populated by the explore/profile/detail paths.
	Likes     int64 `json:"likes"`
	LikedByMe bool  `json:"liked_by_me"`
	Saves     int64 `json:"saves"`
	SavedByMe bool  `json:"saved_by_me"`
	// Comments counts replies too, and only comments by active accounts.
	Comments int64 `json:"comments"`
}

type ConvertedCost struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

type PublicTripListResponse struct {
	Trips      []PublicTripListItem `json:"trips"`
	NextCursor *string              `json:"next_cursor,omitempty"` // absent on the last page
}

// ExploreParams holds the parsed query of GET /public/trips. All fields are
// optional; zero values mean "no filter".
type ExploreParams struct {
	Q                string
	TripType         string
	Destination      string
	MinDays          *int
	MaxDays          *int
	MinCostPerPerson *int64
	MaxCostPerPerson *int64
	Currency         string // target for cost filter + cost_per_person_converted
	Sort             string // shortest | longest | soonest | popular | ""(default)
	Following        bool   // only trips by people the visitor follows (signed in)
	Limit            int
	Cursor           string
}

type PublicPerson struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

type PublicDestination struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	ArrivalDate *Date     `json:"arrival_date"`
	SortOrder   int32     `json:"sort_order"`
	Lat         *float64  `json:"lat"`
	Lng         *float64  `json:"lng"`
}

type PublicEntry struct {
	ID          uuid.UUID `json:"id"`
	Title       string    `json:"title"`
	Description *string   `json:"description"`
	EntryDate   Date      `json:"entry_date"`
	EntryTime   *string   `json:"entry_time"`
	Location    *string   `json:"location"`
	Lat         *float64  `json:"lat"`
	Lng         *float64  `json:"lng"`
}

type PublicTransport struct {
	ID             uuid.UUID  `json:"id"`
	Type           string     `json:"type"`
	StartPoint     *string    `json:"start_point"`
	Destination    *string    `json:"destination"`
	DepartAt       *time.Time `json:"depart_at"`
	DistanceKm     *float64   `json:"distance_km"`
	DurationMin    *int32     `json:"duration_min"`
	Notes          *string    `json:"notes"`
	EntryID        *uuid.UUID `json:"entry_id"`
	StartLat       *float64   `json:"start_lat"`
	StartLng       *float64   `json:"start_lng"`
	DestinationLat *float64   `json:"destination_lat"`
	DestinationLng *float64   `json:"destination_lng"`
	CostAmount     *int64     `json:"cost_amount,omitempty"` // only when show_costs_public
}

type PublicPhoto struct {
	ID        uuid.UUID  `json:"id"`
	URL       string     `json:"url"`
	Caption   *string    `json:"caption"`
	TakenDate *Date      `json:"taken_date"`
	EntryID   *uuid.UUID `json:"entry_id"`
}

type PublicBudget struct {
	Currency   string                              `json:"currency"`
	Total      int64                               `json:"total"`
	Travellers int                                 `json:"travellers"`
	ByCategory []models.PublicCategoryBreakdownRow `json:"by_category"`
	Planned    *int64                              `json:"planned"` // the trip's budget_amount
}

type PublicTripDetail struct {
	Trip           PublicTripSafe      `json:"trip"`
	Destinations   []PublicDestination `json:"destinations"`
	People         []PublicPerson      `json:"people"`
	Entries        []PublicEntry       `json:"entries"`
	Transportation []PublicTransport   `json:"transportation"`
	Photos         []PublicPhoto       `json:"photos"`
	Budget         *PublicBudget       `json:"budget"`
	Likes          int64               `json:"likes"`
	LikedByMe      bool                `json:"liked_by_me"`
	Saves          int64               `json:"saves"`
	SavedByMe      bool                `json:"saved_by_me"`
}

type CopyTripInput struct {
	Title     string `json:"title"`
	StartDate Date   `json:"start_date"`
}

// ─── RSVP invite links ────────────────────────────────────────────────────────

type InviteLinkInput struct {
	Active   bool    `json:"active"`
	JoinMode string  `json:"join_mode"` // anyone | friends | approval
	Spots    *int32  `json:"spots"`     // null = unlimited
	ReplyBy  *Date   `json:"reply_by"`  // null = no deadline
	Role     string  `json:"role"`      // collaborator | viewer (granted on Going)
	Message  *string `json:"message"`
}

type InviteLinkResponse struct {
	Token    string  `json:"token"`
	Active   bool    `json:"active"`
	JoinMode string  `json:"join_mode"`
	Spots    *int32  `json:"spots"`
	ReplyBy  *Date   `json:"reply_by"`
	Role     string  `json:"role"`
	Message  *string `json:"message"`
}

type RSVPItem struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	Name      string    `json:"name"`
	PhotoURL  *string   `json:"photo_url"`
	Status    string    `json:"status"`
	RepliedAt time.Time `json:"replied_at"`
	// The collaborator whose link they replied through.
	InvitedByName *string `json:"invited_by_name,omitempty"`
}

type RSVPListResponse struct {
	RSVPs []RSVPItem `json:"rsvps"`
}

// Invitee-facing /join/:token views.

type JoinTripInfo struct {
	ID            uuid.UUID `json:"id"`
	Title         string    `json:"title"`
	CoverImage    *string   `json:"cover_image"`
	Description   *string   `json:"description"`
	StartDate     *Date     `json:"start_date"`
	EndDate       *Date     `json:"end_date"`
	StartLocation *string   `json:"start_location"`
	TripType      *string   `json:"trip_type"`
	Currency      string    `json:"currency"`
}

type JoinPerson struct {
	Name     string  `json:"name"`
	PhotoURL *string `json:"photo_url"`
}

type JoinCounts struct {
	Going int `json:"going"`
	Maybe int `json:"maybe"`
}

type JoinResponse struct {
	Trip                 JoinTripInfo `json:"trip"`
	Destinations         []string     `json:"destinations"`
	Organiser            JoinPerson   `json:"organiser"`
	Message              *string      `json:"message"`
	JoinMode             string       `json:"join_mode"`
	Spots                *int32       `json:"spots"`
	ReplyBy              *Date        `json:"reply_by"`
	Closed               bool         `json:"closed"`
	Counts               JoinCounts   `json:"counts"`
	GoingPeople          []JoinPerson `json:"going_people"`
	PlannedCostPerPerson *int64       `json:"planned_cost_per_person,omitempty"`
	MyRSVP               *string      `json:"my_rsvp,omitempty"`
	// The collaborator who shared the link, when it came with a valid `from`.
	InvitedBy *JoinPerson `json:"invited_by,omitempty"`
}

type RSVPReplyInput struct {
	Status string     `json:"status"` // going | maybe | declined
	From   *uuid.UUID `json:"from"`   // who shared the link, when it came from someone
}

type RSVPReplyResponse struct {
	Status string    `json:"status"` // what actually happened (may be waitlist/requested)
	TripID uuid.UUID `json:"trip_id"`
}

// ─── People: profiles, follows, friends, blocks, reports ──────────────────────

type ProfileUser struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	PhotoURL  *string   `json:"photo_url"`
	Bio       *string   `json:"bio"`
	CreatedAt time.Time `json:"created_at"`
}

type ProfileStats struct {
	Trips     int `json:"trips"` // public trips only
	Followers int `json:"followers"`
	Following int `json:"following"`
	Friends   int `json:"friends"`
}

// Relationship is the viewer's relationship to the profile owner; null when
// signed out or viewing yourself. friend ∈ none|requested|incoming|friends.
type Relationship struct {
	Following  bool   `json:"following"`
	FollowsYou bool   `json:"follows_you"`
	Friend     string `json:"friend"`
	Blocked    bool   `json:"blocked"`
}

type ProfileResponse struct {
	User         ProfileUser          `json:"user"`
	Stats        ProfileStats         `json:"stats"`
	Trips        []PublicTripListItem `json:"trips"`
	Relationship *Relationship        `json:"relationship"`
}

type PersonBrief struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	PhotoURL *string   `json:"photo_url"`
}

type FriendsResponse struct {
	Friends  []PersonBrief `json:"friends"`
	Incoming []PersonBrief `json:"incoming"`
	Outgoing []PersonBrief `json:"outgoing"`
}

type BlockedResponse struct {
	Users []PersonBrief `json:"users"`
}

type SearchUsersResponse struct {
	Users []PersonBrief `json:"users"`
}

// MyInvite is a pending invitation addressed to the caller. The token is theirs
// to accept or decline with.
type MyInvite struct {
	ID        uuid.UUID    `json:"id"`
	Token     string       `json:"token"`
	Role      string       `json:"role"`
	CreatedAt time.Time    `json:"created_at"`
	Trip      MyInviteTrip `json:"trip"`
	InvitedBy PersonBrief  `json:"invited_by"`
}

type MyInviteTrip struct {
	ID         uuid.UUID `json:"id"`
	Title      string    `json:"title"`
	CoverImage *string   `json:"cover_image"`
	StartDate  *Date     `json:"start_date"`
	EndDate    *Date     `json:"end_date"`
}

type MyInvitesResponse struct {
	Invites []MyInvite `json:"invites"`
}

type DeclineInviteInput struct {
	Token string `json:"token"`
}

type ReportInput struct {
	SubjectType string    `json:"subject_type"` // user | trip | comment
	SubjectID   uuid.UUID `json:"subject_id"`
	Reason      string    `json:"reason"` // spam|harassment|inappropriate|misleading|other
	Details     *string   `json:"details"`
}

// ─── Notifications ────────────────────────────────────────────────────────────

type NotificationActor struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	PhotoURL *string   `json:"photo_url"`
}

type NotificationTrip struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
	// For wording reminders: the currency of `amount`, and when the trip starts.
	Currency  string `json:"currency,omitempty"`
	StartDate *Date  `json:"start_date,omitempty"`
}

type NotificationItem struct {
	ID         uuid.UUID          `json:"id"`
	Type       string             `json:"type"`
	Actor      *NotificationActor `json:"actor"`
	Trip       *NotificationTrip  `json:"trip"`
	CommentID  *uuid.UUID         `json:"comment_id"`
	RSVPStatus *string            `json:"rsvp_status"`
	// What it's about, to act on it in place: the settlement (settlement_pending,
	// settlement_confirmed), the RSVP (rsvp_request) or the invitation (trip_invite).
	SubjectID *uuid.UUID `json:"subject_id,omitempty"`
	// Money reminders (settle_reminder, pool_due): how much, in the trip currency's minor units.
	Amount *int64 `json:"amount,omitempty"`
	// budget_near / budget_over: the category ("" or absent for the whole trip's budget).
	Detail    *string   `json:"detail,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Read      bool      `json:"read"`
}

type NotificationsResponse struct {
	Notifications []NotificationItem `json:"notifications"`
	Unread        int                `json:"unread"` // total unread, not just this page
	NextCursor    *string            `json:"next_cursor,omitempty"`
}

type MarkReadInput struct {
	IDs []uuid.UUID `json:"ids"` // absent/empty → mark all read
}

// ─── Comments ─────────────────────────────────────────────────────────────────

type CommentInput struct {
	Body     string     `json:"body"`
	ParentID *uuid.UUID `json:"parent_id"` // reply target; must be a top-level comment on the same trip
}

type UpdateCommentInput struct {
	Body string `json:"body"`
}

type CommentAuthor struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	PhotoURL *string   `json:"photo_url"`
}

type CommentItem struct {
	ID        uuid.UUID     `json:"id"`
	Author    CommentAuthor `json:"author"`
	Body      string        `json:"body"`
	CreatedAt time.Time     `json:"created_at"`
	EditedAt  *time.Time    `json:"edited_at"`
	ParentID  *uuid.UUID    `json:"parent_id"`
}

type CommentsResponse struct {
	Comments   []CommentItem `json:"comments"`
	NextCursor *string       `json:"next_cursor,omitempty"`
}

// ─── Trip pool ────────────────────────────────────────────────────────────────

type PoolInput struct {
	CollectorID uuid.UUID `json:"collector_id"`
	PerPerson   int64     `json:"per_person"` // minor units, > 0
	DueDate     *Date     `json:"due_date"`
}

type PoolResponse struct {
	Enabled     bool       `json:"enabled"`
	CollectorID uuid.UUID  `json:"collector_id"`
	PerPerson   int64      `json:"per_person"`
	DueDate     *Date      `json:"due_date"`
	Collected   int64      `json:"collected"`   // sum of completed contributions
	Spent       int64      `json:"spent"`       // sum of from_pool expenses
	PaymentQR   *string    `json:"payment_qr"`  // image of the collector's payment QR, if they added one
	RemindedAt  *time.Time `json:"reminded_at"` // when the collector last sent reminders
}

// OwnerGoingInput says whether the trip's owner is going or only organising.
type OwnerGoingInput struct {
	Going *bool `json:"going"`
}

// PoolRemindResponse says how many people were reminded to pay into the pool.
type PoolRemindResponse struct {
	Reminded int `json:"reminded"`
}

// PoolQRInput sets (https:// image URL) or clears (null or "") the pool's payment QR.
type PoolQRInput struct {
	PaymentQR *string `json:"payment_qr"`
}

// Trip chat.

// ChatUser is who wrote a message; ID is nil for a deleted account ("Former member").
type ChatUser struct {
	ID       *uuid.UUID `json:"id"`
	Name     string     `json:"name"`
	PhotoURL *string    `json:"photo_url"`
}

// ChatMessage is a chat line: kind "text", or "joined"/"left" written when someone's access changes.
// Deleted is set only on tombstones returned by the poll, so open chats can drop them.
type ChatMessage struct {
	ID        uuid.UUID  `json:"id"`
	Seq       int64      `json:"seq"`
	Kind      string     `json:"kind"`
	User      ChatUser   `json:"user"`
	Body      string     `json:"body"`
	ClientID  *uuid.UUID `json:"client_id,omitempty"`
	WrittenAt *time.Time `json:"written_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	Deleted   bool       `json:"deleted,omitempty"`
}

type ChatPage struct {
	Messages []ChatMessage `json:"messages"`
	HasMore  bool          `json:"has_more"`
}

type ChatPostInput struct {
	Body      string     `json:"body"`
	ClientID  *uuid.UUID `json:"client_id"`
	WrittenAt *time.Time `json:"written_at"`
}

type ChatReadInput struct {
	Seq int64 `json:"seq"`
}

type ModPerson struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Email       string    `json:"email"`
	Status      string    `json:"status"`
	IsModerator bool      `json:"is_moderator"`
}

type ModSubject struct {
	Title    *string    `json:"title"`
	IsPublic *bool      `json:"is_public"`
	Body     *string    `json:"body"`
	TripID   *uuid.UUID `json:"trip_id"`
	Person   *ModPerson `json:"person"`
}

type ModReport struct {
	ID          uuid.UUID   `json:"id"`
	SubjectType string      `json:"subject_type"`
	SubjectID   uuid.UUID   `json:"subject_id"`
	Reason      string      `json:"reason"`
	Details     *string     `json:"details"`
	Status      string      `json:"status"`
	CreatedAt   time.Time   `json:"created_at"`
	Reporter    ModPerson   `json:"reporter"`
	Subject     *ModSubject `json:"subject"`
	HandledBy   *ModPerson  `json:"handled_by"`
	HandledAt   *time.Time  `json:"handled_at"`
}

type ResolveReportInput struct {
	Status string `json:"status"`
}

type RestrictInput struct {
	Reason   string     `json:"reason"`
	Note     *string    `json:"note"`
	ReportID *uuid.UUID `json:"report_id"`
}

type ModAction struct {
	ID        uuid.UUID  `json:"id"`
	Action    string     `json:"action"`
	Reason    *string    `json:"reason"`
	Note      *string    `json:"note"`
	ReportID  *uuid.UUID `json:"report_id"`
	Moderator *ModPerson `json:"moderator"`
	CreatedAt time.Time  `json:"created_at"`
}

type ModTripItem struct {
	ID          uuid.UUID `json:"id"`
	Title       string    `json:"title"`
	Description *string   `json:"description"`
	CoverImage  *string   `json:"cover_image"`
	Owner       ModPerson `json:"owner"`
	ChangedAt   time.Time `json:"changed_at"`
}

type ModCommentItem struct {
	ID        uuid.UUID `json:"id"`
	Body      string    `json:"body"`
	TripID    uuid.UUID `json:"trip_id"`
	TripTitle string    `json:"trip_title"`
	Author    ModPerson `json:"author"`
	ChangedAt time.Time `json:"changed_at"`
}

type ModLatest struct {
	Trips    []ModTripItem    `json:"trips"`
	Comments []ModCommentItem `json:"comments"`
}

type AppealInput struct {
	Body string `json:"body"`
}

type RejectAppealInput struct {
	Note string `json:"note"`
}

type MyAppeal struct {
	Status       string     `json:"status"`
	CreatedAt    time.Time  `json:"created_at"`
	ResponseNote *string    `json:"response_note"`
	HandledAt    *time.Time `json:"handled_at"`
}

type RestrictionSubject struct {
	Type   string     `json:"type"`
	ID     uuid.UUID  `json:"id"`
	TripID *uuid.UUID `json:"trip_id"`
	Title  *string    `json:"title"`
	Body   *string    `json:"body"`
}

type Restriction struct {
	Status      string              `json:"status"`
	Reason      string              `json:"reason"`
	Note        *string             `json:"note"`
	Since       time.Time           `json:"since"`
	Subject     *RestrictionSubject `json:"subject"`
	Appeal      *MyAppeal           `json:"appeal"`
	CanAppeal   bool                `json:"can_appeal"`
	CanAppealAt *time.Time          `json:"can_appeal_at"`
}

type ModAppeal struct {
	ID        uuid.UUID   `json:"id"`
	User      ModPerson   `json:"user"`
	Body      string      `json:"body"`
	CreatedAt time.Time   `json:"created_at"`
	Reason    *string     `json:"reason"`
	Note      *string     `json:"note"`
	History   []ModAction `json:"history"`
}

// ─── Web push ────────────────────────────────────────────────────────────────

type PushKeyResponse struct {
	Enabled   bool   `json:"enabled"`
	PublicKey string `json:"public_key,omitempty"`
}

// PushSubscriptionInput is the browser's PushSubscription.toJSON(), as sent by the web app.
type PushSubscriptionInput struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

type PushUnsubscribeInput struct {
	Endpoint string `json:"endpoint"`
}

// ─── To-dos ─────────────────────────────────────────────────────────────────

// TodoInput creates or edits a trip to-do. assignee_id must be the owner or an accepted member.
type TodoInput struct {
	Title      string     `json:"title"`
	AssigneeID *uuid.UUID `json:"assignee_id"`
	DueDate    *Date      `json:"due_date"`
}

type Todo struct {
	ID        uuid.UUID  `json:"id"`
	Title     string     `json:"title"`
	Assignee  *ChatUser  `json:"assignee,omitempty"`
	DueDate   *Date      `json:"due_date,omitempty"`
	Done      bool       `json:"done"`
	DoneAt    *time.Time `json:"done_at,omitempty"`
	DoneBy    *uuid.UUID `json:"done_by,omitempty"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// ─── Usage (moderators) ─────────────────────────────────────────────────────

type UsageCount struct {
	Event      string `json:"event"`
	Total      int64  `json:"total"`
	Last7Days  int64  `json:"last_7_days"`
	Last30Days int64  `json:"last_30_days"`
}

// UsageStep: of the trips that had From, how many went on to have To.
type UsageStep struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Count int64  `json:"count"`
}

type UsageReport struct {
	Events []UsageCount `json:"events"`
	Funnel []UsageStep  `json:"funnel"`
}

// ─── Phone-alert settings ───────────────────────────────────────────────────

type MutedTrip struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
}

// AlertSettings: notification types and trips whose phone alerts are off (in-app notifications stay).
type AlertSettings struct {
	MutedTypes []string    `json:"muted_types"`
	MutedTrips []MutedTrip `json:"muted_trips"`
}

type TripMute struct {
	Muted bool `json:"muted"`
}

// PublicNameSetting: whether the caller keeps their name off a trip's public page. Organiser is set for
// the trip's owner, who is always shown.
type PublicNameSetting struct {
	Hidden    bool `json:"hidden"`
	Organiser bool `json:"organiser,omitempty"`
}

// CardLinkResponse is a trip's card code: the shareable link is /c/<code> on the web app.
// GuestLinkResponse is a guest's private link code (/g/<code>).
type GuestLinkResponse struct {
	Code string `json:"code"`
}

// GuestJoinResponse is a guest who signed in from their link and took over their spot (owner view).
type GuestJoinResponse struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	UserID    uuid.UUID `json:"user_id"`
	UserName  string    `json:"user_name"`
	CreatedAt time.Time `json:"created_at"`
}

// GuestJoinResult is where a guest lands after joining.
type GuestJoinResult struct {
	TripID uuid.UUID `json:"trip_id"`
}

// GuestMergeInput names who a guest's records move to.
type GuestMergeInput struct {
	UserID uuid.UUID `json:"user_id"`
}

// GuestPageResponse is what a guest sees from their private link: their own money and the plan. No ids,
// emails, surnames or other people's balances.
type GuestPageResponse struct {
	Guest        GuestPageGuest        `json:"guest"`
	Trip         TripCardTrip          `json:"trip"`
	Destinations []TripCardDestination `json:"destinations"`
	// Net counts repayments waiting to be confirmed, like the pay lines: + owed to the guest, - the guest owes.
	Net int64 `json:"net"`
	// Waiting is what the guest says they've repaid that the other person hasn't confirmed yet.
	Waiting int64 `json:"waiting"`
	// Viewer says who is looking, for the join button: "on_trip" (already on it), "removed", or "" (anyone else).
	Viewer   string           `json:"viewer,omitempty"`
	Pay      []GuestPay       `json:"pay"`
	Receive  []GuestReceive   `json:"receive"`
	Expenses []GuestExpense   `json:"expenses"`
	Plan     []GuestPlanEntry `json:"plan"`
	Going    []GuestPerson    `json:"going"`
}

type GuestPageGuest struct {
	Name string `json:"name"`
}

type GuestPay struct {
	ToName string `json:"to_name"`
	Amount int64  `json:"amount"`
	// A QR linked from another site; an uploaded QR's address names its uploader, so it's served at PaymentQRPath.
	PaymentQR     *string `json:"payment_qr,omitempty"`
	PaymentQRPath *string `json:"payment_qr_path,omitempty"`
	PaymentNote   *string `json:"payment_note,omitempty"`
}

type GuestReceive struct {
	FromName string `json:"from_name"`
	Amount   int64  `json:"amount"`
}

type GuestExpense struct {
	Title   string `json:"title"`
	Date    Date   `json:"date"`
	Amount  int64  `json:"amount"`
	MyShare int64  `json:"my_share"`
}

type GuestPlanEntry struct {
	Date     Date    `json:"date"`
	Time     *string `json:"time,omitempty"`
	Title    string  `json:"title"`
	Location *string `json:"location,omitempty"`
	Planned  bool    `json:"planned"`
}

type GuestPerson struct {
	Name string `json:"name"`
}

type CardLinkResponse struct {
	Code string `json:"code"`
}

// TripCardResponse is what a trip card shows, by its code. Shaped like the public trip response,
// but with no ids, people or money beyond a per-person figure the trip already shows publicly.
type TripCardResponse struct {
	Trip          TripCardTrip          `json:"trip"`
	Destinations  []TripCardDestination `json:"destinations"`
	Travellers    int                   `json:"travellers"`
	CostPerPerson *int64                `json:"cost_per_person,omitempty"`
}

type TripCardTrip struct {
	Title string `json:"title"`
	// A cover linked from another site. An uploaded cover's address names its uploader, so it's
	// served through CoverPath instead.
	CoverImage    *string `json:"cover_image"`
	CoverPath     *string `json:"cover_path,omitempty"`
	TripType      *string `json:"trip_type"`
	StartLocation *string `json:"start_location"`
	StartDate     *Date   `json:"start_date"`
	EndDate       *Date   `json:"end_date"`
	Currency      string  `json:"currency"`
}

type TripCardDestination struct {
	Name      string `json:"name"`
	SortOrder int32  `json:"sort_order"`
}
