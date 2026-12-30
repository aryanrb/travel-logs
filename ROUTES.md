# Travel Service — API Reference (Phase 1)

Backend for the Travel Logging platform. Go + Echo + Postgres. This document is
the contract for the frontend.

## Conventions

- **Base path:** `/v1` (e.g. `http://localhost:8080/v1/trips`).
- **Auth:** send `Authorization: Bearer <token>` on every route except
  `POST /v1/auth/google` (the only way to sign up or log in) and the public ones.
  The token comes back from it and lasts 7 days.
- **Success envelope:** `{ "success": true, "payload": <data> }`.
- **Error envelope:** `{ "success": false, "message": "<reason>" }` with an HTTP
  status: `400` bad input, `401` not logged in / bad token, `403` wrong role,
  `404` not found, `409` duplicate, `422` validation, `500` server.
- **Money:** every amount (`amount`, `cost_amount`, share amounts, settlement
  amount) is an **integer in minor units** — cents/paisa. `NPR 1,500.00` → `150000`.
  Never send decimals. Splits always reconcile exactly to the total.
- **Dates:** `"YYYY-MM-DD"` (e.g. `"2026-10-27"`). Timestamps (`depart_at`) are
  RFC3339 (`"2026-10-27T14:30:00Z"`). Time-of-day on entries is a plain string
  `"HH:MM"`.
- **Roles:** `owner` (creator, full control), `collaborator` (adds/edits own
  content & expenses), `viewer` (read-only). Enforced on the backend.
- **Party reference** (payer / share / settlement side) — send **exactly one**
  identity:
  ```json
  { "user_id": "<uuid>" }                                  // a platform user
  { "external_id": "<uuid>" }                              // existing external payer
  { "external_name": "Local Guide", "external_contact": "+977..." }  // new/reused external payer (payers & settlements only)
  ```

---

## Auth & profile

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/v1/auth/google` | public | Google sign-in/up. Body `{id_token}` (ID token from the Google Sign-In SDK). Verified against `GOOGLE_CLIENT_ID`; existing email logs in, new email signs up. Returns `{token, user}`. |
| GET | `/v1/me` | user | Current user profile `{id, name, email, photo_url, bio, is_moderator, created_at}`, plus `restriction` `{status, reason, note, since, subject, appeal, can_appeal, can_appeal_at}` while suspended or banned (omitted when active). Only `/me` returns `is_moderator`, `created_at` and `restriction`. |
| PUT | `/v1/me` | user | Update profile. Body `{name, photo_url?, bio?}`. `photo_url` must be an `https://` URL; `""` clears it. `bio` ≤ 160 chars; `""` clears it. (PUT /me is a partial update: an omitted `photo_url` or `bio` is left as it is.) |
| PUT | `/v1/me/payment` | user | How you like to be paid back. Body `{payment_qr?, payment_note?}`; both are replaced, and an empty or missing value clears that one. `payment_qr` must be an `https://` image URL; `payment_note` ≤ 120 chars (e.g. "Khalti 98XXXXXXXX"). `GET /v1/me` returns both. Never shown on public pages. |

`user` object: `{ id, name, email, photo_url, bio }`.

---

## Trips

| Method | Path | Role | Description |
|---|---|---|---|
| POST | `/v1/trips` | user | Create a trip. Returns the trip. Creator becomes owner. |
| GET | `/v1/trips` | user | List my trips: `{ owned: [trip], shared: [{trip, role}] }`. |
| GET | `/v1/trips/:id` | viewer+ | Trip detail `{ trip, destinations, your_role }`. |
| PUT | `/v1/trips/:id` | owner | Update trip fields. |
| DELETE | `/v1/trips/:id` | owner | Delete trip and ALL its content (confirm on the frontend). |
| POST | `/v1/trips/:id/publish` | owner | Body `{is_public, show_costs_public}`. |
| POST | `/v1/trips/:id/archive` | owner | Soft-archive (sets `archived_at`). |
| POST | `/v1/trips/:id/unarchive` | owner | Undo archive (clears `archived_at`). |
| PUT | `/v1/trips/:id/budget` | owner | Replace the whole budget (one tx). Body `{budget_amount?, category_budgets: [{category, amount}]}`. Returns the trip. |
| GET | `/v1/trips/:id/activity` | viewer+ | Activity feed. Query `?before=<RFC3339>`. Returns `{events: [...]}`, newest first, max 50. |
| GET | `/v1/trips/:id/payment-details` | viewer+ | How the trip's owner and accepted members like to be paid back: `[{user_id, payment_qr?, payment_note?}]`, only those who set something. |
| POST | `/v1/trips/:id/destinations` | owner | Add a destination. Body `{name, arrival_date?, sort_order?}`. |
| DELETE | `/v1/trips/:id/destinations/:destID` | owner | Remove a destination. |

Every **trip object** (owned/shared list, detail, and POST/PUT/budget responses)
includes `owner_name` (no email), `budget_amount` (or null), `category_budgets`
(`[]` when none), `start_lat`/`start_lng`, `owner_going`, and `headcount`:
`{members, going, maybe, spots}`. `members` = accepted participants plus the owner
unless only organising; `going`/`maybe`/`spots` come from the invite link (owner
counted in `going` likewise) and are null when the trip has no active link.
Destinations include `lat`/`lng`.
Budget `category` must be one of: food, transportation, accommodation, activities,
shopping, groceries, entertainment, health, tickets, miscellaneous (the names expenses are filed under).
The old names `transport`, `fees` and `other` are still accepted and stored under the new ones.
422 for invalid amounts, duplicate or unknown categories.

**Trip create/update body:**
```json
{
  "title": "Nepal 2026",
  "cover_image": "https://...",       // optional; must be https://, "" clears it
  "description": "...",               // optional
  "start_date": "2026-03-01",         // optional
  "end_date": "2026-03-10",           // optional
  "start_location": "Kathmandu",      // optional
  "trip_type": "trekking",            // optional
  "currency": "NPR",                  // optional, defaults to USD
  "start_lat": 27.7172,               // optional map pin (−90..90); set wins over name lookup
  "start_lng": 85.3240                // optional map pin (−180..180)
}
```
Destination body also accepts `lat`/`lng` (same ranges; a set pin skips the
name lookup).

---

## Participants & invitations

| Method | Path | Role | Description |
|---|---|---|---|
| POST | `/v1/trips/:id/participants` | owner | Invite. Body `{role, user_id?, invited_email?}` — exactly one of user_id/invited_email. `role` ∈ `collaborator`/`viewer`. Returns pending participant with `invite_token`. The invitee (or the account using that email) gets a `trip_invite` notification. A user who was removed or declined can be invited again; **409** if they're already invited or on the trip. |
| GET | `/v1/trips/:id/participants` | viewer+ | List participants with name/email/role/status. |
| PUT | `/v1/trips/:id/participants/:pid/role` | owner | Change role. Body `{role}`. |
| DELETE | `/v1/trips/:id/participants/:pid` | owner | Revoke access (status → `revoked`; history kept). |
| POST | `/v1/trips/:id/participants/:pid/replace` | owner | Replace a member who rejoined with a new account. Body `{to_user_id}` — the owner or an accepted participant. In one tx: moves expenses paid, shares (added together where both accounts share a cost; that expense becomes `custom`), settlements (ones between the two accounts are deleted) and the pool collector to `to_user_id`, then revokes `:pid`. Balances are unchanged. Returns `{expenses_paid, shares, settlements, settlements_removed, pool_collector}`. **400** if `:pid` never joined or the target isn't on the trip. |
| POST | `/v1/invites/accept` | user | Accept an invite. Body `{token}`. Invitee must be logged in. Notifies the owner (`invite_accepted`). |
| POST | `/v1/invites/decline` | user | Decline a pending invite. Body `{token}`. The invitation is removed (so they can be invited again) and the owner is notified (`invite_declined`). |
| GET | `/v1/me/invites` | user | Pending invitations addressed to you, by account or by your email, newest first: `{invites: [{id, token, role, created_at, trip: {id,title,cover_image,start_date,end_date}, invited_by: {id,name,photo_url}}]}`. Accept or decline with the `token`. |

Status values: `pending`, `accepted`, `revoked`. Access is granted only once
`accepted`. An invite addressed to a specific `user_id` can only be accepted by
that user.

---

## RSVP invite links

One shareable link per trip (alongside the email invitations above). People open
it and reply **Going / Maybe / Can't go**.

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/v1/trips/:id/guests/:guestId/link` | collaborator+ | A guest's private link code `{code}` (22 characters), made the first time and reused after. The web app shares it as `/g/<code>`. |
| POST | `/v1/trips/:id/guests/:guestId/merge` | owner | Body `{user_id}`: hand a guest's expenses, shares and repayments to the owner or an accepted member (shares on one cost are added together and the split becomes custom; repayments between them are dropped), then remove the guest. Balances stay the same. **400** when that person isn't on the trip. |
| GET | `/v1/trips/:id/guest-joins` | owner | Guests who joined from their link and haven't been undone: `[{id, name, user_id, user_name, created_at}]`, newest first. |
| POST | `/v1/trips/:id/guest-joins/:joinId/undo` | owner | Undo a guest join: everything the account holds on the trip (including what it added since) goes back to a guest with the original name and contact (`"Name (2)"` if that name is taken now), and the account is removed. **404** if already undone; **409** while the account collects the trip's pool. |
| POST | `/v1/guests/:code/join` | signed in | Take over a guest's spot from their link: become a member (viewer, or the role of a pending invite), the guest's money records move to you, the guest and their link are gone, and the owner gets a `guest_joined` notification (`detail` = the guest's name). Returns `{trip_id}`. **409** when already on the trip (owner or accepted member); **403** when removed from it; **404** for a dead link. |
| POST | `/v1/trips/:id/guests/:guestId/link/reset` | owner | A new code `{code}` for the guest; the old link stops working. |
| GET | `/v1/trips/:id/card-link` | viewer+ | The trip's card code `{code}`, or **404** when it has none. |
| POST | `/v1/trips/:id/card-link` | viewer+ | The trip's picture-card code `{code}` (22 characters), made the first time and reused after. The web app shares it as `/c/<code>`. **422** until the trip has ended (its end date is before today in `REMINDER_TZ`). |
| DELETE | `/v1/trips/:id/card-link` | owner | Turns the card link off (the code stops working; a new one is made next time). Nothing to do when there is none. |
| GET | `/v1/trips/:id/invite-link` | owner, collaborator | `{token, active, join_mode, spots, reply_by, role, message}`. **404** when the trip has no link yet. |
| PUT | `/v1/trips/:id/invite-link` | owner | Create or update. Body `{active, join_mode, spots\|null, reply_by\|null, role, message}`. Returns the link. |
| POST | `/v1/trips/:id/invite-link/reset` | owner | Rotate the token (old one stops working; replies kept). Returns the link. |
| GET | `/v1/trips/:id/rsvps` | owner | `{rsvps: [{id, user_id, name, photo_url, status, replied_at}]}`. |
| POST | `/v1/trips/:id/rsvps/:rsvpId/approve` | owner | Approve a `requested` reply → going (or waitlist if full) / maybe per what they chose. |
| DELETE | `/v1/trips/:id/rsvps/:rsvpId` | owner | Remove a reply; for a Going person also revokes access and promotes the waitlist. |
| PUT | `/v1/trips/:id/owner-going` | owner | Body `{going: bool}`. Whether the owner is going or only organising (trip field `owner_going`, default `true`). Stepping out promotes the waitlist. |
| GET | `/v1/join/:token?from=:userId` | public (optional auth) | Invitee view (see below). `from` is who shared the link. **404** when the token is unknown/turned off/reset. |
| PUT | `/v1/join/:token/rsvp` | user | Reply. Body `{status: going\|maybe\|declined, from?: userId}` (`from`: who shared the link; a collaborator is remembered as having invited them). Returns `{status, trip_id}` — `status` is what actually happened (may be `waitlist` or `requested`). |

- **Going** → accepted participant with the link's `role` (counts against `spots`).
- **Maybe** → accepted viewer (read access, no spot, not in expense splits).
- **Can't go** → recorded only; changing away from Going revokes access.
- `join_mode`: `anyone`, `friends` (owner's friends only, else 403), `approval` (going/maybe become `requested` until approved).
- `spots` caps Going, **the owner included** while `owner_going` is true (Going counts and `going_people` include them, first); overflow becomes `waitlist`; a freed spot auto-promotes the earliest waitlisted person (notified `waitlist_promoted`).
- Past `reply_by` → link closed to replies (403); `active:false` → link `404`s.
- Blocked people (either direction) can't reply.

`GET /join/:token` returns: `{trip:{id,title,cover_image,description,start_date,end_date,
start_location,trip_type,currency}, destinations:[name], organiser:{name,photo_url},
message, join_mode, spots, reply_by, closed, counts:{going,maybe}, going_people:
[{name,photo_url}] (≤8), planned_cost_per_person?, my_rsvp?}`. `planned_cost_per_person`
= the pool's per_person, else budget ÷ max(1, going); omitted when neither exists.
`my_rsvp` only when signed in and replied. `invited_by:{name,photo_url}` only when
`from` is a collaborator on the trip (the owner is already `organiser`; anyone else is ignored).

---

## People — profiles, follows, friends, blocks, reports

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/v1/users/:id/profile` | public (optional auth) | `{user:{id,name,photo_url,bio,created_at}, stats:{trips,followers,following,friends}, trips:[...explore items...], relationship}`. **404** if that user blocked you (or unknown). Never includes email. `stats.trips` = public trips only. |
| POST / DELETE | `/v1/users/:id/follow` | user | Follow / unfollow (idempotent). Can't follow yourself or someone blocked either way. New follow notifies them. |
| POST | `/v1/users/:id/friend` | user | Send a request, or **accept theirs** if they already asked. Notifies `friend_request` / `friend_accepted`. |
| DELETE | `/v1/users/:id/friend` | user | Cancel your request, decline theirs, or unfriend. |
| GET | `/v1/me/friends` | user | `{friends, incoming, outgoing}` — each `[{id,name,photo_url}]`. |
| POST / DELETE | `/v1/users/:id/block` | user | Block / unblock. Blocking ends any friendship, request and follows **both ways**. |
| GET | `/v1/me/blocked` | user | `{users: [{id,name,photo_url}]}`. |
| GET | `/v1/users/search?q=` | user | People whose name contains `q`, or whose email is exactly `q`: `{users: [{id,name,photo_url}]}`, at most 20. Never returns emails; leaves out you and anyone blocked either way. Fewer than 2 characters returns `[]`. |
| POST | `/v1/reports` | user | Body `{subject_type: user\|trip\|comment, subject_id, reason, details?}`. `reason` ∈ spam/harassment/inappropriate/misleading/other; `details` required when `other`. Stored in a moderation queue (reporter never revealed). |

`relationship` (null signed-out or viewing yourself): `{following, follows_you,
friend: none\|requested\|incoming\|friends, blocked}`. When **you** blocked them,
the profile returns with `blocked:true` and empty `trips` (so the UI can offer
Unblock). Blocks are enforced **both directions** across Explore, profiles, the
Following feed, invite replies, comments and notifications.

---

## Trip chat

One group chat per trip, for everyone with access (owner, collaborators, viewers — including people who
replied Going or Maybe on the invite link). Plain text, 1–2000 characters. `seq` orders messages (arrival
order) and is the only cursor.

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/v1/trips/:id/messages` | any role | Latest 50, oldest first: `{messages, has_more}`. |
| GET | `/v1/trips/:id/messages?before=:seq` | any role | The 50 before `seq`. |
| GET | `/v1/trips/:id/messages?after=:seq` | any role | The poll: everything after `seq`, including deleted messages as `{id, seq, deleted: true}` tombstones. Up to 500. |
| POST | `/v1/trips/:id/messages` | any role | Body `{body, client_id?, written_at?}` → 201 the message. A repeated `client_id` returns the stored message. `written_at` (device time, for messages sent after waiting offline) is kept only within the last 7 days. **403** on archived trips. |
| DELETE | `/v1/trips/:id/messages/:messageId` | author, or owner | Deletes for everyone (the poll returns a tombstone). |
| POST | `/v1/trips/:id/messages/read` | any role | Body `{seq}`: read up to there (never moves back). |

Message: `{id, seq, kind: text|joined|left, user:{id,name,photo_url}, body, client_id?, written_at?,
created_at, deleted?}`. `joined`/`left` lines are written automatically when someone's access starts or
ends. `GET /v1/trips/:id` includes `chat_unread`: others' text messages after your read position.

## Comments & questions (public trips)

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/v1/public/trips/:id/comments?cursor=` | public (optional auth) | `{comments: [{id, author:{id,name,photo_url}, body, created_at, edited_at, parent_id}], next_cursor}`. Oldest first, replies interleaved (group by `parent_id`). Hides comments by people you've blocked or who blocked you. |
| POST | `/v1/public/trips/:id/comments` | user | Body `{body, parent_id?}`. `body` trimmed, 1–1000 chars. `parent_id` must be a **top-level** comment on the same trip (replies are one level). Only on public trips; blocked people can't comment. Returns the comment. |
| PUT | `/v1/comments/:id` | author | Body `{body}`. Sets `edited_at`. |
| DELETE | `/v1/comments/:id` | author or trip owner | Deleting a top-level comment deletes its replies. |

A new top-level comment notifies the trip owner (`comment`); a reply notifies the
parent's author (`comment_reply`). Both carry `comment_id`; you're never notified
about your own comment.

---

## Notifications

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/v1/me/notifications?cursor=` | user | `{notifications: [...], unread, next_cursor}`, **newest first**. `unread` = total unread (not just this page). Poll-friendly (indexed on `(user_id, read, created_at)`). |
| POST | `/v1/me/notifications/read` | user | Body `{ids?: [...]}`. Marks those read, or **all** when `ids` is absent/empty. |

### Phone alerts (web push)

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/v1/push/key` | user | `{enabled, public_key?}`. `enabled` is false when the server has no VAPID keys; the app then hides the alerts switch. |
| POST | `/v1/me/push-subscriptions` | user (also while suspended) | Body: the browser's `PushSubscription.toJSON()`, `{endpoint, keys: {p256dh, auth}}`. Upserts on `endpoint`: a browser already saved for another account moves to the caller. **400** while push is off or for a non-https endpoint; **422** when the endpoint isn't on a known push service (`fcm.googleapis.com`, `android.googleapis.com`, `*.push.services.mozilla.com`, `*.push.apple.com`, `*.notify.windows.com`). |
| DELETE | `/v1/me/push-subscriptions` | user (also while suspended) | Body `{endpoint}`. Forgets that browser if it's the caller's. |

Every notification below is also pushed, best-effort and in the background, to each of the
recipient's saved browsers as `{title, body, url, tag}` (title = trip title or "Travelog", `url` = the
page to open, `tag` = notification id). A `404`/`410` from the push service deletes that browser.
Configure with `VAPID_PUBLIC_KEY`, `VAPID_PRIVATE_KEY`, `VAPID_SUBJECT` (`make vapid-keys` prints a pair).

Each notification: `{id, type, actor: {id,name,photo_url} | null, trip: {id,title,currency?,start_date?}
| null, comment_id, rsvp_status, subject_id?, amount?, created_at, read}`. `subject_id` is what
it's about, so it can be acted on in place: the participant (`trip_invite`), the RSVP
(`rsvp_request`) or the settlement (`settlement_pending`, `settlement_confirmed`,
`pool_contribution`). Notifications from people you've
since blocked (either direction) are hidden from the list.

| `type` | Sent to | When |
|---|---|---|
| `rsvp` | organiser | someone replies (with `rsvp_status`) |
| `rsvp_request` | organiser | a reply needs approval |
| `waitlist_promoted` | the promoted person | a spot opened up (no actor) |
| `comment` | trip owner | new top-level comment |
| `comment_reply` | parent comment's author | a reply |
| `friend_request` | them | a friend request |
| `friend_accepted` | the requester | their request was accepted |
| `follow` | them | a new follower |
| `like` | trip owner | a like |
| `pool_contribution` | collector | a member says they've paid in (pending) |
| `pool_started` | each member who pays in | the owner set up a trip pool |
| `pool_reminder` | each member who still owes | the collector sent a reminder |
| `settle_reminder` | each account holder who still owes (pending repayments count as paid; never the pool collector) | from the day after the trip's `end_date`, every 4 days, at most 3 times, while they owe; trips that ended over 30 days ago or are archived are skipped. Carries `amount`. No actor. |
| `trip_starting` | accepted members, and the owner unless only organising | the day before `start_date` (or on the day if missed); again if the date moves. No actor. |
| `pool_due` | pool payers whose confirmed + pending payments don't cover their share | the day before the pool's `due_date`, once per due date. Carries `amount` (what's left). No actor. |
| `todo_assigned` | the person a to-do is given to (not if they gave it to themselves) | on create, or when it's given to someone new while still open. Carries `subject_id` (the to-do) and `detail` (its title). |
| `todo_due` | the person an open to-do is given to | the day before its `due_date`, once per due date (again if the date moves). Carries `subject_id` and `detail` (the title). No actor. |
| `budget_near` | everyone going, except whoever saved the expense | spending reaches 90% of the trip budget or a category budget. Once per budget amount (changing a budget re-arms it). Carries `amount` (the budget) and, for a category budget, `detail` (the category). No actor. |
| `budget_over` | as `budget_near` | spending passes the budget; same once-per-amount rule (jumping straight past also uses up `budget_near`). |

Reminders run hourly in-process, 08:00–20:00 in `REMINDER_TZ` (default `Asia/Kathmandu`), and on
`POST /v1/internal/reminders` with header `X-Cron-Secret: $CRON_SECRET` (for hosts that sleep when
idle; **404** unless `CRON_SECRET` is set, **401** for a wrong secret). Returns
`{settle, starting, pool_due, todo_due, quiet?}`. Each reminder is claimed in the database first, so overlapping
runs never send one twice. Money reminders carry `amount` (minor units) and the notification's
`trip` includes `currency` and `start_date` for wording.
| `settlement_pending` | receiver (or the owner, for someone without an account) | a repayment waits for them to confirm it |
| `settlement_confirmed` | the payer | their repayment was confirmed |
| `trip_invite` | the invitee | they were invited to a trip |
| `invite_accepted` | trip owner | an invitation was accepted |
| `invite_declined` | trip owner | an invitation was declined |

Never fired for your own actions, or involving someone blocked either way. The web
app ignores unknown types, so new ones are safe to add.

---

## Timeline entries

| Method | Path | Role | Description |
|---|---|---|---|
| POST | `/v1/trips/:id/entries` | collaborator+ | Create a day entry. |
| GET | `/v1/trips/:id/entries` | viewer+ | List entries (chronological). |
| PUT | `/v1/trips/:id/entries/:eid` | owner, or collaborator who created it | Update entry. |
| DELETE | `/v1/trips/:id/entries/:eid` | owner, or collaborator who created it | Delete entry (attached entry-photos cascade). |

**Entry body:**
```json
{
  "title": "Visited Durbar Square",
  "description": "...",          // optional
  "entry_date": "2026-03-02",    // required
  "entry_time": "14:30",         // optional "HH:MM"
  "location": "Patan",           // optional
  "lat": 27.6727,                // optional map pin (−90..90)
  "lng": 85.3250,                // optional map pin (−180..180)
  "expense": { ...expense body... } // optional: records an expense linked to this
                                    // entry in the same transaction (see Expenses)
}
```
Each entry records `created_by` and `last_modified_by`.

---

## Photos

| Method | Path | Role | Description |
|---|---|---|---|
| POST | `/v1/trips/:id/photos` | collaborator+ | Add a photo (URL). Body `{url, entry_id?, caption?, taken_date?}`. If `entry_id` set it must belong to the trip. |
| GET | `/v1/trips/:id/photos` | viewer+ | Trip gallery. |
| DELETE | `/v1/trips/:id/photos/:pid` | owner, or collaborator who added it | Delete a photo. |

> Upload itself is out of scope — the API stores a URL. Wire your storage/CDN on
> the frontend (or add an upload endpoint later) and pass the resulting URL.

---

## Transportation

| Method | Path | Role | Description |
|---|---|---|---|
| POST | `/v1/trips/:id/transportation` | collaborator+ | Record a journey. |
| GET | `/v1/trips/:id/transportation` | viewer+ | List journeys. |
| PUT | `/v1/trips/:id/transportation/:tid` | owner, or collaborator who created it | Update. |
| DELETE | `/v1/trips/:id/transportation/:tid` | owner, or collaborator who created it | Delete. |

**Transport body:**
```json
{
  "type": "flight",              // required: walking/bicycle/car/taxi/bus/train/flight/boat/other...
  "start_point": "KTM",          // optional
  "destination": "PKR",          // optional
  "depart_at": "2026-03-02T09:00:00Z", // optional RFC3339
  "distance_km": 200.5,          // optional
  "duration_min": 35,            // optional
  "cost_amount": 500000,         // optional, minor units
  "entry_id": "<uuid>",          // optional link to a timeline entry
  "expense_id": "<uuid>",        // optional link to an expense (avoids double-counting)
  "notes": "...",                // optional
  "start_lat": 27.7172,          // optional map pins (−90..90 / −180..180)
  "start_lng": 85.3240,
  "destination_lat": 28.2096,
  "destination_lng": 83.9856
}
```
If a journey's cost is tracked as an expense, create the expense and set
`expense_id` here — summaries count expenses only, so nothing is double-counted.

---

## Expenses

The core rule: **paid_by**, **recorded_by**, and **shared_among** are three
separate things. The recorder (current user) must be owner/collaborator; the
payer can be anyone (incl. a viewer or a non-member external person); only the
parties you list in `shared_among` owe a share.

| Method | Path | Role | Description |
|---|---|---|---|
| POST | `/v1/trips/:id/expenses` | collaborator+ | Record an expense. Returns `{expense, paid_by, shares}`. |
| GET | `/v1/trips/:id/expenses` | viewer+ | List expenses. |
| GET | `/v1/trips/:id/expenses/:eid` | viewer+ | One expense with resolved payer + shares. |
| PUT | `/v1/trips/:id/expenses/:eid` | owner, or collaborator who recorded it | Update (recomputes shares). |
| DELETE | `/v1/trips/:id/expenses/:eid` | owner, or collaborator who recorded it | Delete. |
| GET | `/v1/trips/:id/external-payers` | viewer+ | List external payers for this trip. |
| POST | `/v1/trips/:id/external-payers` | collaborator+ | Create/reuse an external payer. Body `{name, contact?}`. |

**Expense body:**
```json
{
  "title": "Lunch",
  "amount": 200000,               // minor units, required > 0
  "currency": "NPR",              // optional, defaults to trip currency
  "category": "food",             // optional
  "date": "2026-03-02",           // required
  "paid_by": { "external_name": "Local Guide" },   // a party reference
  "split_method": "equal",        // "equal" | "custom"
  "shared_among": [
    { "user_id": "<uuid>" },
    { "user_id": "<uuid>" },
    { "user_id": "<uuid>" },
    { "user_id": "<uuid>" }
  ],
  "notes": "...",                 // optional
  "receipt_url": "https://...",   // optional
  "entry_id": "<uuid>"            // optional link to a timeline entry; must belong
                                  // to the trip. On PUT, omitting it clears the link.
}
```

Split rules:
- **equal** — `amount` is divided evenly; any odd minor units go to the first
  parties so the shares always sum to `amount`. (`shared_among` amounts ignored.)
- **custom** — give each share **either** an `amount` (all shares; must sum to
  `amount`) **or** a `percent` (all shares; must sum to 100, converted to exact
  minor units). Don't mix the two.
- The payer is included in the split only if you add them to `shared_among`.

**Response shape** (`POST`/`GET`/`PUT` single):
```json
{
  "expense": { ...expense row... },
  "paid_by": { "type": "external", "id": "<uuid>", "name": "Local Guide" },
  "shares": [ { "party": {"type":"user","id":"<uuid>","name":"Asha"}, "amount": 50000 } ]
}
```

---

## Settlements & balances

| Method | Path | Role | Description |
|---|---|---|---|
| GET | `/v1/trips/:id/balances` | viewer+ | Net balance per party. |
| GET | `/v1/trips/:id/settlements` | viewer+ | List settlements (repayments & pool contributions). |
| POST | `/v1/trips/:id/settlements` | collaborator+ | Record a settlement. |
| POST | `/v1/trips/:id/settlements/:sid/confirm` | receiver or owner (contribution: collector only) | Mark a `pending` settlement `completed`. |
| DELETE | `/v1/trips/:id/settlements/:sid` | owner, or collaborator who recorded it (contribution: collector only) | Delete a settlement. |

**Settlement body:**
```json
{
  "from": { "user_id": "<uuid>" },      // who paid
  "to":   { "external_name": "Local Guide" }, // who received it
  "amount": 200000,                     // minor units
  "settled_date": "2026-03-05",
  "status": "completed",                // "completed" (default) | "pending"
  "kind": "repayment",                  // "repayment" (default) | "contribution" (to = pool collector)
  "notes": "..."
}
```
`kind` is returned on settlement responses. A **pending contribution** notifies
the collector (`pool_contribution`). Pool money is the collector's alone to manage:
only the collector can record a contribution for someone else or as `completed`,
confirm one, or delete one; not even the owner can. Anyone else may only record
their own contribution, which is stored `pending` (403 otherwise).

### Trip pool (optional)

Off by default — trips without a pool behave exactly as before. Balances are
unchanged: a contribution is a settlement to the collector, and a pool expense is
paid by the collector.

| Method | Path | Role | Description |
|---|---|---|---|
| GET | `/v1/trips/:id/pool` | viewer+ | `{enabled, collector_id, per_person, due_date, collected, spent, payment_qr, reminded_at}`. **404** when there's no pool. `collected` = completed contributions; `spent` = `from_pool` expenses. |
| PUT | `/v1/trips/:id/pool` | owner | Create/update. Body `{collector_id, per_person, due_date\|null}`. `collector_id` must be a current member with an account. Changing the collector clears `payment_qr`. |
| POST | `/v1/trips/:id/pool/remind` | collector | Notify everyone who still owes (`pool_reminder`): members who share costs and the owner unless only organising, minus the collector and anyone whose confirmed + pending payments cover their share. Returns `{reminded}`. **429** within 24 h of the last reminder. |
| PUT | `/v1/trips/:id/pool/qr` | collector | Body `{payment_qr}`: an `https://` image URL of the collector's payment QR, or `null`/`""` to remove it. Only the collector (not the owner) may set it. **404** when there's no pool. |
| DELETE | `/v1/trips/:id/pool` | owner | Turn the pool off (existing contributions/expenses are kept). |

Expenses accept `from_pool` (boolean) on create/update and return it; when `true`,
`paid_by` must be the collector.

**Balances response:**
```json
{
  "currency": "NPR",
  "balances": [
    {
      "party": { "type": "user", "id": "<uuid>", "name": "Asha" },
      "total_paid": 200000,
      "total_share": 50000,
      "settled_paid": 0,
      "settled_received": 0,
      "net": 150000     // + should receive, - owes, 0 settled
    }
  ]
}
```
`net = total_paid − total_share + settled_paid − settled_received`. Only
`completed` settlements move balances; a `pending` one does not. External payers
appear here too (e.g. a guide owed a reimbursement).

---

## Trip summary

| Method | Path | Role | Description |
|---|---|---|---|
| GET | `/v1/trips/:id/summary` | viewer+ | Aggregate stats for the trip. |

**Response:**
```json
{
  "currency": "NPR",
  "start_date": "2026-03-01",
  "end_date": "2026-03-10",
  "travel_days": 10,
  "destinations": [ ... ],
  "timeline_entries": 12,
  "photos": 40,
  "total_expenses": 1200000,
  "category_breakdown": [ { "category": "food", "total": 400000 } ],
  "transportation": [ { "type": "flight", "count": 2, "total_distance_km": 410 } ],
  "balances": [ ...same shape as /balances... ]
}
```

---

## Public trips, saving & discovery

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/v1/public/trips` | public (optional auth) | Discover public trips. See the Explore section below. Returns `{trips: [...], next_cursor}`. |
| GET | `/v1/public/trips/:id` | public | Public trip detail (404 if not public). `{trip, destinations, people: [{name, role}], entries, transportation, photos, budget}`. People = owner + accepted collaborators. Never exposes emails, user ids, `expense_id`, receipts, payers, shares, settlements or balances. `transportation.cost_amount` only when `show_costs_public`. `budget` is null unless `show_costs_public`, else `{currency, total, travellers, by_category, planned}` (totals exclude hidden expenses; `planned` = the trip's `budget_amount`). |
| GET | `/v1/public/guests/:code` | public | A guest's page from their private link (auth optional): `{guest: {name}, viewer?, waiting, trip: {title, cover_image, cover_path?, start_location, start_date, end_date, currency, …}, destinations, net, pay: [{to_name, amount, payment_qr?, payment_note?}], receive: [{from_name, amount}], expenses: [{title, date, amount, my_share}], plan: [{date, time?, title, location?, planned}], going: [{name}]}`. `guest.name` is the first name only. `net` is + when the guest is owed and, like `pay`, counts repayments waiting to be confirmed; `waiting` is what the guest has repaid that isn't confirmed yet. An uploaded `payment_qr` comes as `payment_qr_path` instead. With a bearer token, `viewer` is `on_trip` (owner or accepted member) or `removed`. `pay`/`receive` are the settle-up transfers involving the guest, worked out like the Balances screen (pool and pending repayments included). Names are first names; members who hid their name show as "A traveller". No ids, emails or other balances. **404** for an unknown or replaced code, or while the owner is suspended or banned. |
| GET | `/v1/public/guests/:code/qr/:n` | public | Pay line `n`'s uploaded payment QR (JPEG/PNG), streamed so its address stays private. **404** when that line has none. |
| GET | `/v1/public/guests/:code/cover` | public | The trip's uploaded cover for the guest page, streamed. **404** when there is none. |
| GET | `/v1/public/cards/:code` | public | A trip card by its code: `{trip: {title, cover_image, trip_type, start_location, start_date, end_date, currency}, destinations: [{name, sort_order}], travellers, cost_per_person?}`. No ids or names: an uploaded cover (its address names the uploader) comes as `cover_path` instead of `cover_image`. `cost_per_person` only when the trip is public and shows costs. For a public trip `travellers` counts like the public page (owner + collaborators); otherwise everyone on the trip. **404** for an unknown or turned-off code, or while the owner is suspended or banned. |
| GET | `/v1/public/cards/:code/cover` | public | The card's uploaded cover as a JPEG/PNG (up to 1200px wide), streamed so its address stays private. **404** when the card has no uploaded cover. |
| POST | `/v1/public/trips/:id/copy` | user | Copy a public trip into a new private trip you own. Body `{title, start_date}`. Shifts all dates; copies description/type/currency/start location/cover/destinations/entries/journeys. Does **not** copy photos, expenses, settlements, participants, external payers, `expense_id` or `cost_amount`. One tx. Returns the new trip. |
| PUT | `/v1/public/trips/:id/save` | user | Bookmark a public trip (idempotent; 404 if not public). |
| DELETE | `/v1/public/trips/:id/save` | user | Remove a bookmark (idempotent; 404 if not public). |
| POST | `/v1/public/trips/:id/like` | user | Like a public trip (idempotent; 404 if not public). Notifies the owner once (not for your own trip). |
| DELETE | `/v1/public/trips/:id/like` | user | Unlike (idempotent). |
| GET | `/v1/me/saved-trips` | user | Your saved trips, newest-saved first, public only. Same row shape as `/public/trips`. |

### Explore — `GET /v1/public/trips`

All query params are optional and combine with **AND**. Filtering, currency
conversion and sorting happen on the server so paging stays correct.

| Param | Meaning |
|---|---|
| `q` | Matches title, description, start location, destination names (case-insensitive). |
| `trip_type` | Exact match. |
| `destination` | Place name; matches start location or any destination (case-insensitive). |
| `min_days`, `max_days` | Whole days, **start and end both counted** (12–15 Nov = 4). Trips missing either date are excluded when either bound is set. |
| `min_cost_per_person`, `max_cost_per_person` | Minor units of `currency`. Trips with private costs are excluded whenever a cost bound is set. |
| `currency` | Sent only with a cost bound. Each trip's cost per person is converted into this currency before comparing (daily rates from open.er-api.com; approximate). |
| `sort` | `shortest`, `longest`, `soonest` (start date), `popular` (likes then saves). Default: newest first. Trips lacking the needed dates sort last. |
| `following` | `true` = only trips by people you follow (needs auth; ignored signed out). |
| `limit`, `cursor` | Paging (default `limit` 20, max 100). Response `next_cursor` is absent on the last page; pass it back as `cursor`. |

Each list item: `{ trip, destinations: [name], owner_name, cost_per_person,
cost_per_person_converted?, likes, liked_by_me, saves, saved_by_me, comments }`.
- `cost_per_person`: total spent ÷ travellers (minor units of the trip currency), or `null` when the owner keeps costs private.
- `cost_per_person_converted`: `{amount, currency}`, only when a different `currency` was requested (approximate; label it "≈").
- `likes`/`liked_by_me`/`saves`/`saved_by_me`: see Likes & saves.
- `comments`: comments on the trip, replies included, by active accounts only (also on profile trip lists).

Public trip objects carry `owner_id` (list items and detail) so the web app can
link owner names to `/u/<owner_id>`. Public trips and destinations carry
`start_lat`/`start_lng` and `lat`/`lng`; public entries carry `lat`/`lng` and
public journeys carry `start_lat`/`start_lng`/`destination_lat`/`destination_lng`,
so the web app can draw route and day maps.

**Likes & saves.** Every explore/profile list item and `GET /public/trips/:id`
carry `likes`, `liked_by_me`, `saves`, `saved_by_me`. `liked_by_me`/`saved_by_me`
are `false` when signed out; both public read endpoints take optional auth to fill
them. `sort=popular` orders by likes then saves.

## Activity feed

Every create/update/delete writes an event in the **same transaction** as the
change. `GET /v1/trips/:id/activity` returns:
```json
{ "events": [ {
  "id": "<uuid>", "trip_id": "<uuid>",
  "actor_id": "<uuid>", "actor_name": "Asha",
  "action": "created",                // created | updated | deleted
  "subject_type": "expense",          // entry|journey|expense|photo|settlement|participant|trip
  "subject_id": "<uuid>",             // for participants: the member's user id
  "data": { "title": "Dinner", "amount": 200000, "currency": "NPR" },
  "created_at": "2026-03-02T12:00:00Z"
} ] }
```
`data.amount`/`currency` are present for expenses and settlements. Page with
`?before=<RFC3339>` (the `created_at` of the oldest event you have).

## Expenses in another currency

Expense bodies (including nested expenses) accept `original_currency`,
`original_amount` (minor units of that currency) and `exchange_rate`
(trip-currency units per 1 original unit). Send **all three or none**; `rate > 0`
and `original_currency` must differ from the trip currency (else 422). `amount`
stays in the trip currency and drives splits and balances. All three are returned
on every expense response.

## Nested expense on entries & journeys

**Planned journeys.** Journeys take `planned` like activities (sent on create; on update it changes only
when sent). A planned journey's `cost_amount` is an estimate; it can't carry `expense` or `expense_id`
(422), and a journey with a linked expense can't go back to planned. Planned journeys, and journeys inside
a planned activity, are left out of the summary, the public page and copies; copied journeys start planned.

**Names on public trips.** A public trip shows the organiser in full and other members by first name
only. `GET`/`PUT /v1/trips/:id/public-name` with `{hidden}` lets a member appear as "A traveller"
instead; the organiser gets `{organiser: true}` and can't hide.

**Phone-alert settings.** `GET /v1/me/alert-settings` → `{muted_types: [type], muted_trips: [{id, title}]}`.
`PUT /v1/me/alert-settings` with `{muted_types}` replaces the list (snake_case names, at most 60).
`GET`/`PUT /v1/trips/:id/mute` (any member) reads or sets `{muted}` for that trip. A muted type or trip
still creates the in-app notification; only the phone push is skipped. Both writes are allowed while suspended.

**Similar trips.** `GET /v1/public/trips/:id/similar` (auth optional; **404** unless the trip is public)
returns `{trips: [...]}`: up to four other public trips in the Explore list shape, best first. Score: 3 per
shared destination name (case-insensitive), +2 same `trip_type`, +1 lengths within two days; a trip needs a
shared destination, or both the same type and a close length, to be suggested. Ties go to more likes + saves.
Blocked owners are left out for a signed-in viewer.

**Usage (moderators).** `GET /v1/mod/usage` returns `{events: [{event, total, last_7_days, last_30_days}],
funnel: [{from, to, count}]}`. Events are product milestones, each recorded at most once per trip and
holding only the event name, the trip id and the time (no user, no content): `trip_created`,
`trip_copied` (the new trip), `first_planned_activity`, `first_todo`, `pool_started`, `first_expense`,
`first_settlement`, `trip_settled` (nobody with an account owes anything; pending repayments count),
`trip_published`. A funnel step counts trips that reached `from` and later also `to`.

**To-dos.** `GET /v1/trips/:id/todos` (any member) lists the trip's shared to-do list, open items
first (soonest `due_date`, then oldest), done ones after. `POST` (collaborator+) takes
`{title, assignee_id?, due_date?}`: the title is 1–200 characters and the assignee must be the owner
or an accepted member (**422** otherwise). `PUT /v1/trips/:id/todos/:todoId` (collaborator+) replaces
the same fields. `POST /v1/trips/:id/todos/:todoId/done` with `{done: bool}` ticks it off or back on:
collaborator+, or the person it's given to. `DELETE` (owner, or the collaborator who added it). Items
are `{id, title, assignee?: {id, name, photo_url}, due_date?, done, done_at?, done_by?, created_by, created_at}`.

**Planned activities.** Entries take `planned` (bool) and `estimated_cost` (minor units, > 0) and
return both. A planned entry is part of the plan, not done yet; its estimate is never an expense and
never touches balances. On `PUT`, the two change only when `planned` is sent (a missing
`estimated_cost` then clears it), so older clients' edits keep the plan. Planned entries are left out
of the public trip page, the summary's `timeline_entries` count, and copies. Copying a public trip makes
its activities planned (without estimates: per-activity costs aren't public). Like a planned journey, a
planned entry can't carry a nested `expense`, and an expense can't be newly linked to it via `entry_id`
(422); an entry with linked expenses can't go back to planned (422).

`POST`/`PUT` on `/entries` and `/transportation` accept an optional `expense`
object (same shape/validation as the expense body). For entries the expense is
created with `entry_id` = the entry. For journeys the expense is created first and
the journey saved with `expense_id` = it (overriding any `expense_id` in the body).
All in one transaction — if anything fails, nothing is written.

## Map coordinates

Trips, destinations, entries and journeys accept optional map pins (`*_lat`/
`*_lng`, WGS84; validated and rejected with 422 if out of range). **A pin the
user sets always wins** — when a pin is present the server stores it and skips the
name lookup.

When no pin is given, destinations and trip start locations are geocoded in the
background via Nominatim (set `NOMINATIM_CONTACT` to enable; empty disables it).
Coordinates stay null until resolved; lookups are cached and rate-limited to
1/sec, and failures are ignored.

> **Known issue — name lookups return nothing (e.g. "Kathmandu", "Panch
> Pokhari"):** background geocoding is gated on `NOMINATIM_CONTACT`, which is
> **unset** in the deployed env, so `lookup()` short-circuits and *no* name is
> ever resolved. Set `NOMINATIM_CONTACT` to a contact email to enable it. Even
> then, vague local names like "Panch Pokhari" may not resolve at `limit=1`
> without a region qualifier — which is exactly why user-set pins now override
> the lookup.

---

## Phase 1 defaults chosen (confirm with client — PRD §10)

- Invitees must **register/log in** before accepting an invite (no guest mode).
- Collaborators edit **only their own** entries/expenses/photos/settlements; the
  owner edits anything.
- A settlement is recorded by **one** authorized participant (no two-party approval).
- Trip totals/splits are in **one currency per trip**; individual expenses may
  record an original foreign amount + rate for display (see above).
- **Publishing**, public discovery/detail, copy-as-template, and bookmarking are
  built (see the Public trips section). Follow, likes, comments, tips and
  moderation remain Phase 2.
- Trip delete is a **hard delete** (cascades). Archive is separate (`archived_at`).
- Photo/receipt storage is a **URL** the frontend provides; no upload endpoint yet.

---

## Moderation

Moderators are users with `users.is_moderator` set by hand in the database. All `/v1/mod/*` routes need a moderator (otherwise **403** `Moderators only.`).

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/v1/mod/reports?status=open\|closed` | moderator | Report queue. |
| POST | `/v1/mod/reports/:id/resolve` | moderator | Body `{status:"dismissed"}`. |
| GET | `/v1/mod/latest?before=<RFC3339>` | moderator | `{trips, comments}`: newest public trips and comments, 30 of each. Bad `before` -> **422**. |
| POST | `/v1/mod/trips/:id/unpublish` | moderator | Makes the trip private; open reports about it become `actioned`. |
| DELETE | `/v1/mod/comments/:id` | moderator | Deletes the comment; open reports about it become `actioned`. |
| POST / DELETE | `/v1/mod/users/:id/suspend` | moderator | Suspend (body `{reason, note?, report_id?}`) / lift. |
| POST / DELETE | `/v1/mod/users/:id/ban` | moderator | Ban (same body) / unban. |
| GET | `/v1/mod/users/:id/history` | moderator | `[ModAction]`, newest first. |
| GET | `/v1/mod/appeals` | moderator | Pending appeals `[ModAppeal]`. |
| POST | `/v1/mod/appeals/:id/reject` | moderator | Body `{note}` (1-500 chars). |
| POST | `/v1/me/appeal` | suspended user | Body `{body}` (1-2000 chars) -> 201. One of the few writes a suspended user may make. **422** if not suspended or too soon after a rejection, **409** if one is already pending. |
