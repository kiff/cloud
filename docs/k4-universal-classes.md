# K4: universal classes and sign-in identity (contract, for review before code)

**Rule (owner):** nothing per vendor but guides, words and listings. A tool's class comes from what the vendor declares about
it, by one rule for every app. A reviewed per-app table may only raise a class (an override), never be needed to keep a tool
safe. A resumed sign-in needs the vendor to say whose account it is, by one rule for every app.

## Part 1: classes from what the vendor declares (KIFF's gateway)

A tool's class is the worst any of these gives. Every signal may **raise** a class alone. A class can be **lowered** below
`irreversible` only when two independent signals agree.

**What vendors send today**, read from the test account's live grants: no vendor sends `destructiveHint`, not even on deletes,
and no MCP tool declares the scope it needs. planque keeps `read_only` (the vendor's `readOnlyHint`, which planque's own check
must agree with) and `destructive_hint` (only when `true`). So the names carry most of the weight, and unknown-is-closed does
the rest.

**The name classed** is the tool's own name at its vendor (`vendor_tool`). A managed app's tool registered before its
connector sent the provider's slug carries the connector's alias there (`connector_` and 32 hex characters, the first 16
bytes of SHA-256 over the toolkit, a newline and the slug): it is classed by its name only when that name, hashed the same
way with the connection's app as the toolkit (the name's first word only when the connection names no app), gives back that exact alias. Any other name leaves
the alias, unknown and closed. Nothing stored changes.

1. **The vendor's MCP annotations**, as planque relays them:
   - `destructiveHint: true` raises to at least `irreversible` (`delete` for a delete verb), as today;
   - `readOnlyHint: true` (planque's `read_only`) is one signal toward `read`, never enough alone (step 4).
2. **The verbs in the tool's name**, as today (`class.go`):
   - delete verbs give `delete`;
   - send, share, export, forward, finalize, void, cancel, approve, sign, mark and the rest give `irreversible`;
   - a read verb (`get_`, `list_`, `search_`, `read_`, `show_`) is one signal toward `read`;
   - `query_` is a read verb only beside `readOnlyHint` (it also names GraphQL endpoints that write), and only for a tool
     that would otherwise be unknown (step 6) with no word after `query_` that starts a verb any rule knows: it turns
     that one case into `read` and lowers nothing else (`query_delete_rows` keeps `delete`, `query_and_update_rows` stays
     unknown and closed). Without the hint it is no verb at all.
3. **The nouns in the tool's name**, generic and never per vendor, each raising whatever the verb. A two-signal read
   (step 4) is still raised by them: the name is read a second time whole, without the read-only mark, and the worse
   class stands, so a read of users, members or roles stays raised (cloud#615), and so would `list_cards` on any app
   whose cards aren't payment cards. An app's own reviewed table may say a noun means something else there (`nouns`,
   `nounRow` in `nouns.go`):
   - **money nouns** give `money`: `transfer`, `payment`, `payout`, `refund`, `charge`, `card` (a payment card), `debit`
     (direct debit, SEPA), `sepa`, `beneficiar` (beneficiary), `payment_link`, `invoice_pay`;
   - **people and access nouns** give `irreversible`: `membership`, `member`, `team`, `role`, `permission`, `invite`, `user`,
     `bank_account`, `api_key`, `webhook`, `oauth`.
   - **an app's noun row** names one of these nouns, what it means in that app, the vendor's own reference, why, and the
     exact tools it was reviewed for (`tools`, by the vendor's name, taken from planque's served catalog). On a tool the
     row lists (the connection's own app, which only planque's relay sets, and a name cut by that app's own name), the
     noun doesn't raise. A tool the row doesn't list keeps every raise, so a read the vendor adds later is never lowered
     until a review lists it, and a row that lists no tools stops the tables loading: on every tool (`all`) for a money noun, on a two-signal read only (`reads`) for a
     people and access noun, since a write of people lets one in. Nothing else lowers: every verb, irreversible word and
     other noun, the vendor's destructive mark, a tool that hands out access and every reviewed row still raise, and a
     read still needs both signals. A name holding a credential or access-grant word (`token`, `secret`, `password`,
     `credential`, `api_key`, `_key`, `oauth`, `session`, `webhook`, `invite`, `invitation`, `permission`,
     `bank_account`) keeps every
     noun's raise. A sealed or direct connection keeps no app, so no row reaches it. The gateway doesn't start on a row
     that names a credential, access-grant or irreversible word, a noun in the app's own name, a people and access noun
     on `all`, or no meaning, link or why. A row is reviewed as a money row is: Security, and a Money ✅. Trello's is the
     first (`classes/trello.json`): `card` is a card on a board, a to-do item, and Trello has no payment cards;
     `member` is the path segment a member's own boards, cards and Workspaces hang from. So
     `TRELLO_GET_MEMBERS_BOARDS_BY_ID_MEMBER` and a list's cards are reads and `TRELLO_ADD_CARDS` is a write. A read
     that answers people (a board's, a Workspace's or a card's members, member search, a profile, the signed-in
     person's own included) is an access read on every app, so each has its own held row; it and
     `TRELLO_GET_MEMBERS_TOKENS_BY_ID_MEMBER` and every write of members stay raised (`trello_nouns_test.go`,
     `TestTrellosCardsAndBoardsRunOnACountedCard`).
     GitHub's is the second (`classes/github.json`): `user` on reads is the path segment a person's own packages,
     events, repositories, projects and subscriptions hang from, and `card` is a project board's card. Its 18 reads
     that answer people (a profile, the signed-in person's own, emails, followers, social accounts, a search of users,
     who's blocked, who may push to a protected branch) each have their own held row (`github_nouns_test.go`). So do
     13 served reads of people whose names hold no people noun at all, which the rules alone make reads: who can get
     into a repository, a classic project, a protected branch or an enterprise (collaborators, outside collaborators,
     assignees, access restrictions), who was invited (repository invitations, an enterprise owner's invitation), and
     the people a repository or a pull request names (stargazers, watchers, contributors and their commit activity,
     sponsorables, requested reviewers) (`TestGitHubsReadsOfPeopleWithNoPeopleWordAreHeld`).
     Outlook's is the third (`classes/outlook.json`): `user` on reads is the path segment a mailbox's own calendars,
     events, messages and attachments hang from (`/users/{id}/...`), as the same reads under `/me` already are. Its
     reads that answer people each have their own held row: the directory, a person found by address, a contact or a
     list or change feed of contacts, the folders of an address book (a list of them can expand their contacts), the
     data an app stored on a contact, a contact's photo details, the people search and other people's free/busy (three ways). A
     read of a calendar's permissions or sharing roles has its own held row too (`outlook_nouns_test.go`).
     Every app keeps the same line (`people_access_reads_test.go`). A read of who can see or get in has its own held
     row: an access request or proposal, a guest, a ticket's collaborators, access rules, access settings and bindings,
     just-in-time database access, a table's row access policies, a group's or an application's owners, who is in
     a group, the apps let in (approved apps and app requests, a tenant's service principals, the apps that may push
     to a protected branch), the directory groups that may get into a private channel, the other accounts tickets
     are shared with, and who a team's files may be shared with. So do a read
     of who was invited (Calendly's and Wrike's invitations) and a read of a person's own address book or a directory
     of people (Gmail's and Google's contacts, people and people search; Teams' people). On planque's connections a
     person's own address book runs all the same, as one that only looks (`only_looks`): Outlook's, Gmail's and
     Google's contacts, and the people somebody deals with. What another app stored on a contact asks. Google BigQuery's table
     holds only that row. The people a business's own record is about stay reads: a CRM's contacts and persons, a
     booking's attendees, a deal's participants and followers, a chat channel's or a ticket's followers
     (`TestThePeopleARecordIsAboutStayReads`).
4. **Lowering needs two:** a tool is `read` only when `readOnlyHint` (planque's `read_only`) **and** a read verb agree, and
   the vendor didn't mark it destructive (today's rule, kept). A tool that hands out access never gets there: a
   temporary, signed or share link, or a credential, lets whoever holds what it returns in, with no sign-in, until it
   expires. planque decides that from the tool's response shape and from its reviewed guide rows, never from its words
   (`connector.HandsOutAccess` and `guides.Writes`), and lists such a tool without the read-only mark, so on the managed
   route it's a write no review proves and asks (`irreversible`). The shapes are pinned in
   `gateway/internal/gateway/testdata/access-responses.json`, the same file and hash as planque's. The name only
   raises, as a backstop: one that ends in a temporary, signed, presigned, share, setup, invite or magic link, URL or
   URI, an access, refresh, session or bearer token, or a copy reference (Dropbox's, which another user saves as
   their own copy and which effectively never expires), once what it goes by (`_from_refresh_token`) or is for
   (`_for_upload`) comes off, is at least `irreversible`; one that reads through a link it's given
   (`get_drive_item_by_sharing_url`) stays a read. A read that answers a credential under a name
   that says none of it is held by its app's reviewed table instead, `irreversible` whatever the vendor's read-only mark says: Google Analytics'
   measurement protocol secrets list (`classes/googlesuper.json`, and `classes/google-analytics.json` for Analytics' own
   app) answers each secret's value, which lets its holder send hits into the property, and Supabase's PostgREST settings
   (`classes/supabase.json`) answer the project's JWT secret, which signs a token for any role. A reviewed row whose call
   gives its caller a credential (a key, token, session or secret) or a bearer link (a download, upload, share or setup
   URL) also carries `hands_out` (`credential` or `link`), and the gateway reads it: every such call asks its owner
   (`each_call`), whatever a Card counts and whatever planque's read-only mark says, since a count can't say who ends up
   holding what it hands out. A free query counts as one (QuickBooks' queries and its change feed can answer an
   attachment's no-sign-in link, and nothing holds a query to its own entity). A read connected as the form that hands its links
   over (`hand_over`, beside a look whose relay leaves them out) is one by that mark alone, and asks the same way. A row
   that only lets a person in (a
   calendar share, a channel invite) stays counted as the owner opens it. The loader refuses a `hands_out` other than
   those two, or on a row below `irreversible`. `TestEveryReviewedRowThatHandsOutAccessAsksOnEveryCall` holds every row
   whose why or name says it hands one out to the mark, and `TestAReviewedToolThatHandsOutALinkIsHeldOnEveryCall`
   (api e2e) holds a marked tool on a counted Card through the relay and through a verified server. Writes that had no
   reviewed row and hand out the same (Dropbox's upload link, the Microsoft Graph upload sessions of Excel, OneDrive and
   Teams, OneDrive's sharing link, Supabase's signed upload URL and database password, GitHub's runner tokens and deploy
   key) have one now (`classes/dropbox.json`, `excel.json`, `one-drive.json`, `microsoft-teams.json`, `github.json`,
   `supabase.json`), `irreversible` with `hands_out`, held by `TestAnUnprovedWriteThatHandsOutAccessAsksOnEveryCall`. Reads served as plain reads that answer a credential or a
   no-sign-in link (Supabase's auth config, Sentry's client keys and repository tokens, Cal.com's Stripe connect URL, its two private-link reads and the private link's update (each link's `bookingUrl` books an invite-only event with no sign-in), its three booking reads and the first API's booking edit (each booking's `uid` is its cancel and reschedule link, which works with no sign-in), and the first API's two booking reference reads (a stored reference answers the video call's `meetingUrl` and `meetingPassword`),
   Calendly's two scheduling-link creates, whose `booking_url` books the owner's event type with no sign-in, Wrike's attachment URL, GitHub's contents and README reads and a file's create or update, whose `download_url` on a private repository carries its own token, Stripe's file link retrieve and list and its file retrieve and list (a file answers its links by default), whose `url` is public; a Stripe file created with `file_link_data` asks too, by `hands_out_when`; Stripe's invoice retrieve, list, search and voids, whose finalized invoices answer `hosted_invoice_url` and `invoice_pdf`, and its credit note retrieve, list, update and void, whose `pdf` is on the same hosted pages; and its Checkout Session retrieve, list and metadata edit, whose open session answers `url`, its hosted payment page; its charge retrieve, list and search, money by name, whose `receipt_url` is the hosted receipt page; Shopify's draft order retrieve and list, whose `invoice_url` is the draft's checkout link; its two abandonment reads, whose abandoned checkout answers `abandonedCheckoutUrl`, the buyer's recovery link; and the draft order's create and update, which answer the same `invoice_url` and are money besides (they set its `applied_discount`); and Zoom's meeting and webinar reads and its meeting create, whose `start_url` is the host's start link, signed with the host's zak token on each answer, and starts the meeting as its host; Asana's two attachment reads, whose signed `download_url` lasts two minutes, monday.com's asset read, whose `public_url` lasts an hour, Airtable's attachment read, whose download URLs last a couple of hours, Figma's render and image-fills reads, whose image URLs last 30 days and up to 14 days, Canva's export job result, whose download URLs last 24 hours, and Google Slides' page thumbnail read (in Google Drive and Google's combined app), whose `contentUrl` lasts 30 minutes and opens as the account that asked; Zendesk's ticket attachment read, whose `content_url` opens the file on an account without private attachments, a setting KIFF can't see; and LinkedIn's image and video reads, whose signed `downloadUrl` may never expire; and 50 file downloads in 23 apps (Google Drive's and Google Super's file, revision and export downloads, Google Sheets' two exports (the whole spreadsheet, or one tab as a PDF), OneDrive's downloads and thumbnails, GitHub's artifacts, archives and run logs, Bitbucket's archive, Dropbox's zip, Excel's workbook, Figma's image download, the attachment and document downloads of Confluence, Salesforce, Zendesk, Zoho, Moneybird, Pipedrive, bexio, lexoffice and sevDesk, Supabase's object downloads and image renders, HubSpot's CMS source file, QuickBooks' printable PDFs of an invoice, an estimate, a purchase order, a credit memo and a sales receipt (and of a payment or a refund receipt, which stay `money` by their names and hand out the same link), WhatsApp's media and YouTube's captions), since the connection service stages every file a tool returns and answers a presigned URL to it, valid an hour by default and up to a day: each opens with no sign-in, so a person can never say one only reads; and five more reads that answer such a link: OneDrive's item preview, whose embeddable `getUrl` opens the preview with no sign-in, OneDrive's thumbnails list, whose thumbnail `url` opens with no bearer token, SharePoint's item permissions list (in OneDrive), whose anonymous link's `webUrl` opens with no sign-in, sevDesk's rendered invoice, a file answer, and Google Photos' media item batch read (in Google Photos and Google's combined app), whose `baseUrl` stays active 60 minutes; and Supabase's auth config and pgsodium config reads, which answer the project's provider secrets and its encryption root key, and the Maps Embed read (in Google Maps and Google's combined app), whose embed URL carries the connection's API key in its `key` parameter, and MailerLite's two webhook reads, which answer each webhook's signing secret in full, `hands_out: credential`. A link to what anyone can already open hands out nothing the person holds, so a place's photo and Supabase's public image render have no row) have rows too (`cal.json`, `calendly.json`, `sentry.json`, `wrike.json`, `supabase.json`, `github.json`, `stripe.json`, `shopify.json`, `zoom.json`, `asana.json`, `monday.json`, `airtable.json`, `figma.json`, `canva.json`, `googledrive.json`, `googlesuper.json`, `zendesk.json`, `linkedin.json`, and for the downloads `bexio.json`, `bitbucket.json`, `confluence.json`, `dropbox.json`, `excel.json`, `hubspot.json`, `lexoffice.json`, `moneybird.json`, `one-drive.json`, `pipedrive.json`, `quickbooks.json`, `salesforce.json`, `sevdesk.json`, `whatsapp.json`, `youtube.json`, `zoho.json`, `googlesheets.json`, and `googlephotos.json`, `google-maps.json`, and `mailerlite.json`), held by
   `TestReadsThatAnswerACredentialOrALinkAreNeverPlainReads`; planque holds the same reads (`reviewedHeld`).
   Slack's and Slackbot's file downloads answer a publicly accessible URL to the file, so they hand out a link too
   (`slack.json`, `slackbot.json`).
   Box has a table of its own (`box.json`), held by `box_link_reads_test.go`: its shared link's add (to a file or a
   folder), change and two reads, whose `url` with access open "provides access to this item to anyone with this link";
   its zip download's create, whose `download_url` streams the items to whoever requests it; its file request's read,
   copy and change, whose `url` lets anyone holding it upload into the folder; and its file and zip archive downloads
   and its thumbnail read, files the connection service stages behind a presigned URL. Each is `hands_out: link`
   and asks every call, mark or not. So are its folder's shared link change and a web link's shared link add and
   change (`box_folder_weblink_sign_reads_test.go`), and its Box Sign request read and list, whose signers'
   `embed_url` is the "URL to direct a signer to for signing": whoever holds it signs as that signer.
   Shippo has one too (`shippo.json`), held by `shippo_label_links_test.go`: its label read and label list
   (`GetTransaction`, `ListTransactions`, served by planque's API-key connector) answer each label's `label_url`, in
   Shippo's reference "A URL pointing directly to the label", signed by an `Expires` query parameter, with its
   `commercial_invoice_url` and `qr_code_url`: whoever holds one opens the paid postage label, with the recipient's name
   and address, with no sign-in. Both are `hands_out: link` and ask every call, mark or not.
   Dropbox's file requests and its shared-link list have rows too (`dropbox.json`), held by
   `dropbox_file_request_links_test.go`: a file request's create, read, list, next page and change each answer its `url`,
   with which anyone uploads into the account with no sign-in (the change can reopen a closed one), and the shared-link
   list answers each link's `url`, which opens with no sign-in when the link is public. Each is `hands_out: link` and
   asks every call, mark or not.
   So do the calls that make a link to something private, or a link that lets people in: Supabase Storage's signed
   download URL and URLs (`createSignedUrl`, `createSignedUrls`), like its signed upload URL; Salesforce's file share link
   (a ContentDistribution's `DistributionPublicUrl`), like its file content read; Cal.com's team invite link, which lets
   whoever holds it join the team and take its bookings; Calendly's share, whose booking link books the owner's time like a
   single-use scheduling link; and WhatsApp's group invite link, which lets whoever holds it join the group and read it.
   So do the writes that answer a credential: Discord Bot's webhook create and update, which answer the webhook's token
   as its read does, and Supabase's API key update, which with `reveal` answers the secret key as its key read does.
   A webhook is a standing send: one call, and every later event goes to the URL it names until someone removes it. So
   each webhook create, update, move or resume has an `irreversible` row (like Shopify's webhook subscriptions and Agent
   Mail's webhooks), never a write a Card's "write" lets run with no ask: Cal.com's eight webhook creates and updates and
   its platform client's webhook configuration (`subscriberUrl`), Calendly's webhook create, Figma's webhook create and
   update, GitHub's repository and organization webhook creates, updates and configuration updates, Pipedrive's,
   Sentry's two, Wrike's account, folder and space creates and its state change (which resumes a suspended one), Zendesk's,
   Asana's webhook update (its filters can widen what it sends), Shopify's two older webhook tools and its EventBridge
   update, Google's filter create under `googlesuper` (a filter can forward every later mail, as `GMAIL_CREATE_FILTER`'s
   row says) and Teams' Graph subscription create and update (each new message's content to a `notification_url`).
   Supabase's secret key create and its legacy keys switch are `irreversible` too: they change which keys act on the
   project bypassing Row Level Security, which no edit takes back. Each is held by a test at either ReadOnly value.
   Reads planque held before any row here did have rows now too: GitHub's six Copilot usage reports (each answers
   `download_links`, signed links to the report that open with no sign-in until they expire), Discord Bot's webhook reads
   (each webhook's token posts as it) and invite lists (each code adds whoever uses it to the server, `discordbot.json`),
   and Supabase's two API key reads (the project's keys, the secret ones included with reveal), held by
   `TestEveryReadPlanqueHeldIsAReviewedHandsOutRow`, so planque can read these rows in place of its own list
   (design/class-by-kind.md, step 2).
   A broad tool's reviewed operations (`reviewed_operations` in an app's table, `operation_rows.go`) are one of the two places a
   table lowers a class: a row names the tool, the exact operation pinned in its fixed arguments, and the method and path
   the vendor's own API reference gives it, and only a GET, classed `read`, is taken. It lowers the pinned tool to `read`
   only when planque marks it read-only, its vendor marks it neither destructive nor money, it isn't on the control
   server, and none of the row's held arguments (Stripe's `expand`) is fixed or settable; an input KIFF can't read, or one
   that takes arguments it doesn't name, lowers nothing, and a call that sends a held argument is classed as without the
   row. A
   reviewed or draft row of the tool's own still raises it. `TestStripeOperationRowsAreTheReferencesGets` checks
   each row against a vendored copy of the reference, its operation id included, so a POST can't be written as a GET.
   A vendor's describing tool (`reviewed_describers` in an app's table, `describerRow` in `operation_rows.go`: Stripe's
   `stripe_api_details`, on Stripe's server) is the other: it answers an operation's parameters from the vendor's own
   reference, never the operation's data, so it's `read` whatever operation it names,
   pinned or asked on the call, and the operation's words (a charge, a refund) never raise it. A row names the tool and
   every argument it takes (the operation, the account and the mode). It lowers the tool only when planque marks it
   read-only, its vendor marks it neither destructive nor money, it isn't on the control server, and every argument its
   grant fixes or names is one of the row's, beside the one KIFF sets itself on every call; an input KIFF can't read
   lowers nothing. Its input needn't say that it takes no other, as Stripe's own doesn't: a call that sends anything but
   the row's arguments, by their exact names and as plain values, is classed as without the row. Without it, Setup's own read
   of a charge's fields is `irreversible` (unknown) unpinned and `money` pinned to a charge, so its read Card refuses it.
   A broad tool's pinned acts (`pinned_acts`, `pinned_act.go`) raise: an operation that does what a named tool of the same
   table does takes that tool's class, so an act has one class whichever way it's connected. A row may say what that class
   rests on (`unless_fixed`): finalising an invoice is money, since Stripe may then charge its customer by itself, unless
   the connection holds `auto_advance` at `false`, where the agent can't set it under any name (`heldArgs`).
   A broad tool's pinned twins (`pinned_twins`, `pinnedTwin` in `operation_rows.go`) raise, but where the named tool is a look
   somebody read (below): a row names the tool, the
   operation pinned in its fixed arguments, and the named tool of the same table that makes the same call
   (`stripe_api_read` pinned to `GetInvoices` is `STRIPE_LIST_INVOICES`). The pinned operation is the owner's or
   planque's text, and the read path lowers it by its snake form, which a vendor may read case-blind, trimmed or with
   its separators and invisible characters dropped. So a twin row matches it folded to its ASCII letters and digits,
   lower-cased (`foldedOperation`): `getInvoices`, `get_invoices`, `GetInvoices `, `GetInvoices/` and `GetInvoices` with
   a zero-width space, a combining grapheme joiner or a Hangul filler all raise. An operation spelled with anything but ASCII letters, digits
   and underscores is never lowered as a read (`plainOperation`), and on a tool that has twins it asks every call
   (`twinUnsure`): a vendor that folds Unicode case or compatibility forms may run `GetInvoıces` (dotless i),
   `GetInvoiceſ` (long s) or `GetＩnvoices` (fullwidth) as `GetInvoices`, which folds to no twin. A reviewed read row, which lowers, still matches only the exact operation, so another
   spelling can raise a call and never lower one. A refund case's own read (`refund.go`, `caseReader`) doesn't hand out what
   its twin hands out: its answer stays in the gateway as the case's facts and never reaches the agent, so it tells KIFF
   no ask, while the agent's own call of that read asks each call. Its class is the twin's as on any call. Nor is a case read held by a Card that asks the owner, whether before
   each call (a count of 0) or past a total or a per-call cap: the gateway marks it `kiff_case_read` (`CaseReadParam`, set only
   from `caseReader`, never from the agent's arguments), apps/api reads the mark only on the gateway's signed call
   (`takeClass`), and the authorizer allows it as `case_read_unasked` after every refusal, drawing nothing on a Card
   that would have asked; other Cards covering the read still draw it, and its decision record keeps the reason. A Card
   set to stop still refuses it. Each case read is its own call, under an operation id of its own (`kiff-case-` and 16
   random bytes): a read with no operation id joins an identical one still held, and the agent's own lookup of the same
   charge would otherwise lend it its proposal, refused for good once its hold expired. A case refused on facts read so (over or nothing left, a dispute, another currency, a
   change while held) tells the agent none of them, in words (`caseRefusalUnasked`) or in codes: its `_meta` reasons are
   `refund_case_refused` alone, retry `none`, while KIFF's record keeps thune's codes after it; the owner sees them in KIFF. `GetFilesFileContents` has a twin (`STRIPE_DOWNLOAD_FILE_CONTENTS`)
   whether or not `stripe_api_read` reaches Stripe's files host: a twin only raises. The pinned tool takes that row's class and its
   `hands_out`, so it asks on every call as the named tool does. A twin must be a reviewed row of its own table that hands
   out what the pinned read answers (a hosted invoice page, a receipt, a public file link), never a draft, and an
   operation with a twin has no reviewed read row: the table refuses to load otherwise.
   The same holds on the owner's own connection to the vendor's server. A tool registered off a relay keeps no app
   (`relayApp`), since a table row can lower a class, so the hands-out checks alone (`handsOut`, `handsOutOnCall`,
   `MayHandOut`) read its app from the server's host (`raiseApp`, `appHosts`: `mcp.stripe.com` is `stripe`): a
   twin's or a row's `hands_out` and a `hands_out_when` rule only add an ask, so `stripe_api_read` pinned to
   `GetInvoices` or `GetCheckoutSessions` there asks on every call as through the relay. Only an https URL on that
   host counts (any case; one trailing dot or the default port 443, however written, allowed; no user and no other port). No class, opening or lowering reads it, which
   `TestOnlyTheHandsOutChecksReadRaiseApp` holds; `TestAnOwnerKeyPinnedReadThatHandsOutIsHeldOnEveryCall` (api e2e)
   holds the hold, sealed and relayed.
   Other vendors' own servers name their tools their own way, not the relay's (`get_secret_scanning_alert`, not
   `GITHUB_…`), so a host alone raises nothing there. Each such server's tools that answer a key or a no-sign-in link
   have rows under those names in the app's table, with `hands_out` and class `irreversible`, and the server's host is
   in `appHosts`: GitHub's (`api.githubcopilot.com`), Atlassian's (as `confluence`), Asana's, Notion's, Sentry's,
   Supabase's, monday's, Dropbox's, Figma's, Slack's, Calendly's, Cal.com's and Wrike's. Those rows only add an ask:
   a relay never uses those names, and on any other server they match nothing.
   `TestEachOwnerKeyServersHandOutToolAsksEveryCall` holds each of the 40, and
   `TestAnOwnerKeyServerToolThatHandsOutIsHeldOnEveryCall` (api e2e) holds Figma's `get_comments`, sealed and relayed.
   Servers that wrap any call in one tool (Atlassian's `executeRead` and `executeWrite`, a dispatch that takes any
   API path) can't be read by name, so they have no row here.
   planque reads these rows from a pinned copy (its `internal/connector/kiffclasses`, whose `SOURCE` names the commit).
   `testdata/planque-pinned-classes.json` records each table's sha256 at that commit, and
   `TestTheClassTablesMatchWhatPlanquePins` fails when a table here changes, appears or goes without it. A change writes the
   table's new hash in the record in the same pull request and lists the table under `awaiting_pin`, which says planque
   still holds the older rows at the record's commit. planque's pin then moves to the commit that carries the change, and the
   record names that commit and empties the list.
   Some reads hand out a link only by what the call asks for: OneDrive's item reads answer
   `@microsoft.graph.downloadUrl`, a no-sign-in download link valid about an hour, when their select or expand (Graph's own `$select` and `$expand` too) names it, and Wrike's task, folder and account
   attachment reads answer each attachment's public URL, which opens the file with no sign-in for 24 hours, when the call
   sends `withUrls` (a flag holds it whatever its value, so `false` asks too). Stripe's Apps secret reads answer a secret's
   plaintext only when `expand` names `payload`, so such a call hands out a credential and asks every call; without it, they
   stay reads. An
   app's table says so with `hands_out_when` (the arguments, the field names, `hands_out` and the why), which holds for every
   tool of the app: a call whose named argument holds one of the names, in any case, or a value KIFF can't read as text or
   a list of text, is `irreversible` on review and asks every call (`each_call`). Any other call of the tool keeps its
   class and its count. **A rule about a link counts for nothing on a look whose links planque leaves out** (`Tool.ruleHolds`,
   `Tool.linksLeftOut`): the link the call asks for never reaches the taf, so the look runs, and no line on a Card says that
   it can't. A rule about a credential always holds. Held by `TestARuleAboutALinkHoldsNoLookWhoseLinksAreLeftOut`. The loader refuses a rule with no argument, no name, no why, or a `hands_out` other than the two.
   Microsoft documents that link on every driveItem and never says a read without a select leaves it out, nor does the
   vendor say it strips it, so unknown is closed: `hands_out_unless` names the reads that answer driveItems, and each of
   them hands out the link (irreversible on review, `each_call`) unless the call's own select (`select`, `select_fields`,
   `$select`, `fields`) is sent, readable, not empty, naming neither `downloadUrl` nor `*`, and no expand is sent (a false or
   null one isn't). Item versions take no select, so `ONE_DRIVE_GET_ITEM_VERSIONS` has a row of its own. A recorded answer
   that shows a plain read leaving the link out is what would relax it. Held by
   `TestAOneDriveReadThatSelectsTheDownloadURLAsksEveryCall`, `TestAOneDriveItemReadHandsOutTheLinkUnlessItsSelectLeavesItOut`
   and `TestAOneDriveReadThatLeavesTheLinkOutKeepsItsCount`.
   Every row also says what its call does, its `kind` (`read`, `hands_out`, `others_record`, `write`, `irreversible`, `delete` or `money`;
   design/class-by-kind.md in the work repository), and the loader refuses a row whose kind disagrees with its class and
   `hands_out`: `hands_out` only on a row that hands out a credential or a link, classed `irreversible` or `delete`;
   `money` on a money row, which may hand out too; otherwise the class's own name, on a row that hands out nothing. A
   wrong or missing kind stops the gateway at start. A kind never lowers a class, since a row only raises (only the list of point 4 lowers): a reviewed
   `kind: read` on a tool a name raises (a read of users, a gift card) stays raised, and one on a tool held only as
   unknown stays held as unknown and asks as before. Those last are listed in `heldAsUnknownReads`, so each is seen and
   decided on its own: it keeps asking, or it gets a reviewed `irreversible` row, which clears unknown, so a Card's
   count answers it. Such a row says `does: held` (the call reads, and review keeps it irreversible) and a `why` that
   says what its answer carries; `TestTheReadsHeldAsUnknownAreReviewedIrreversible` names each. A row marked `draft: true` (one no person has checked against the vendor's reference yet) only
   raises: it never makes a call reviewed, proved, known or named, and it carries no condition, operation, fixed
   argument, invoice read or category opening. Held by `TestEveryClassTableRowSaysItsKind`,
   `TestATableWhoseKindDisagreesIsNotRead`, `TestAReviewedReadKindNeverLowersWhatTheNameSays`,
   `TestADraftRowOnlyRaises` and `TestAReadRowOnAToolHeldAsUnknownIsListed`. Qonto's rows keep what their call finalises,
   sends or shares as `effect`.
   **What a read returns decides too.** The gateway keeps the output schema each tool's server lists at connect
   (`gateway.tools.output_schema`; one too big or not JSON is kept as unread), and a read verb with the read-only mark
   makes a read only when that schema names nothing that carries access: a credential (an access, refresh, id or
   session token, an API key, a client secret, a private key, a password, or a field the schema marks as a secret), a
   holder link (`download_url`, `public_url`, `start_url`, `signed_url`, `presigned_url`), a map of image URLs named
   `images`, or a link or token beside its expiry or scope, at any depth: properties, a map's values
   (`additionalProperties`), patterned and dependent properties, `items` as a schema or a list, `prefixItems`, the
   conditional branches and the combinators. Such a read is `irreversible`, never reviewed, floored at its class, asks
   every call (`each_call`), and isn't `kind_known`, since the shape, not review, gave its class. The schema is kept
   with the connection's secret taken out, as the input schema is. A tool connected before the gateway kept output
   schemas has none until it's connected again, and classes as it did. It's planque's shape walk (AccessByResponse), copied, and held to
   planque's lists (`testdata/planque-access-lists.json`, `TestKIFFsShapeListsHoldPlanquesNames`) and to the shared
   response contract (`testdata/access-responses.json`, `TestKIFFReadsTheSharedResponsesAsPlanqueDoes`). The schema
   only raises: a tool with none, or one that names nothing that lets anyone in, classes as before. Held by
   `TestAReadWhoseOutputHandsOutAccessAsksEveryCall`, `TestAnOutputSchemaThatNamesNothingChangesNothing` and, through
   the relay and a verified server, `TestAReadWhoseOutputHandsOutALinkIsHeldOnEveryCall` (api e2e).
   **Links, by one rule for every app.** A read that hands out a no-sign-in link is kept safe by what
   the vendor declares, never by its app's row. The 438 `hands_out: link` rows in 59 apps' tables were each written by
   hand, and an app nobody reviewed handed its links out as plain reads. That made a per-app table needed for safety,
   which this contract forbids. So:
   - **The signal.** In the output schema the gateway already keeps (above), at any depth the walk above reads, a link
     is handed out by:
     - a string property (or one whose type isn't given, or an array of them) whose name, lowercased with `_`, `-` and
       `.` removed, ends in `url`, `uri`, `link`, `links` or `href`, or holds `download` or `signed`;
     - a string with `format: uri` or `format: uri-reference`;
     - any string beside a property holding `expires`, in the same object. A boolean `is_signed`, or an `expires_at` on
       its own, hands out nothing.

     No expiry or holder name is needed beside a link: whether it expires changes how long someone keeps it, not
     whether they get in.
   - **What it gives.** The read is `irreversible`, `hands_out: link`, asks every call (`each_call`), floored at its
     class, and isn't `kind_known`, exactly as the narrower shape rule above. It reads names only, never what a person
     wrote, and is the same for every app.
   - **Where the schema comes from.** planque relays each managed tool's output schema in its `tools/list`
     (`outputSchema`, the part of the provider's answer a call carries, or `"unread"` when it couldn't be kept), and the
     gateway stores it at connect. Before this, the relay listed no output schema, so no shape rule ever read one.
   - **Where the link never reaches the taf, the look runs.** planque takes every link that lets its holder in out of
     the answer to a call whose permit says it only looks, for every app, read from the link itself. So a read raised by
     its shape alone, with links alone in that shape, isn't raised on one of planque's own grants (`linksLeftOut`):
     asking first would protect nobody. It stays raised for a key, a token that lasts or a schema KIFF couldn't read
     whole; for a tool a reviewed row says hands out a link, whose answer planque passes on whole, unless its app's
     table lists it among the tools somebody read and found to only look (`only_looks`, point 4), whose link planque
     leaves out too; for one with a
     reviewed condition or a pinned vendor operation, whose call can be more than a look; and on any other relay or
     server.
   - **What the schema doesn't say.** A tool whose output schema is unread (too big, or not JSON) is held, as today. A
     managed read that lists no output schema is not held until the schemas are in, in this order:
     1. planque's relay lists each managed tool's output schema, from the provider's listing it already keeps, so a
        tool connected before gets it on its next listing, with no reconnect;
     2. the gateway backfills the stored schema of every connected managed tool from that listing, and the managed
        reads still missing one are counted;
     3. only then is a managed read that lists no output schema held, and anything still missing one gets it by a
        reconnect.

     Until step 3, and for a read whose schema can carry a field it doesn't name (an object with open
     `additionalProperties`), or a read from another server that lists no schema, this rule doesn't raise it.
   - **The answer is read too, on every managed read, always.** Names decide only whether a read asks. They never
     decide what leaves. planque's answer-time pass (`withoutLinks`) runs on the answer of every managed read that ran
     without its owner's approval of that call, whatever its schema says. It takes out every string under a key this
     rule names, and every string value that parses as an `http` or `https` URL, before the answer reaches the taf,
     unless a lowering below proves that host. So a link under a name no list knows (Stripe's `invoice_pdf`, or `location`, `target`, `share`)
     never leaves on its own. A call its owner approved, having seen it hands out a link, gets its answer whole.
     **The signal for "its owner approved this call"** is one the gateway sets on the call it sends planque, and only
     there: the exception id of the held call the owner approved once, or of the ask the owner answered yes on this
     call, carried in the call the gateway already signs for planque. KIFF's decide answer is its only source; the taf,
     the agent and the call's arguments never set it. planque reads it per call, never per app or tool (`withoutLinks`
     keys by app and tool today, `linkKey`, so this is new). Without it, or with one planque can't verify, planque takes
     the links out. The pass is managed-only: a vendor's own server or a custom connector relies on KIFF's ask instead
     (planque's floor serves an unreviewed tool there for KIFF to ask on each call, and a reviewed row such as Stripe's
     invoice read carries `hands_out: link` in KIFF's own table). The
     names are read in both places from one pinned list (`testdata/link-names.json`, which the build adds) that both repositories hold to.
     Held by a test case per repository: a closed schema with a link under an unlisted name, taken out of the answer.
   - **Lowering needs two.** An app's row may lower a link field this rule raised only by naming the field, the
     vendor's reference that says the link needs the person's own sign-in (an API self link that answers only with the
     connection's bearer, or a page on the vendor's own sign-in-only host), and that host. The second signal is checked
     on every answer, not trusted: planque reads the field's value, and a value whose host isn't the row's host is taken
     out as above. A row that names no host, or a host anyone can open (a CDN, a storage bucket, a file host), stops the
     tables loading. A field the row doesn't name keeps the raise, so a field a vendor adds later is never lowered until
     a review names it.
   - **The `hands_out: link` rows stay, as raises.** They no longer keep anything safe: `TestEveryLinkRowIsRaisedByTheSchemaAlone`, which the build adds
     with the rule, takes every `hands_out: link` tool row from `classes/*.json` itself at test time (438 on main today), never from a copied list,
     so a row added later is held with no other change. It loads each one's stored output schema with every table removed and requires the rule to give `hands_out: link`.
   - **Rows that hand out a link only by a call's arguments are outside this rule.** The 16 `hands_out_when` and
     `hands_out_unless` link entries (a select or expand naming `downloadUrl` in Excel, Microsoft Teams, OneDrive and
     Outlook, `accept=pdf` in Zoho Books and Zoho Invoice, Wrike's `withUrls`, Stripe's `file_link_data`) depend on what
     a call sends, and an output schema can't see that. They stay KIFF's per-call rule, read on each call's arguments,
     wherever the link isn't left out of a look (above), and the schema rule never lowers one. They're listed in `link-rows.json` (`conditional`).
     A row the schema alone doesn't raise (for example, a staged file whose schema names it some other way) is listed in
     the test with its field. Each listed row is fixed in the pinned names, never left to its row, and the list can only
     shrink.
   - **What lands first, and what the build adds.** This change lands the test set (`testdata/link-rows.json`: the
     link fields each row names, the 16 argument-conditioned entries, and the sweep's cases) so the build is held to it. The build, in the same
     PR as the rule, adds `link-names.json`, `TestEveryLinkRowIsRaisedByTheSchemaAlone` and
     `TestALinkReadLowersOnlyWithTwoSignals`; until then no test reads the set. Before the answer-time pass ships, the
     live counts are read: managed reads per day that ran without the owner's approval of the call, how many of their
     answers carry an `http` or `https` value, by toolkit, and how many of those a two-signal lowering would keep.
   - **The test set is the 59 reviewed apps.** Positive cases: every `hands_out: link` row, through
     `TestEveryLinkRowIsRaisedByTheSchemaAlone`. Negative cases: every reviewed read whose why says its links need a
     sign-in, or that planque takes them out. Each one either keeps its raise or lowers only through a two-signal row,
     and `TestALinkReadLowersOnlyWithTwoSignals` holds that row's host check. The false positives (reads raised whose
     links do need a sign-in) are counted on the managed catalog, by toolkit and by field name, before the build ships.
     They decide which lowering rows come first, never whether the rule ships.
   - **The cases sweep goes on.** Each finding becomes a case for these tests or a two-signal lowering, never a new
     raise-only row.
   It's `write` only when its name has a verb this list knows (create, update,
   add, set, move, upload, attach and the like) and nothing raised it.
   **Somebody's reading is the other way to two.** A word in a name says nothing of what a call does (`LIST_ISSUES_BY_TEAM_ID`
   lists issues), so an app's table may list its tools that were read, one by one, and only look (`only_looks`, with what was
   read). On one of planque's grants (`onPlanqueGrant`: relayed to `<planque>/mcp/<account>/<grant>` on a planque KIFF runs
   beside, `KIFF_PLANQUE_URLS`, with that address as its permit audience, or on a test stack's planque for the one account
   it's named with, `KIFF_PLANQUE_TEST_GRANTS`), where the vendor marks it read-only, such a tool is `read` whatever its name says
   (`onlyLooksAt`). Its row, if it has one, stands everywhere else. Each has its line in
   `scripts/look_fields/looks.tsv`: where its vendor publishes what the call answers, or, where it publishes nothing a program
   reads, the page that two people read. `look_fields.py` prints the fields of that answer that can hold an address or a
   secret and that the row doesn't name. Whoever puts a look on the list runs it first. A look
   whose link planque leaves out goes on it only once planque's own code takes that link out, by the file it writes of
   what it does (`testdata/planque-links-left-out.tsv`): the row first, then planque with its pin, then the list. The list never names a tool whose row hands out a
   key, changes something, moves money, deletes, or changes class by what a call sends: the tables don't load. One whose row
   hands out a link may be on it, if the row says where in its answer that link is: the fields the vendor's reference puts it
   in (`link_in`), or a link signed the way a published format says (`link_signed`). There planque leaves it out by what the
   row names, whatever the link looks like, and the look runs; everywhere else the row holds (`rowHolds`). The row also names
   the fields whose link stays (`links_kept`: a record's own page, a list's next one), at the outermost place each stands: a
   file's `url`, and not the `preview.url` inside it, unless the row names the way there (`subtasks.url`). In a field that's in neither, a link that holds an id of the answer, or a
   pass, goes too, and planque's log names the tool: an app that renames its cancel link hands nobody's booking out. An ordinary
   link there stays, since people write links in fields no row can list: an event's place, a customer's site. A row that doesn't
   say where is refused on the list, and what isn't a link stays off it: a code, a passcode, an id that is the way in. What an answer's shape says, and a
   rule on what a call sends, still hold it. Held by `TestALookSomebodyReadRunsWhateverItsNameSays`,
   `TestAListOfLooksCantContradictARow` and `TestWhatStaysShutIsOnNoListOfLooks`.
   **A broad tool narrowed to the same call looks too** (`sameLook`): `stripe_api_read` pinned to `GetCharges` is
   `STRIPE_LIST_CHARGES`, whichever way a person joined Stripe. It runs with no question only where its `pinned_twins` row names
   the arguments that would make it more than that call (`held_arguments`: Stripe's `expand`, which can bring a receipt back),
   the grant neither fixes one nor lets the taf set it, the operation is spelled exactly, and KIFF can read which arguments
   it takes. A call that sends one, or anything its grant doesn't name, asks as before. A row that names none only raises: the pages to pay at,
   the links to files, the credit notes, the two downloads and what answers a secret stay shut. planque's file names the operation
   beside the tool, and the same test holds it shut until it does. Held by `TestANarrowedToolLooksWhereTheNamedOneDoes` and
   `TestStripesOwnPageLooksWhereItsNamedToolsDo`.
5. **The connection's money mark** (a profile's `money: true`): `money`, as today.
6. **Unknown is closed:** a tool nothing above classes (no annotation, a name with no known verb) is `irreversible`, closed on
   the Card until the owner opens it. Today the same tool is a `write`, which is open.
   - **Named tools never fall to unknown.** The hosted browser's tools are named by their exact vendor names
     (`browseWrites`, `browseReads`), and the connection contract's case for each marks it the same way: a write is
     registered without `read_only`, a read with it (`browse_hand`, which puts a step in front of the person, is a write). The platform's own tools are named only on a control-marked tool on one of the
     platform's own control hosts (`KIFF_CONTROL_HOSTS`; none set, none is named), since a person can mark any
     verify-mode server of theirs as control (`controlReads`, `controlWrites`):
     - 6 reads with the read-only mark (`tafs_state`, `taf_run`, `taf_check`, `taf_estimate`, `taf_offering`,
       `app_look`);
     - 14 writes (`taf_task`, `run_stop`, `taf_pause`, `taf_resume`, `taf_door_api`, `taf_dial`, `version_try`,
       `taf_labels`, `mission_create`, `mission`, `business_context`, `app_act`, `create_item`, `update_item`).
       `taf_resume` resumes a paused schedule and never lifts a halt; its Card asks for each one.

     None sends outside, moves money or deletes. `web_read` (its URL can carry the run's context to the host it names),
     `taf_results` (where results go) and `version_install` (what runs unattended later) aren't named: they stay
     `irreversible`, and their Cards open it. The same names at a vendor, and the door tools (`door_answer_`,
     `door_send_`), keep the rules' class. The money mark and a destructive hint still raise a named tool.

**No tool classes lower than today's tables under this rule.** Each of these is a test:

| Tool | Today (`qonto.json`) | Under this rule |
|---|---|---|
| `create_transfer_request` | money | money (`transfer`) |
| `create_multi_transfer_request` | money | money (`transfer`) |
| `create_card` | money | money (`card`) |
| `update_card` | money | money (`card`) |
| `change_card_status` | money | money (`card`) |
| `create_membership` | irreversible | irreversible (`membership`) |
| `create_team` | write | irreversible (`team`): stricter than today |

The test suite also checks every table tool for every app: the rules alone never class it lower than its table.

**Per-app tables (`classes/<app>.json`) become overrides.** An override may raise a class freely. It may lower one only with
its reason written beside it and reviewed in the PR that adds it, as `qonto.json`'s draft condition does today, and never
lowers a `money` tool. A tool missing from every table is still classed by the rule, never left open.

**What changes for live accounts:**
- Tools that were `read` on one signal (planque's read_only plus a read verb) stay `read`, since that's two signals.
- Tools that were `write` only because nothing matched become `irreversible` and closed. **Each such tool on a live Card is
  listed for the owner before the switch.** Naming a tool on a Card still doesn't open its class: a Card naming
  `create_client_invoice` gets `category_closed` until the owner opens `irreversible`, as today.
- **Nothing is carried over.** A Card signed before an account went on these classes opens a tool "unknown is closed"
  raised to `irreversible` only as any Card does: by an opening of that class for it. Until its owner signs it again
  with that opening, each such call is `category_closed`, refused and never held, and the Card's grant reads as closed.
  Signed again, it asks the owner each time, or the Card's count answers it, as for any opened irreversible call. (An
  earlier switch time per account let such a Card keep asking instead; it was removed once every account was a test
  account, and no account reads it.)
- **On for every account**, as K4 itself is (the owner's yes, 5 Dec), with no list: the gateway classes every account's
  tools by this rule.

**As built (Part 1):**
- The gateway tells KIFF `kiff_class_by: "unknown"` beside the class only for a call that step 6 alone made `irreversible`.
  A table, an annotation, a verb, a noun, the money mark or a pinned operation that raises it clears it, and so does a
  reviewed condition that lowers the call (a draft invoice is a `write`). An agent's own `kiff_class_by` is never read.
- KIFF reads `kiff_class_by: "unknown"` only to keep the call's class: such a call stays `irreversible` unless the
  gateway's floor is a read, and a lower kind the person signed never runs it free. It opens nothing.
- **An irreversible call honours the Card** (the Card plan: the owner chooses per write). When every Card covering it
  opened `irreversible` for it and holds a count of the owner's above 0 for all its calls ("on its own, up to 10 a
  day"), it runs within that count, and the call past it is outside the Card, as for any total. A Card that opens it
  with no count, a count of 0, a count per value or only KIFF's own ceiling (`origin: guard`) asks the owner each time.
- **A money call honours the Card too** (the Card is the rule, with no hidden rule beside it). When
  every Card covering it opened `money` for it with `within` and the Cards bound it twice, a per-action limit on the
  amount the call carries ("up to €5 each") and a total of the owner's over a window that counts it ("up to €50 a
  day"), it runs within both on its own; over the per-action amount or past the total it's outside the Card, held or
  refused as the Card says (`mandate.BoundedMoney`, `mandate.CardsAnswer`). The two bounds are read across the
  covering Cards, since each covering Card's limits apply to the call: a rule written as a Card held over €5 a refund
  and a Card stopped past €50 a day runs a €4 refund on its own, holds a €6 one and refuses past the day.
  `within` (a money opening only; `mandate.Opening.Within`, the Card body's `opens[].within`) says the owner signed the
  Card reading that a money call runs within its bounds. A money Card signed before those words has none, and each of
  its calls asks until its owner signs it again; adding `within` is a widening the owner signs as one (`Widens`). A
  money grant opened with `within`, with a per-action amount, on a Card holding an owner's total is served `gate:
  "limits"`, where each sum is on the argument the tool carries its amount under (`gateway.tools.amount_arg`; a
  tool with none stored is never served `limits` for money). KIFF decides the same way: on each call the gateway
  names that argument (`kiff_amount_arg`, read only from its signed call, as `mandate.Request.AmountArg`), and a cap
  or a total on any other number the call carries (a fee) bounds nothing, so the call asks. A Card holding only one of the two, or a grant without `within`, is served `asks`. The gate is served
  per Card and fails closed: a rule written as two Cards runs within both, while each Card's gate says `asks`.
  The owner's total may be a count of all the Card's calls: with a cap on each money call, the count bounds the money
  at the count times the cap. Wherever such a Card is shown, its lines say that maximum in money on the line after the
  count ("10 calls a day, then it asks you", "so at most €50 in total a day": `cardwords` `moneyMost`, the word
  `AtMost` in every Card language), from the largest cap among the grants that open money, never for KIFF's own
  ceiling, a count per item, or caps in more than one currency. A Card that opens money with either bound missing, a call count
  alone, only KIFF's own ceiling, a total per item or of 0, or a call with no amount that can be counted, asks the owner
  each time, and a kind that can't be read keeps the ask. What the Cards answer is only the class's own ask: a tool's
  own ask stays above every Card (a key KIFF holds, `sealed_money`; a link it hands out; the owner's profile; a refund's
  case asks, `second_refund` and `no_request_id`), as do a refund's case refusals and the call's unit check.
  "Allow this from now on" offers a money hold only the change to the figure it was held past; on a Card that bounds
  no amount it offers none, since a count would never answer it.
- **Only a reviewed irreversible class is counted.** A Card's count answers an irreversible call only when its class
  rests on review: its app's reviewed table names it irreversible, or it's one of the platform's own tools on its own
  control host (`web_read`, `taf_results` and `version_install` included). The gateway says so in
  `kiff_class_reviewed`, which an agent can't set. Any other irreversible call, whether by a rule's verb (`send_funds`)
  or by "unknown is closed", on a custom or unreviewed route, **asks the owner each time** whatever the Card counts: it
  can be money moved under a verb that isn't money's, and a count bounds calls, not amounts.
- **The owner's signed kind** (`Grant.Kind`: `write`, `irreversible` or `delete`, and `read` only from the person,
  with `kind_from` for the apps to draw). At setup the person sees each tool's kind and may change it. On each call the gateway sends
  `kiff_class_floor`, the lowest class a Card may give that tool, read from the tables now:
  - the class itself for a reviewed row, a reviewed catalog profile, a control-host tool, the app's destructive mark,
    money, a name that hands out access, or an unknown verb;
  - otherwise one step below it (delete to irreversible, irreversible to write), never to a read;
  - a read only for a tool the person may say only reads (`Tool.PersonMaySayRead`): "unknown is closed" alone made
    it irreversible, its vendor marks it read-only (planque's `read_only`, never its name), and nothing else says
    what it does (no reviewed row or profile, no destructive or money mark, no name that hands out access, no answer
    shaped like a link). A call to it that carries money is money (`namesMoney`): at any depth, an argument with a
    value whose name holds "amount" or "currency" anywhere ("totalamount", "currencycode"), or has a money word as a
    whole part (amount, amt, currency, price, total, cost, fee, cents, sum,
    montant, importe, betrag; "unit_amount" and "totalPrice" do, "summary" and "feedback" don't), or a text written
    as money ("€50", "50.00 EUR").
  - **A person's read is never a read at KIFF.** `read` is signed only with `kind_from: person` (`KindValid`), never
    drafted (`kindBelowClass`), and on a tool whose floor is a read the person signs `read` or leaves the kind: a
    `write` there is refused (`kindBelowFloor`). KIFF decides such a call as irreversible whatever kind lowered it
    (`classInto`): every covering Card that opened it and holds a count of its calls answers it, within that count;
    with no count, on another Card that signs no kind, or unsigned, it asks each call. The Card says it: "You said
    “{tool}” only reads.", then "It runs on its own, for this job." only where the grant opens it and the Card counts
    its calls, else "It asks you each time." (`KindYouSaidOnlyReads`, in all 44 codes). The grant's irreversible
    opening, which is what lets the read run within the count, then reads why it's there, with the Card's own count:
    "50 calls a day, on your word only: KIFF can't check that it only reads, and anything more it does may not be
    undone" (`OpensSaidRead`, in all 43 Card languages), never only "May do what can't be undone" right after the
    read's line; with no count, it reads as any other opening. A drafted Card shows
    `kind_floor: read` only where it changes something: the grant opens the tool for every call and the Card counts
    its calls; elsewhere it shows the class, so the apps offer nothing below it.
  - KIFF decides the call by each covering Card's kind floored there, or by the gateway's class where a Card signed no
    kind, taking the strictest over the Cards (`mandate.KindClass`).
  - A raised kind asks as an irreversible call does, unless the Card opens and counts it. A kind KIFF can't read makes
    the call at least irreversible, asked each time.
  - A row or mark added after signing raises the call at once. `asksEveryCall` (money, `hands_out`, the owner ask) is
    set in the gateway first and no kind changes it.
  - The gateway also stores each tool's floor (`gateway.tools.class_floor`, `ClassRecord.Floor`), written with its
    class at connect, after a relay's change and at each start, and sent with a batch's preview (`floor`). KIFF reads
    it (the class itself where none is stored yet) and refuses a Card whose kind for a tool is below it when the Card is
    drafted, previewed or issued, naming the floor. It refuses a kind it can't check when the classes can't be read.
  - `GET /v1/connections` serves each tool's stored record as `class`, `class_floor` and `class_unknown` ("" for a row
    stored before the record was kept), so a builder of the account's Cards reads KIFF's class, never one guessed from a
    tool's name. They're read only: no request sets them.
  - A drafted Card's grants show the floor as `kind_floor`, beside the tool's class as `tool_class`. KIFF refuses only
    a kind below the floor, on every route.
  - Each such grant also shows `kind_choices`: the kinds the person may sign it as, in order, so every app offers the
    same ones and none works them out from the floor and class (`kindChoices`). It runs from the floor up to `delete`;
    a money tool's is `["money"]` alone. On a read floor (a read tool, or the person's "it only reads" on a tool no rule
    knows), it is `read` and then the class and stricter, never `write`, which issuing refuses on a read floor
    (`kindBelowFloor`). A grant with no class shows none. Display only, like the floor. Held by
    `TestKindChoicesRunFromTheFloorUp`, which checks every kind offered against what issuing takes.
  - Each such grant also shows `kind_known` (whether review says what the tool does: a reviewed row, a reviewed
    catalog profile, a control-host tool or the app's destructive mark, on a class that doesn't rest on "unknown"
    alone; `gateway.tools.class_known`) and, when the stored tools it meets share one, the tool's `app`. Both are for
    the apps to draw a kind as known or guessed and to name its app, and neither changes a class, a floor or a gate. A
    tool the gateway hasn't written them for shows `kind_known: false` and no app: never known without the gateway's
    word.
  - **Known isn't "may run by itself".** The gateway says that apart, in `class_by_itself` (`Tool.byItself`): `yes` (a look,
    a plain change), `within_a_count`, `within_a_total`, or `never`, as the decision takes a Card's count or total for the
    tool's class. A tool its vendor marks destructive is known, and where no review gave its class each call asks: its Card
    says "asks you first", whatever the Card counts. `within_a_total` is said of a class, and holds where the connection
    names the amount and each call's currency is known (`amount_unit_said`); without them each payment asks, and the gate
    says so. The gate below goes by it, and `POST /v1/classify` answers it before an
    app is connected (`by_itself`). Held by `TestWhetherAStepMayRunByItself`, `TestACardSaysGoesAheadOnlyOfWhatACountAnswers`
    and, end to end, `TestAHeldCallSaysWhatTheRecordItNamesWasMadeWith`.
  - **Each such grant shows its `gate`: what KIFF does with its calls on this Card** (`gateOf`, `card_gate.go`), so
    every app's "What this taf may do" row draws it instead of working it out again from the class. The class is the
    one a call gets (a signed kind replaces the tool's class, except that one below the class of a tool no rule knows
    keeps the class, answerable by a count), then:
    - `none`: not a gated class (a read or a change), and no count of 0 on the Card stops it;
    - `closed`: the Card doesn't open the class for the tool, so KIFF refuses the call (`category_closed`); or a
      count of 0 on the Card, or on a Card in force beside it that covers the call (the decision reads every one:
      `mandate.CoveringBeside`, `StoppedBeside`), stops every call of the tool, in any window (`StopsCallsOf`), and that
      Card refuses past its limits, so that count's breach refuses each call (where two Cards, the Card and one beside it or two
      beside it, each stop the calls, closed if either refuses, whatever their order, as the decision refuses). A count of 0 per item stops every call of a tool whose
      contract declares that item (one that names a value is past 0, one that names none is held), so it is one for
      that tool and none for a tool that doesn't declare it; KIFF reads what each tool declares from the gateway's
      contract beside its class (`ToolClass.Declares`), and where that can't be read serves `unknown` for it, unless
      K4 refuses the call first, or every Card with that count of 0 per item, on the Card or beside it, comes home
      and the call asks either way (never `asks` otherwise: a call it doesn't count would run unasked); and the same where a
      Card in force beside it counts 0 of the calls in some of their states but not all (`mandate.PartlyBeside`): those
      calls ask or are refused and the others run, so the gate is `unknown` unless every such Card comes home and the
      calls ask either way, never `none`;
    - `asks`: KIFF holds each call for the owner: money; an irreversible call the Card's count can't answer (no count
      of all its calls, or no review, unproved write or signed kind behind its class); any call that a count of 0 on a
      Card that comes home stops, the Card's own or one beside it, in any window ("Each call asks you first" on a calendar day), a read's or a
      change's too, with no `gate_within`; or, with `gate_why`, the calls that may hand out access. A draft is served
      under the policy it would be issued with: its own, else, on a revision, the Card in force's, else a new Card's,
      which comes home; any value but `owner` refuses, as `policyView` reads it;
    - `limits`: it runs on its own within a count of all the Card's calls (`mandate.CountedOpening`). A send whose
      tool names a `recipient_lookup` runs on its own only to someone who wrote in within that count's window, as
      the gateway read the mailbox at the call; on a Card set to refuse, any other send is `recipient_unbound`;
    - `open`: an opened delete on a Card with no such count. A sum counts only the calls that carry its parameter, so
      nothing on the Card is sure to count it;
    - `unknown`: the gateway hasn't said whether a call of it may hand out access, and the calls that would get
      another gate than its others (below).
    An opening for one argument's value counts as opened: the calls it opens are decided as the gate says, and the
    opening's own line names the value. The gate is this Card's alone: another Card that covers the same call can only
    make KIFF stricter. A grant whose tool has no class stored has no gate, which the apps draw "not known". Held by
    `TestTheServedGateIsWhatKIFFDecides`, which checks each gate against `mandate.Trial` on the same Card and call, and
    `TestTheGatedKindsDecideAsTheCardLineMustSay`.
    - **`gate_when`: when the gate holds.** Where the class's openings are all scoped to one argument's values, the
      grant also shows the words its Card's opening line ends with, whole and in the Card's language ("only when
      livemode is false", "only when currency is one of: eur, usd", "only to: ben@partner.example"; `withGateWhen`,
      `cardwords.ScopeWords`). Other calls of that tool are closed. A whole opening, a closed or ungated grant, and
      openings on more than one argument carry none. On an access gate (below) the openings read are irreversible's,
      the class those calls are decided in, not the tool's own: a read opened for irreversible only in one folder asks
      there and is refused elsewhere. The apps draw these words as served and never build them.
    - **`gate_why: "access"` and `gate_else`: the calls that hand out access.** A call that hands out access (the
      gateway's `handsOutOnCall`) is irreversible at least, whatever its tool's class, and asks each call whatever a
      count says. So where a tool may hand out (`class_hands_out` `some` or `every`), those calls get `asks` where the grant opens
      that class and `closed` where it doesn't. When that differs from what the tool's other calls get, `gate` is the
      calls that hand out's, `gate_why` is `access`, and `gate_else` is the other calls' gate (`none` for a read, which
      is always allowed, `limits`, `open` or `closed`). A read like OneDrive's item read is so served, never `none`.
      Where both are the same (money, an irreversible call no count answers), neither field is served. A tool whose
      every call hands out (`every`) has no other calls: it gets `gate_why` and no `gate_else`. While
      `class_hands_out` is NULL and the two would differ, the gate is `unknown`, a read's too. Held by
      `TestTheServedGateSaysWhenAndWhy`, which checks each access gate and `gate_else` against `mandate.Trial` on the
      call as the gateway sends it.
      A tool held for what one of its arguments does (an event's guests, a new file's folder) is served the same way:
      the calls that send it get `gate`, `gate_why` is `access`, and `gate_else` is `none`, since the others are a plain
      change (`class_sheds`, below). A count of 0 stops both, so neither field is then served.
    - **`gate_limit: "guard"`: the limit is KIFF's safety ceiling.** Where a grant's `gate` or `gate_else` is `limits`
      and the Card's only count of all its calls is KIFF's own (an aggregate of `origin: guard`), the grant also
      shows `gate_limit: "guard"`. The ceiling refuses past its figure as any count does, but it never answers an
      owner's ask (`mandate.counted`) and the Card says it only in words, with no figure (`cardwords`, `KiffStopAsks` and `KiffStopRefused`), so the row says the limit is
      KIFF's ceiling, naming no count, instead of pointing at a limit the Card doesn't draw. Beside a count the owner
      set it isn't served. So it's served on a delete's row, never on an irreversible one: with only the ceiling
      counting, an irreversible call asks, and its row says `asks` (`ownerCountsCallsJSON`); a person's signed read
      on such a Card says "It asks you each time" (`cardwords.countsCalls`). Held by
      `TestTheServedGateSaysWhenAndWhy`, `TestTheServedGateIsWhatKIFFDecides` (case D) and
      `TestAPersonsReadIsWordedOnTheCard`.
    - **`gate_from: "person_read"`: the person's signed read is why it runs.** A tool no rule knows, whose floor is a
      read, is irreversible by "unknown is closed", so each call asks. Once the person signs that it only reads
      (`kind: read`, `kind_from: person`), KIFF runs its calls within the Card's count (`gateClassOf`), and the
      grant's `limits` gate shows `gate_from: "person_read"`. The apps draw "you said it
      only reads" from it, never "asks you each time", and never work it out from `kind` and `kind_from` again.
      Where the calls still ask (no count, an opening that doesn't cover the class, or the gateway's word on handing
      out not yet read), the mark isn't served, since the read changes nothing there. Nor where `limits` is only the
      `gate_else` of a tool some of whose calls may hand out access: those calls still ask (`gate_why: "access"`), and
      the mark is one field for the whole row. A signed read on a tool KIFF
      knows, on a read class or on money never reaches `limits`, so it never carries the mark. A Card in force
      carries it as a draft does (`inForceGrantKeys`). Held by `TestTheServedGateSaysWhenThePersonsReadIsWhyItRuns`,
      which checks the marked shape and the unmarked ones against `classInto` and `mandate.CardsAnswer`.
    - **`gate_within`: the money openings whose calls run within the figures.** A money grant whose gate is `asks`
      can still run some of its calls within the Cards' figures: one value opened `within` (EUR), another not (USD).
      The grant then also shows `gate_within`, the indexes in `opens` of the money openings whose own calls run within
      the Cards' figures, each read as the decision reads that call (`mandate.MoneyOpeningBounded`, the same bounds as
      `BoundedMoney`). Those openings' lines say nothing of asking; the others keep "Each call asks you first"
      (`shownCard`). A grant whose gate isn't `asks`, or whose every money opening asks, carries none. tafs cloud
      sets it aside with KIFF's other shown fields (`KIFF_SHOWN_ON_GRANT`), and a Card in force carries it as a
      draft does (`inForceGrantKeys`). Held by `TestTheServedMoneyReadBoundsAGatewayCallExactlyWhenTheDecisionDoes`
      (each opening's read against the decision) and `TestTheServedGatesOfCardsInForceArePinned` (the `payout`
      grant on every Card).
  - **KIFF's safety ceiling is never said to an agent either:** `kiff_card`'s line for each tool and its
    structured Card leave out a limit of origin `guard` (`cardLine`, `withoutGuard`), as the Card's own lines never show its figure.
    A call past it is refused in its own words. Held by `TestCardLineNeverSaysKIFFsSafetyCeiling`.
  - **A money lookup that a Card refuses with no ask says so on `kiff_card`.** A tool that only reads but is classed
    money (a charge or payment read) asks its owner on every call, as every money call its Card doesn't bound does:
    KIFF's class sets `each_call`, reads included (`proposals_class.go`), and a lookup carries no amount for a
    per-action limit to bound (`mandate.BoundedMoney`). So on every Card that comes home and opens money for it, each
    lookup asks, whatever the Card's totals or the tools it shares. Only a Card set to refuse (`on_exceed` refuse)
    refuses that ask, so KIFF refuses each lookup there with no ask (`mandate_limit_reached`, mandate `withOwnerAsk`).
    That was the Refunds desk's case: its lookups sat on the refund's refused Card. `kiff_card`'s line for the tool
    on such a Card says so, and how the owner's Card is drafted again, with the lookups on a Card of their own that
    comes home, never a new connection (`cardLineWith`, `lookupOff`). A Card that closes money for it gets its closed
    words instead, and a tool's description says nothing of it. Held by
    `TestAMoneyLookupAsksOnACardThatComesHomeAndIsRefusedOnlyByOneSetToRefuse` (the decision, R1's Card before and
    after) and `TestCardLineSaysAMoneyLookupNeedsACardOfItsOwn` (the same shapes, on the line).
  - **A Card in force shows the same fields** on each grant of `GET /v1/me/mandates` (and a single Card's view):
    `tool_class`, `kind_floor`, `kind_choices`, `kind_known`, `kind_unknown`, `app` and the `gate` fields, from the same tools'
    classes (`withInForceLines`), each matched to the in-force grant of its own action, never by place alone
    (`withShownGrants`). They are display only, none part of what was signed. tafs cloud reads a live Card's
    money lookups from `tool_class` there, and the apps draw a live Card's row from `gate`. Held by
    `TestACardInForceCarriesItsGrantsClassesAndGates` and `TestACardInForceShowsEachGrantItsOwnGateWhateverTheOrder`.
  - **Which calls may hand out access** is `gateway.tools.class_hands_out` (`Tool.HandsOutCalls`): `every` where the
    tool hands out on its own (its row or its pinned twin's, a spelling no twin matches, a draft's mark, an output
    schema that hands out); `some` where only a call's arguments can make it (`Tool.MayHandOut`: a `hands_out_unless`
    rule naming the tool, or any `hands_out_when` rule of its app, but for a rule about a link on a look whose links are left
    out, since a call may send an argument its input schema
    doesn't list, closed or not: the gateway holds only planque's browse tools to their schema,
    `TestAClosedSchemaDoesNotKeepACallFromHandingOut`, `TestAnUnlessRuleAloneMakesAToolMayHandOut`; or planque's
    `browse_act` and each of its tools that open a page (`contract.OpensPages`), whose call can carry a value from the person's records out to a site,
    `TestABrowserToolMaySendARecordOut`); else `none`.
  - **A browser call that carries a value from the person's records asks every call.** The agents runtime marks where
    each value a browser call types came from, in the call's `_meta` (`dev.kiff/provenance`): the person's own words
    (`request`), their records (`records`) or `unknown`. A call with any value marked
    `records`, on a person's run or not, is data leaving, whichever of the browser's tools opens the address and whatever
    it's called: it is irreversible and asks its owner every call (`each_call`),
    as a hand-out does, whatever a Card opens or counts, so no count answers it. Its Card is served `gate_why: "access"`
    for those calls (above), and the card lines draw them as data leaving, asked first. Such a line names
    the app and not the tool, since the tool's other calls have a line of their own; where these are refused, the last line
    says it of everything not listed. The job's own words typed into
    a site's own search box still go ahead (a write), and a fill with no mark keeps its class. Held by
    `TestACallCarryingARecordAsksEveryCall` and, through the gateway, permitGate and decide,
    `TestACallCarryingARecordIsHeldEveryCallWhateverTheCardCounts`.
  - **On a server that asks no sign-in, the same holds for every tool, and a call with no mark asks too.** Nobody vouches for such
    a server, and what a call sends goes to somebody the person has no account with. Its relay says so with `no_sign_in` when it
    registers or updates the tool; once said, it stays. The gateway lists the tool with `dev.kiff/no_sign_in` in its `_meta`, and
    the runtime marks each top-level argument of a call under `arg:` and its name. An argument marked `records`, or one with no
    mark, asks each call; `request` and `unknown` go as the Card says, and count, as a browser's do, on a person's run alone, by the grant
    KIFF signed for it: on a call with none, each argument asks. So a look that the Card names by its vendor's mark goes on
    that one yes, and somebody who only looks things up isn't asked at each. The runtime marks a value of its own making `records`
    in a run that has read the person's. planque's word that such a server's answer was read with no session (`dev.kiff/read`,
    `none`) is kept for the runtime; a server's own word is taken out. A new description of the tool counts as a new tool for what
    its person said of it (`SaidOf`). Held by `TestAServerWithNoSignInAsksForWhatIsntMarked` and, through the gateway, permitGate
    and decide, `TestALookWhereNobodySignsInAsksOnlyForWhatLeaves`.
    A page's opener, whose other calls go by themselves, asks for such a call on a Card that doesn't open the class too, and isn't
    refused: only the value raised it (`kiff_class_by: "record"`, `mandate.Request.RecordLeaves`), and the yes is to that call alone.
    A Card set to refuse still refuses. Held by `TestAValueOfTheirsLeavingAsksWhateverTheCardOpens` and, end to end, the clicks of a purchase.
  - **A step whose form goes to another site says which.** Where planque's own `browse_act` names a step's form by its
    host alone (`form: {"host": "https://pay.example"}`, that one key), and that host isn't the call's own, the gateway
    sends the two sites as `kiff_form_to` and `kiff_form_from`. apps/api reads them only on the gateway's signed call
    (`takeClass`) and keeps them on the request for display (`FormTo`, `FormFrom`), never in its fingerprint, and the
    hold then says where the form goes. It decides nothing: the step waits exactly as it does without it. A host that
    couldn't be read (`""`), a mark with any other key, or the same key from any other tool sends neither, and so does a
    call that sends two forms and doesn't name one and the same other site for both. Held by
    `gateway/internal/gateway/form_sent_to_test.go`, `api/internal/handlers/held_form_sent_to_test.go` and, end to end,
    the clicks of a purchase.
  - **A step that sends numbers no field shows says them.** A shop's button can send a quantity by itself. The browser's mark of
    such a form then has `counts`, the numbers by the names they go under (`{"quantity": "20"}`, or `"1, 3"` for a name sent
    twice): whole ones of three digits at most, each name one of `fields`, and no more of them than that name is sent. Any other
    `counts` makes it no mark, and the call asks. The browser sends that request with those numbers or not at all. Such a call
    never passes for a look or a search. Under a Card that buys, it goes with nobody asked only where that Card's owner signed a
    total for its purchases: the gateway names it `kiff_to_buy_says`, and an api that doesn't know that name asks.
    **Whoever is asked is shown the mark as `to`, where the form goes, and `sends`, those numbers** (`shownArguments`), and not
    how often a name is sent, which reads as another quantity. The call's record keeps the mark whole, and what's decided, signed
    and sent goes by it. A mark KIFF can't read whole is shown as it came. Held by `TestWhichStepsAreNoMoreThanAPurchaseNeeds`,
    `TestAHeldPageStepShowsWhereItGoesAndHowMany`, `TestTheAppsAreShownThatViewAndTheRecordStaysWhole` and, end to end, the
    clicks of a purchase.
  - **Their delivery address goes to the shops on their Card.** A purchase's rule may name its shops (`shops`, 20 at most, each a
    host as `mandate.ShopNamed` keeps it, never a public suffix). Where a page step types a line of the signed address, or sends a
    form that the browser says goes to the page's own origin and holds nothing of a person's but their name and address (`form:
    {"host": "https://shop.example", "holds": ["address"]}`), the gateway names the page's site as `kiff_to_buy_at`. It goes with
    nobody asked only where each Card that covers it names that shop (the same host, or one under it) and holds its purchases to a
    total. No shop named, no site said, any other kind in `holds`, a form that goes elsewhere or doesn't say what it holds: it asks,
    and where the shop is all that's missing the hold says where the address goes. The pay is held to the same shops, bought from
    before or not. Held by `TestWhatGoesUnderAPurchasesYes`, `TestACardThatNamesItsShopsPaysOnlyThere`, `TestAShopOnACardIsOneShop`
    and, end to end, the clicks of a purchase.
  - **A held mail says who gets it where its connection fixes that.** Such a call names nobody, so the gateway sends the
    addresses that its owner's approval of the connection names as `kiff_reaches_only`, and only where the call is held
    to them (`goesToSigned`). apps/api reads them only on the gateway's signed call, keeps them on the request
    (`ReachesOnly`), never in its fingerprint, and the held mail has them as its `to`. They decide nothing. The owner's yes
    holds for them alone: where the mail would go to anybody else by the time it's sent, or nobody says to whom, the call
    ends unsent as one whose question changed, and is asked anew. A hold from before they were said is answered as it was.
  - **A call that asks every call says why.** Beside `each_call`, the gateway sends `kiff_each_call_why`: `records` for
    a call carrying a value from the person's records, or `hands_out_read` for a tool planque marks read-only whose
    answer hands out a link or a key (`eachCallWhy`). apps/api reads it only on the gateway's signed call (`takeClass`,
    those two values alone) and keeps it on the request for display (`EachCallWhy`), never in its fingerprint. The
    owner's hold then reads "This sends a value from your records to a site" or "This only reads, but its answer holds
    a link or a key that opens without signing in", in place of "This moves money" for a money-class read that hands
    out, or "Each call asks you first"; the agent reads the same reason. A language without the line falls back to
    "Each call asks you first". The records line gives way to a money line: a browser step no review classed still
    says KIFF can't tell what it does on the page, a call KIFF can't tell moves money says that, and a money call with
    no amount read says so, whatever record each carries, so a pay click after a records fill never reads as only
    sending a record (`TestARecordsCallKIFFCantTellMovesMoneySaysTheMoneyLine`). Held by
    `TestACallThatAsksEveryCallSaysWhy`, `TestAHeldCallSaysWhyItAsksEveryCall`, `TestTheAgentReadsWhyItsCallWaits` and
    the records e2e above.
    It's NULL until the gateway writes it, at connect, at each start (over NULL or a stale value, even where every
    other class field is unchanged) and once a relay's change is recorded again (the change clears it), so a row stored
    before the column, or by a gateway that doesn't write it, reads `unknown`, never `limits` or `open`; so does a
    value KIFF doesn't know. Held by `TestRecordClassesWritesWhetherAToolMayHandOut`,
    `TestAConnectedToolIsStoredWithWhichCallsHandOut`, `TestARelayPatchesItsOwnToolWithoutLoweringItsClass` and
    `TestPostgresReadsTheClassFloor`.
  - **A draft never lowers a kind.** Every draft path (create, preview, confirm, redraft and a trial's Cards), whoever
    submits it, refuses a kind below its tool's stored class, naming the class (`kindBelowClass`). Only the person
    lowers a kind, on their own signed change of the Card (the issue route, held to the floor alone). tafs cloud's draft
    check, reading `tool_class`, is to be a second layer. The apps offer the kinds in `kind_choices`. The per-call
    floor still decides each call.
  - **A Card that refuses every call says so.** On a Card that refuses past its limits (`on_exceed` not `owner`)
    with a count of the owner's of 0 for no item, and no extra room ever granted on it (`room_grants`) or active
    (`extra_room`), nor any that issuing it keeps from the Card it revises (`mandate.WithRoomKept`, as `keepRoom` runs
    on issue: a draft's after terms and the change sheet's preview read it), every call is refused: its lines (`cardwords.Lines`) are each
    grant's name and one line, "Each call is refused" (`EachCallRefused`, in the cardlines group in every code that
    has it whole). No per-call figure, total, opening ("May move money"), kind or purchase line is drawn, since each
    would read as a call it lets through. KIFF's own ceiling (`origin: guard`) is never such a count. On a Card that
    asks, the same count reads "Each call asks you first". Held by `TestLinesOnACardThatAsks` and
    `TestARefusedCardInFrench`. Where Cards are read together, only different actions that read as one name add
    their action in words (`cardwords.Alike`): one action on two Cards reads as itself.
  - **A Card that asks says how long the owner has to answer.** On a Card that asks past its limits (`on_exceed`
    `owner`), KIFF's own default included (`hold_expiry`; a day for a new Card, `mandate.DefaultHoldExpiry`; 10 minutes
    for one signed before a new Card always said it, `mandate.UnsaidHoldExpiry`), the last of its lines (`cardwords.Lines`) says the wait: "A call that asks you is refused if you don't answer
    within 1 hour" (`NoAnswerMinutes`, `NoAnswerHours`, `NoAnswerDays`, in the cardlines group in every code that has
    it whole, each in its language's plural). The wait reads in days, else hours, else minutes, whichever is whole, and
    never as longer than it is (90 seconds reads as 1 minute). A Card that refuses says nothing of it.
    A draft's Card reads its `hold_expiry`, a Card in force its `hold_expiry_seconds`, and a revision that leaves
    `hold_expiry` out reads the wait it keeps from the Card in force (`HoldExpiryKeep`; a mark for its lines alone,
    never served). Held by `TestACardThatAsksSaysAWaitTheOwnerChose`, `TestTheWaitInEveryLanguage` and
    `TestARevisionKeepsTheCardsWaitInItsLines`.
  - **A lowered kind says so on the Card.** Where a grant's kind is below its tool's stored class, KIFF writes a
    line of its own after the tool's, in the Card's lines (`cardwords.Lines`), read from the signed kind and the class
    alone, never from `kind_from`:
    - a write: "You said “{tool}” can be undone."; a delete lowered to irreversible: "You said “{tool}” only
      changes, it doesn't delete.";
    - then what KIFF does with the tool: "It runs on its own, for this job." for a write, or an irreversible one the
      grant opens for every call; "It asks you each time." otherwise, and on a Card that asks before every call.
    - The words are in the cardlines group in all 44 codes (`KindYouSaidUndoable`, `KindYouSaidNoDelete`,
      `KindRunsOnItsOwn`, `KindAsksEachTime`).
    - **No line, no Card:** a lowering KIFF has no words for is refused on every route (`kindUnworded`), and its
      lines are an error, never lines without it. So is any kind on a tool with no class stored (one being recorded
      again after a relay's change, or never recorded), since KIFF can't tell whether it lowers it; a grant with no
      kind is unaffected.
    - **The owner signs what they read:** a Card that lowers a kind shows `kinds_said`, the digest of each lowered
      grant's action, kind and class. The Card is issued, or reissued, only with that digest in its signed body
      (`contract.Card.KindsSaid`); a body that drops it, or one read before a class moved, is answered `read_again`.
      A Card that lowers nothing needs none. Lowering a kind is a widening too, so it's signed with the approval key.
    - **The change sheet's preview:** `POST /v1/me/mandates/preview` takes the body `POST /v1/me/mandates` takes (the
      Card as edited, not yet signed) and answers `{id, lines, kinds_said?}`, issuing nothing. The apps show those lines
      and send that `kinds_said` back when the person signs, so no app works the digest out itself. It's checked as issue
      checks a Card (the floor, a lowering with no words, the editor rule) and needs a session that manages Cards; it
      asks for no signature, since nothing changes.
    - With the classes unread, a Card in force shows no such line and no digest, since KIFF can't tell.
    - **The setup's one approval:** the person picks kinds where they confirm the draft, not on a change sheet after.
      `GET /v1/me/agent-drafts/{id}?kind=<action>:<kind>` (once for each pick) answers the draft's view with the picks
      written into its Cards as shown, so each Card's "You said…" lines and `kinds_said` are the ones the confirm is held
      to. `POST /v1/me/agent-drafts/{id}/confirm` then takes `kinds: {"<action>": "<kind>"}` and `kinds_said:
      {"<card id>": "sha256:…"}` beside `version`. KIFF writes each pick into the Cards it issues as the grant's `Kind`
      with `KindFrom: person`, and holds them to what the issue route holds a person's own signed Card to: the floor, a
      read only where the floor is a read, words for every lowering, and the digest of the lines read (`read_again` when
      it's missing or stale). A pick for a tool the draft doesn't grant, the same tool twice, money, or picks on a trial
      are refused with 400. A confirm whose picks lower any kind takes the approval key behind the fingerprint
      (`critical_key_required` otherwise, never a tap in an approval window); a pick at the class lowers nothing and
      needs no more than the draft does. A confirm with no `kinds` is the confirm it always was
      (`api/internal/handlers/draft_kinds.go`, `draft_kinds_test.go`).
    - **Not known, not guessed:** a drafted grant whose tool no rule knows (irreversible by "unknown is closed" alone)
      carries `kind_unknown: true`, so the apps draw its kind "not known"; a tool whose write no review proves keeps
      `kind_known: false` and reads "guessed". Display only.
- **A write no review proves is closed too** (from real tools: a subscription that bills a saved
  card, a mail rule that forwards every later mail, a deploy key, a guest, a public post, an archive of many records,
  each named as a plain write). A name can't say what a call does, so a `write` is a `write` only when review says
  what it does: its app's reviewed table names it, a reviewed catalog profile (`source: catalog`) declares its effect
  as `writes`, `none_until_approved` or `opens_pages`, or it's one of the platform's own tools on its own control host.
  Any other write is `irreversible`, with `kiff_class_by: "unproved"` (`gateway.ClassByUnproved`):
  - closed until a Card opens it for that tool. A draft fills that opening (below), so the owner signs it once, at
    setup, with the Card's other lines; a call no Card opens is refused as closed, and the taf asks;
  - a Card that opens it and holds a count **answers** its calls, as for a reviewed irreversible class: the owner
    consented once. A money call is answered only by a Card that bounds its amount and a total, as any money call is;
  - its owner may say what nobody else can: that it only changes something, and that nobody else sees what it does. KIFF offers it
    (`may_say_alone`, the question and its answers in the reader's language) only on a tool that no review, mark, amount, address
    or access word speaks for. Their yes signs it as the kind `write` with `said_of`, a digest of the tool as it was: its app, its
    name and its fields. Its calls then go by themselves, but for one that carries a sum of money, and the Card says both. Once
    the tool changes, `said_stands` is false, each call asks again, and the Card says that too;
  - **a look goes by its app's own read-only mark, once a Card names it.** Where only a word in its name held such a tool, or a verb
    no rule knows (`looksByItsMark`; `kiff_class_by: "name"` or `"unknown"`), a draft names it: `kind: read`, `kind_from: app`, and its
    digest in `said_of`. The line says that it only looks, by its app's own word, and the one yes to that Card lets its calls go. Its
    class stays `irreversible`, so a Card that doesn't name it asks as before, one signed before among them. An address, a send, a sum,
    the app's own "destructive", a link or a key in its answer, a description or an argument that says it can change things, a word for a
    key in its name, a name that begins with a change, and any row of ours hold it whatever its mark says. A call that carries a sum
    asks, and so does each call once the tool is another one. No count answers those. `testdata/looks-by-mark-count.txt` counts the apps' lists.
    Held by `TestWhichLooksGoByTheirAppsMark`, `TestADraftNamesEachLookByItsAppsMark` and, through the gateway, permitGate and
    decide, `TestALookOnAnyAppGoesOnceItsCardNamesIt`;
  - the Card says so: the gateway records it (`gateway.tools.class_unproved`), and when KIFF shows a Card its opening
    on that tool reads that its app doesn't say what it does, that it could charge you, send, delete or share, maybe
    for good (`OpensUnproved`), and its widening line the same (`mandate.UnprovedFormat`), never only "May do what
    can't be undone". The signed Card carries no new key: the line is chosen from the account's tools when it's shown.
    KIFF's 8 Card languages have it; any other reads it in English, like the Card's other lines.
  - The hosted browser's tools are named, so never unknown, but their names prove no effect. What does is their row
    in `classes/browser.json`, for planque's browser alone, known by the tool's own name on one of planque's grants (planque
    registers its browser under no app; `opensPages`): a write
    that opens a page and submits nothing. The row holds before the connection's own yes and after it, so a Card drafted
    for one yes over both reads each page tool as it will be. A call waits for that yes: planque refuses it, and KIFF
    classes it unproved while no reviewed profile is in force (`pageWaits`), so it asks whatever a rule says. The
    same name on any other server is unproved.
- **A draft's openings** (`draftOpenings`), on every account: KIFF fills `irreversible` for a granted tool its table
  classes so, as the draft is made or previewed, and each is a line the owner reads before the fingerprint. It never
  fills `delete` or `money`: those open only when the grant names them itself, as the owner asked (28 Nov ruling).
  Nor does it fill a tool irreversible by "unknown is closed" alone on no reviewed route (`gateway.tools.class_unknown`):
  each of its calls asks whatever a Card counts, so no Card says it opens it. The owner opens it on the grant if the taf
  needs it.
  What's shown is what's signed: the preview answers the openings it filled as `openings_digest`, and a submit that
  confirms carries it in its signed body. KIFF fills again and refuses with `read_again` when they differ, or when the
  digest is missing and something would be filled. A batch's preview (a first start) fills with the classes the batch's
  tools will be stored with, which the gateway sends, so the submit after the batch fills the same.

### Worked examples

| App | Tool | Signals | Class |
|---|---|---|---|
| Qonto | `list_transactions` | readOnlyHint, verb `list_` | `read` (two agree) |
| Qonto | `list_client_invoices` | readOnlyHint, verb `list_`, but each invoice carries `invoice_url`, a public page that opens with no sign-in | `irreversible`, `hands_out: link` (asks every call) |
| Qonto | `get_organization` | read_only (planque), verb `get_` | `read` |
| Qonto | `create_client` | verb `create_` | `write` |
| Qonto | `create_client_invoice` | verb `create_` + `invoice` | `irreversible` (the draft pin lowers a call with `status: draft` to `write`, as today) |
| Qonto | `send_client_invoice` | verb `send_` | `irreversible` |
| Qonto | `create_transfer_request` | noun `transfer` | `money` |
| Qonto | a SEPA direct-debit tool | nouns `sepa`, `debit` | `money` |
| Qonto | a membership or team write | nouns `membership`, `team` | `irreversible` |
| Qonto | a bank-account write | noun `bank_account` | `irreversible` |
| Qonto | `show_view` | readOnlyHint, verb `show_` | `read` (two agree) |
| Stripe | `stripe_api_write` pinned to `PostInvoicesInvoiceVoid` | operation verb `void` | `irreversible` |
| Stripe | `stripe_api_read` pinned to `GetRefunds` or `GetPayouts` | read_only (planque), a reviewed operation row (`reviewed_operations`: GET in Stripe's reference), `expand` neither fixed nor open | `read` (without the row, the nouns `refund` and `payout`: `money`) |
| Stripe | the same with `expand` fixed, in its input, an open input, or sent on the call | the row's held argument | as without the row: `money` |
| Stripe | `stripe_api_details`, pinned to any operation or none | read_only (planque), a reviewed describing row (`reviewed_describers`): it answers parameters, never data; only the operation, `stripe_context` and `livemode` settable, whether or not its input says it takes no other (Stripe's own doesn't), beside the argument KIFF sets itself | `read` (without the row: `irreversible` unknown, or `money` pinned to a charge); any other argument fixed, open or sent: as without the row |
| Stripe | `stripe_api_read` pinned to `GetChargesCharge`, or `STRIPE_RETRIEVE_CHARGE` | on one of planque's grants, a look that answers who paid (`only_looks`, `about`: `payer`), its receipt's link left out | `irreversible`, asked until a Card opens it by that; anywhere else asked every call |
| Stripe | `stripe_api_read` pinned to `GetCharges`, `GetInvoices`, `GetFiles` or one of the four beside them | on one of planque's grants, a pinned twin that only looks (`STRIPE_LIST_CHARGES`), its links left out, `expand` neither fixed, open nor sent | `read`; anywhere else, or with `expand`, at least `irreversible`, asked every call |
| Stripe | `stripe_api_read` pinned to `GetCheckoutSessions` (and the other ten in `pinned_twins`) | a pinned twin (`STRIPE_LIST_CHECKOUT_SESSIONS`): each open session's `url` | `irreversible`, asked every call |
| Stripe | `list_customers` | readOnlyHint, verb `list_` | `read` |
| Composio | `GMAIL_SEND_EMAIL` | app prefix dropped, verb `send_` | `irreversible` |
| Composio | `GMAIL_LIST_THREADS` | readOnlyHint, verb `list_` after the prefix | `read` |
| Composio | `OUTLOOK_QUERY_EMAILS` | readOnlyHint, verb `query_` after the prefix | `read` (two agree); without the hint, `irreversible`, closed |
| Composio | `AGENT_MAIL_LIST_INBOXES` on the `agent-mail` connection | readOnlyHint, verb `list_` after the connection's app (`agent_mail`, both words) | `read` |
| Composio | `MICROSOFT_TEAMS_LIST_TEAM_MEMBERS` on the `microsoft-teams` connection | readOnlyHint, verb `list_`, noun `team` after the app | `irreversible` (the app's own `teams` never raises) |
| Composio | `CHARGEBEE_CREATE_SUBSCRIPTION` on the `chargebee` connection | verb `create_` after the app, whose name holds `charge` | `money` (the slug's first word raises, as with no app; only its later words are read without) |
| Composio | `NOTION_DO_THING` (made up) | no annotation, no known verb or noun | `irreversible`, closed |

**Qonto's 32 granted scopes:** a grant's scopes say what the sign-in allows as a whole, not what each tool needs, so they
classify no tool. They decide only which tools the grant lists. The tools those scopes add (direct debits, payment links, bank
accounts, team and membership writes) are classed by their nouns above, and each is checked on the fresh full-scope list.

**The one edge, settled by the security review:** `readOnlyHint` alone never makes a tool `read`. MCP calls these hints: the
vendor's own claim, unchecked, and relayed from servers we don't control. A hint may raise a class alone and never lower one.

**Tests the code PR carries:**
- a tool named `list_` whose vendor sends no `readOnlyHint` is no `read` (one signal), and one named `list_cards` with it is
  a `read`, not `money`;
- `readOnlyHint` on `create_payment` stays `money`;
- a tool nothing classes is `irreversible`;
- an override lowers only with its reason, and never a `money` tool;
- a Card signed before the switch keeps a tool step 6 raised from `write` to `irreversible`; it doesn't keep a tool that
  classes `money` or `delete`, or one raised by another step; a new version of that Card drops it; and a Card naming
  `create_client_invoice` still gets `category_closed` until `irreversible` is opened;
- the identity read calls no tool with the read-only mark and an identity noun but no `get_` or `list_` verb (an
  `update_organization` marked read-only is never called), and none the vendor marks destructive.

### The class the connection asks for before it connects a tool

The connection service marks reads before KIFF has connected anything: in its catalog search and app guides, when it
refuses a setup read that isn't one, and in the `read_only` it declares at connect. It doesn't class them itself. It asks
KIFF with `POST /v1/classify` on the gateway:

- **Only the connection service is answered.** It signs the request with its event secret. The MAC is taken over
  `classify:` plus the request's id, its timestamp and the body, so a refund event's signature is never one over this
  request. A timestamp more than five minutes off is refused.
- **The test stack's classify-only key** (`KIFF_CLASSIFY_TEST_SECRET`, `classify_test_secret` in KIFF's one secret)
  signs this route too, the same way, and no other. A request it signs gets 401 on the refund events route, the one
  other route the connection's signature guards. It's minted fresh for the test stack and lives only in KIFF's secret
  store and the test stack's connection service. Classifying reads no account and writes nothing, so the key gives the
  test stack only what the rules in this repository say. The bounds are the same: the body's 4 MiB, 1000 tools and the
  five minutes. **Unset means off**, and so does a key equal to the connection's own. To revoke it, remove it from KIFF's
  one secret and deploy. To rotate it, mint a new one; no old key is kept.
- **The body** is a list of 1 to 1000 tools:
  `{vendor_tool, name, app, description, input_schema, output_schema, read_only_hint, destructive_hint, money, operation}`.
  `vendor_tool` is required, and a key KIFF doesn't know refuses the whole request.
- **The answer** has, for each tool in order: `{vendor_tool, class, opens, conditioned, unknown, unproved, floor, known, hands_out}`.
  This is the class record KIFF stores for that tool when it connects it through one of the connection's grants.
  - `conditioned` is also true when the tool's app hands out access by an argument a call sends (`hands_out: some`), such
    as Wrike's `withUrls`. `class` is then what a call that sends neither takes, and KIFF classes each call again.
  - `classes_version` digests the reviewed tables and the build of the rules that read them. A cache keyed on it is read
    again when either changes.
- **The vendor's read-only mark counts only when nothing about the tool says it can change things.** That means its name
  (GraphQL, execute, raw, a custom request), its description ("including mutations", any request) and its arguments (a
  document, SQL, a script, a body, a method beside a url) (`MayChange`). Unknown is a write.
- Answering classes nothing, stores nothing and allows nothing.

## Part 2: a generic identity read at every callback (planque)

At each OAuth callback, planque reads whose account the sign-in is, by one rule:
1. the provider's OpenID userinfo (`sub`, `email`, `name`), or token introspection, where offered (neither Qonto nor Stripe
   publishes one today);
2. else **the MCP server's identity tool, found by one rule:** a tool that is a `read` by Part 1's own two signals, the
   vendor's read-only mark (planque's `read_only`) **and** a read verb, `get_` or `list_`, at the start of its name, with
   nothing marking it destructive. Among those, one whose name says it returns the signed-in account (`authenticated`,
   `whoami`, `me`, `current_user`, `account`, `organization`, `organisation`). The mark plus a noun is never enough, so a
   write named after an account or organization is never called at the callback. It's called once, with no arguments.
   Qonto's `get_authenticated_membership` and `get_organization` and Stripe's `list_available_accounts_or_orgs` fit. Several
   fit: the first in that word order. Its answer gives `id` and a label (a name, legal name or email) by the same field
   names for every app;
3. else **empty**.

- What's kept is `account: {id, label}`: an id the vendor gives and a label for the owner. No token, no other field.
- **Empty means no resume** for that app: a sign-in that can't say whose account it is can't be resumed on another device
  or after a lapse, and fails closed to a fresh sign-in.
- The owner sees the label in the words planque already sends (`account_words`), and the resume's signed text names it. No
  new approval words: the resume reuses the signed-in words the phone already shows.
- **The identity read is recorded** in the connection's record, like any call planque makes for it, so "every call is
  recorded" stays true. It's outside any Card: it reads only whose account it is.
- **The privacy page's account sentence changes first:** a resume finishes only with the same account, read once at sign-in.
  The new text ships before the identity read is on for any customer.

## Order

After the sign-in fix and the rest of browser batch 2. The code follows this contract once its security review is done:
cloud (Part 1), then planque (Part 2).

## A call is held for what it sends

A tool can be held for a fact that sits in one of its arguments. Making a sheet lets others in only when it names a folder
they share; an event reaches somebody only when it has guests. A call that doesn't send that argument isn't held for it.

- **The reviewed row says so:** beside its `does`, `unless_only` names the arguments that don't carry the fact
  (`gateway/internal/gateway/shed.go`). A call that sends only those is a `write`; every other call keeps the row's class.
  The harmless arguments are named, never the dangerous ones, so an argument the vendor adds later is held until it's
  read. An argument is sent when its key is there, whatever its value, spelled as the vendor spells it. KIFF's own (the
  operation id, the taf's words) aren't counted.
- **Only where the call's arguments are the vendor's:** the relay says so with `vendor_args` when it registers or updates
  the tool: it renames none, nests none and sets none but the `fixed_arguments` it sends KIFF, which are read as sent.
  Without that word, every call has the fact. Nor is a tool lowered that its vendor marks destructive, that moves money,
  that pins an operation of a broader tool, or whose relay sets a value of its own (`vendor_pins`,
  [what a connection fixes](what-a-connection-fixes.md) among them).
- **An argument can be harmless at one value alone:** `unless_value` names it with that value, a text or a yes or no: the person's
  own calendar (`"calendar_id": "primary"`), nobody told (`"send_updates": "none"`). Any other value of it keeps the fact. One that
  the connection fixes at such a value can't be sent as anything else, so the tool can be a `write` with it. A relay may
  add such a one later beside what it fixes already (`Tool.HarmlessAt`), and no other.
- **A Card signed before KIFF could tell** said that each call of the tool asks, so on it a plain one still does, and its page says
  so. The gateway keeps since when (`class_plain_since`) and says it with such a call (`kiff_plain_since`); it's empty for a tool of
  which KIFF always could. Where the Card's own count lets the tool's other calls go, a plain one goes with them.
- **Its answer:** such a call doesn't ask for a link or a password that its answer's schema declares, because none reaches
  the taf: its permit says `plain` (`contract.DoesPlain`), and the relay leaves any way in out of the answer, as out of a
  look's. A relay that says `vendor_args` does. The calls that send another argument ask, as before.
- **A connection that takes only harmless arguments** can never carry the fact, so the tool itself is a `write`.
- **What KIFF lists:** each tool carries `_meta["dev.kiff/does"]`, beside `dev.kiff/class`: what a call of it does, from the
  reviewed row, as `[{"fact": "lets_in", "by": ["folder_id"]}]`: `by` is every argument the tool lists but the harmless ones. A
  call has the fact when it sends one of them; with no `by`, every call has it. No row, no key: the class then decides.

Held by `TestACallIsHeldForWhatItSends`, `TestAToolSaysWhichOfItsCallsAreHeld`, `TestEveryRowThatShedsIsOneThatWasRead`,
`TestAToolHeldForAnArgumentSaysWhichCallsAsk`, `TestAPlainCallAsksOnTheCardsSignedBeforeKIFFCouldTell`,
`TestAPageSaysThatPlainCallsAskWhereItsCardIsOlder` and, end to end, `TestAPlainEventGoesOnlyOnACardSignedSinceKIFFCanTell`.

## A tool with an argument held

Some tools are classed by a worst case that one argument switches off. Adding rows to a sheet can write over the cells
below the table, unless the vendor is told to insert them.

- **The reviewed row says so** in `when_fixed`: the value, the class it leaves (a plain write, never less), and where
  that's written in the vendor's reference.
- **KIFF sends that value on every call,** and a call that sets the argument, in any spelling, to another is refused.
- **Only where KIFF can know that the vendor gets it:** the tool's schema lists that value, and its relay says
  `vendor_args`. Anything else keeps the row's own class: a tool the vendor marks destructive, one whose relay or
  connection sets something itself, a schema that can't be read.
- **Today:** `GOOGLESHEETS_SPREADSHEETS_VALUES_APPEND`, with `insertDataOption` held at `INSERT_ROWS`, and
  `valueInputOption` at `RAW`: text a taf copies from a mail is stored as text, never as a formula that could send the
  sheet's other cells away.
- **Rows inserted, and formulas let through,** is a third state of that tool, in the row's `runs_text`. Nothing is written
  over or taken out, so its Card's line doesn't say "Delete something": it says that text may run as a formula
  (`Tool.RunsText`, `gateway.tools.class_runs_text`, `cardlines.Formula`). It's words alone: the class stays a delete's, so its
  calls ask, or are shut, where they were. Held by `TestARowWithFormulasIsSaidAsOneAndHeldAsBefore` and
  `TestARowWithFormulasIsReadAsOneAndGroupedAsItsClass`.

## A look at somebody else's record

An employee's pay, their id numbers, their bank or their health: that person never met the agent. A look that answers one starts
closed. It asks, until its owner opens it on their Card by a line that says what it reads; then it runs like any look.

- **The reviewed row says so:** `"class": "irreversible", "kind": "others_record"`, with `about`, one or more of `pay`, `ids`,
  `bank` and `health`, from the vendor's page or a real answer. Nothing said, one twice, or another word, and the gateway doesn't
  start. No name of a tool or a field stands in for it. A person's own pay, a pay scale, and a staff list with a name and a work
  address stay ordinary looks.
- **The opening names it whole:** `{"class": "irreversible", "argument": "about", "value": "pay health"}`. One for pay doesn't
  open an answer with health in it, two apart don't make one, and the class opened with no argument opens none
  (`mandate.Opened`). It needs no count. KIFF works out `about` from the row, and never from what a call says.
- **Its owner opens it.** No draft is filled with this opening. From a rule that lets the look run, KIFF writes it, and its line
  reads "Reads other people's pay" (`words.OthersRecord`). Marked as the assistant's idea, such a rule is refused
  (`opened_by_its_owner`): it asks, until the person says that it may go by itself.
- **It opens nothing else:** what was read goes on only by a send or a change with a line of its own.
- **Who paid is one of these** (`payer`, always alone). Stripe's look at one payment answers the payer's name, their contact details,
  and their card's brand, last four digits and expiry date, and its line reads so (`words.OthersRecord`). It's on `only_looks` too, whose entry says
  `about`, so it starts closed however a person joined Stripe: by a sign-in, by Stripe's own server narrowed to that call, or by
  their own key, where the call's address has a row (`GET api.stripe.com/v1/charges/{}`). The list and the search of payments go as
  they did. A refund case's own look at its payment stays with KIFF, and asks nobody. A Card signed before says nothing of it, so
  it asks there.

Held by `TestALookAtSomebodyElsesRecordRunsOnlyByItsOwnOpening`, `TestALookAtSomebodyElsesRecordIsOpenedByItsOwner`,
`TestTheReviewedLooksAtSomebodyElsesRecord`, `TestSomebodyElsesRecordIsReadOnlyByItsOwnOpening`, `TestOnePaymentIsALookThatACardOpens`
and `TestWhoPaidIsReadOnlyByItsOwnOpening`.

## A search on a page, by itself

A browser's page tool fills in and clicks, so KIFF can't say what it does before the call, and each call asks. Its owner may open one
step of it alone, on a new Card: `{"class": "irreversible", "argument": "step", "value": "search"}`, beside the class opened for
every call.

- **The page says that it's a search,** and the gateway reads it from the browser's mark of the form (`"search": true`, a fifth key
  beside `method`, `action`, `enctype` and `fields`). A form that only fetches, without it, is no search: a short message to a shop
  fetches too. No word on the page and no word of the agent's counts (`Tool.pageStep`).
- **What's typed is the person's own words** by the runtime's mark, on a run KIFF checked: one text on one line, then one press.
  Another field, a tick, a second press, or a value from the person's records, and the call asks.
- **On the sites its connection's yes names,** and nowhere else (`contract.SitesNamed`, `contract.OnSites`). Where that yes names
  none, or its list was cut short, no search goes by itself, and no Card is written that says so.
- **A scroll goes too:** it sends nothing. **Every other step asks,** one that sends nothing included, since that's what the line
  says (`mandate.PageStep`), and a search goes only where each Card that covers it opens it.
- **The line:** "Searches shop.example by itself, in the site's own search box, with your words", and that anything else there asks
  (`words.SearchesAlone`). It's written from a rule that says the tool runs, with no figure on it. A Card signed before has no such
  term, and does what it did.

Held by `TestAStepIsASearchByThePageAlone`, `TestOnlyASearchGoesOnACardThatOpensOne`, `TestASearchThatGoesByItselfIsRead`,
`TestSitesAreNamedWholeOrNotAtAll` and, end to end, the clicks of a purchase.

## A call on a person's own key

With a key, a tool is one call on the vendor's API, and its name is only what a description calls it. KIFF knows such a call by
where it goes.

- **The relay says it** in `calls`, when it registers the tool: `{"method": "POST", "address": "api.example.com/v1/notes/{}"}`,
  the host and path as they're sent, `{}` for each whole part that a call fills in. An address that could be read two ways is
  refused, so is one said by any key but the relay's own (`connector`), and one in an update: what a signed Card asks about never stops asking because a row was found.
- **The row is found by that alone** (`called` in the app's table, `gateway/internal/gateway/vendor_call.go`), part for part. The
  nearest one is never taken, and an address with no row is as unknown as before, so it asks.
- **`only_fixed`** are the arguments the row was read with. It holds only where the connection fixes each at that text, and
  nothing else the tool takes could set it. Making an invoice is a plain change with `auto_advance` fixed at `false`, since the
  draft then stays one; left to the agent, it asks.
- **Signed in at an app, its own server makes the call,** so what's sent is one tool of that server's and an operation. Then `calls`
  is `{"address": "mcp.example.com", "tool": "run", "operation": "MakeNote"}`, with no method. The relay's word is only where to look:
  the row holds where KIFF itself fixes that very operation on the connection and nothing else could set it. Such a tool runs any
  operation, so its vendor marks it destructive whatever it's fixed to, and that one mark says nothing against a reviewed operation.
- **A mark that speaks against it wins:** one the vendor calls destructive, or a profile calls money, keeps that.

Held by `TestACallOnAPersonsKeyIsKnownByWhereItGoes`, `TestASignInsOperationIsKnownByWhatKIFFFixes`, `TestWhereACallGoesIsSaidOnceByItsRelay`,
`TestEveryAddressPlanqueSaysIsOneKIFFReads` and `TestACallOnAPersonsKeyRunsByWhereItGoes`.
