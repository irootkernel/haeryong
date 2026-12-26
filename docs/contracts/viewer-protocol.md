# Directory HTML/JavaScript viewer and host protocol

**Owner direction:** Haeryong manages an AI result as a directory containing any number of HTML pages and related files. Normal AI-authored HTML and JavaScript should run freely as a useful personal developer tool. **Profile:** `html_js_v1`. The owner chooses which generated/imported content to run. G-VIEW records `pass` for the bounded [viewer experiment](../testing/viewer-spike.md); the selected construction must demonstrate useful interaction, directory navigation and separation from Haeryong management privileges.

## One normal web-content profile

`html_js_v1` permits arbitrary author JavaScript and DOM behavior, inline or packaged scripts, JavaScript modules, frameworks, WebAssembly and ordinary browser APIs. Network requests, external scripts, CDNs and remote assets are allowed under normal browser, CORS, secure-context and permission rules. There is no required declarative action language, JavaScript API allowlist, generated-script hash allowlist, profile competition or universal zero-egress requirement.

Authors may implement scenarios, simulations, charts, filters and other interaction in ordinary code. A result may contain multiple HTML pages, nested directories, shared assets and arbitrary accompanying files. No single-entrypoint, `index.html`, author-written manifest, region declaration, file-type allowlist, file-count limit, directory-depth limit or HTML/package byte ceiling is required for importing or viewing a result. Preserve unknown files for download; the browser's ability to preview a format and the provider's ability to interpret it are separate capabilities. Downloading an attachment does not automatically execute a native program.

The immutable version records the complete selected directory snapshot and any available source metadata. Absent source evidence is an unknown/unverified basis, not an import or rendering failure. Runtime dependencies or network responses can change or fail independently and are not automatically part of that stored provenance. An externally fetched value does not become verified source evidence merely because the artifact displays it. Show a useful load/error state when a required dependency is unavailable. Self-contained assets are useful for reliability, not a mandatory ban on CDNs. See [package](package.md) and [schema registry](schema-registry.md).

## Directory loading and page identity

A document is the logical result directory; a version is an immutable snapshot of that directory. A rendered page is identified by `(version_id, page_path)`, where `page_path` is the exact relative UTF-8 path of the resolved HTML entry in that version. Identical basenames in different directories remain different pages. File names are not flattened or automatically rewritten. Resolve an exact stored path first; a Unicode canonical-equivalent spelling may resolve only to a unique stored entry under the [package path rules](package.md#directory-paths-and-page-identity), without case-folding or guessing an ambiguous match. Canonical `page_path` is the actual resolved stored entry, while requested/navigation spelling remains display context. An in-version symlink alias resolves to that same canonical page/region identity. Optional `navigation_path` retains the authored alias as display/navigation context, never another page or source identity; the selected loader documents its alias/base behavior while preserving ordinary authored URL navigation.

The trusted reader uses:

`/documents/{document_id}/versions/{version_id}?page={encoded_page_path}&page_query={encoded_artifact_query}&page_fragment={encoded_artifact_fragment}#region={encoded_region_id}`

`page_query` holds the artifact query without its leading `?`; `page_fragment` holds its fragment without the leading `#`. Encode these independently from the host URL. Both are optional display/navigation context, not additional content versions or source evidence. The optional host `region` fragment requests an integrated region focus without replacing the artifact fragment. An explicit `page` or deep link wins. Opening without a page chooses the owner's valid preferred default for that exact version, then the immutable package default, conventional root `index.html`, the sole HTML page, or Files/Pages in that order. **Continue** is a separate action that resolves the version's last-opened pointer and its independently saved page position; it does not change that default-page chain. Clearing the personal preference restores the immutable/default fallback and does not edit the original directory. Multiple pages without a preferred landing page are valid. The host listing does not insert a generated file into the original result.

Ordinary local HTML links, nested relative paths, root-relative paths, query strings and fragments resolve within the same exact version. Preserve CSS URLs, modules and dynamic imports, workers, WebAssembly, fonts, media and ordinary relative fetch behavior. A root-relative `/assets/chart.js` resolves at that result's content root, not at the trusted management API. The selected origin or asset relay must maintain this mapping for concurrent versions and multiple tabs; changing a global current-directory pointer is insufficient. Absolute external URLs retain ordinary external navigation/network semantics.

In-result page links update the reader's page context and history. Back/forward navigation, copied deep links, reload and opening a local page in a new tab keep the exact version, page path and requested query/fragment. Opening another HTML file does not import it as a new document or publish a new version. File navigation, a page list and a folder view remain available when the authored pages supply no links. Known browser-displayable files may use a suitable preview; other attachments remain downloadable with their paths and bytes intact. Executable HTML/SVG/XHTML previews use the unprivileged renderer boundary, including when reached from a file API or a new tab. A download or preview must not turn author bytes into a document on the trusted application's origin.

## Incremental retrieval and integrity

`GET /versions/{id}/render-bootstrap` supplies initial context and loading information, not a serialized copy of the result. `GET /versions/{id}/files` returns cursor-based metadata; `GET /versions/{id}/file?path=...` supports streamed regular-file retrieval and ranges. A directory or symlink returns typed metadata by default. Explicit `resolve_link=true` follows only preserved in-version entries with cycle detection, reporting `requested_path`, `resolved_path` and the resolved file's validator; a resolved directory still returns listing metadata. Outside-tree, missing or cyclic link targets return `NOT_FOUND` with authorized `reason=unresolved_link`, never an outside filesystem read. The unprivileged loader uses this same resolution and canonical resolved HTML `page_path`. The first page can open without loading every page, the entire inventory or all assets into memory. Fetch additional files when requested, virtualize/paginate long file lists and stream downloads. See [HTTP API](http-api.md).

Verify server-delivered stored content incrementally before the HTML parser, script engine, source renderer or provider consumes it. A loader may hash the requested object into verified immutable delivery storage, or verify recorded chunk digests before releasing each chunk. Stream or range-read those same verified bytes under the appropriate object pin; do not verify one path and later serve a different reopened file. This does not require buffering a large file in RAM or scanning the whole directory for each page view. Corrupt or missing requested stored bytes produce an explicit content error. This immutable stored-byte delivery guarantee is distinct from authored JavaScript or Service Workers generating, fetching or caching runtime responses. Such same-version author behavior remains allowed; derived/network content does not become a verified stored object or source fact.

Small transport chunks, cursor pages, backpressure and local caches are implementation mechanisms, not limits on the total artifact or the owner's input/output. Report actual disk exhaustion, disconnection, browser failure or unsupported preview behavior with progress and recovery actions. No silent truncation, file omission, downsampling or artificial maximum replaces those outcomes.

## Artifact and trusted host separation

Artifact code executes outside the trusted application's origin and credential storage. It receives no owner or agent bearer, localStorage access to the trusted UI, bootstrap secret, authenticated management API proxy or native Wails bridge. Use a separate renderer origin/context that does not share the trusted application's owner/agent credentials, or an equivalent construction that satisfies both this boundary and the directory-loading behavior above. A same-origin frame containing author code beside the owner's stored bearer does not satisfy it.

The authenticated host arranges delivery for the selected version under the normative [content delivery authority](authentication.md#content-delivery-authority). Its selected transport must support ordinary browser-initiated page, module, worker and media requests with that exact scope and resumable lifetime. The technical mapping below cannot broaden authority into an arbitrary authenticated API/filesystem relay; `context_ref` remains a data handle.

D-10 approves the [additional private HTTPS port experiment](../operations/deployment.md#approved-additional-port-renderer-experiment) on the existing node name as the first remote candidate. Choose and test the simplest functioning construction for each endpoint in G-VIEW before G-CONTRACT. Wails and private-browser endpoints may use different constructions, provided each passes the same required version-mapping, authority and navigation behavior. Their exact origin mechanisms and construction-dependent configuration/wire slots remain TBD until that evidence. Verify actual multi-page, relative and root-relative module/worker loading before choosing an opaque frame. If that construction prevents required ordinary web behavior, use a suitable separate render origin/context. Account for CSP inheritance if using srcdoc/blob, and configure the selected execution context so inline scripts, modules, frameworks, network/CDNs and WebAssembly work as intended. Keep trusted-UI code and its response policy separate from artifact execution. A separate renderer does not imply another daemon, a mandatory second API listener or a separate OS process.

Browser origin is scheme, host and port; one loopback Go/API listener does not imply one browser origin. Distinct private HTTPS ports with exact upstream mappings are the approved first candidate; host/native routing details remain to be tested. No wildcard DNS, owner domain, wildcard certificate or second daemon is approved or required. Added private renderer ports are not a storage, file-count or single-version product limit. Conversely, a shared origin with only a version path prefix does not by itself preserve root-relative requests. Referer guesses or a mutable root cannot substitute for exact version mapping. Record trusted/render endpoint separation, asset authorization, actual proxy behavior and the trusted/renderer same-site or cross-site relationship for each selected construction. Test ordinary workers separately from Service Workers and record platform capabilities for the actual scheme/OS/WebView; neither universal support nor blanket absence is assumed. The renderer endpoint must not serve the trusted UI or management API under an artifact origin, and renderer origins do not become allowed management origins.

Authored Service Workers are allowed where the platform supports them. Their registration or replacement must not replace Haeryong's version mapping or control retrieval for another result/version. Test authored root-scope registration alongside any Haeryong mapping worker. If renderer origins are reused, prove that previous clients/workers cannot control a newly assigned version before reuse; keep an origin unavailable for reassignment while that proof is absent. A `Clear-Site-Data` response by itself is not evidence that existing controlled clients have stopped. Cross-version mixing fails G-VIEW and cannot pass by being labelled a platform limitation.

Record author localStorage/IndexedDB and worker-cache behavior across reload, browser/daemon restart and mobile background/foreground. WebKit documents [partitioned, ephemeral third-party storage](https://webkit.org/tracking-prevention/); actual storage behavior therefore depends on the selected site relationship and embedding. Make a tested persistence limitation visible without promising cross-context persistence. Authored runtime storage remains distinct from durable notes/context adopted by the service.

Browser and WebView permission behavior is normal platform behavior, including user permission prompts where supported. The embedding configuration may delegate features that require an explicit browser permission; it must not silently turn the owner's Haeryong login into permission for a device capability. A platform-limited or denied feature reports its actual state. G-VIEW does not require proof that every possible network, WebRTC, DNS or browser API is blocked.

## Wails boundary and navigation

The Wails shell remains a client of the independent Go daemon through the narrow desktop Go proxy. Record the actual trusted Wails document origin, proxy/API path and credential storage for the pinned build in TASK-001-04 / G-VIEW. That native path does not by itself require opening browser CORS or treating a renderer origin as trusted. Artifact content cannot call Go bindings, use a privileged native runtime endpoint or receive native credentials. Inspect the pinned Wails construction and verify the relevant native sender/main-frame/origin boundary, or use an artifact context without native bindings. Exercise the actual native message-handler, generated binding and privileged runtime request paths exposed by that build from a child artifact frame, including after navigation and popup creation. A handler merely being hidden by JavaScript is not evidence that native calls are rejected. A JavaScript-supplied origin field or frame nonce is not a native authorization check.

Keep the privileged Wails document on its application origin. Local result navigation stays in its unprivileged renderer with host history integration. External navigation opens in an unprivileged browser/context and does not replace the privileged document with author content. A requested external link needs no Haeryong management privilege. Record how automatic loader integration updates the host's page/query/fragment and establishes the next page channel. Back/forward must return to the expected page once rather than creating duplicate host/frame history steps; a server navigation observation alone does not report client-only fragment or history changes. Host Copy link/Open in new tab actions use credential-free logical reader links. Verify authored `target=_blank`, middle-click and supported native/browser new-tab paths against the same immutable version, logical page path, query and fragment, including client-only changes. Record any direct delivery URL exposure under [authentication](authentication.md#content-delivery-authority). Redirect behavior is topology-specific: a top-level document request may be the intended unprivileged native renderer, and a server-only redirect cannot recover an unobserved client fragment. Select and prove a mapping that preserves these behaviors. These are checks of the selected configuration, not a universal adversarial WebView research program.

## Page integration channel

Ordinary HTML needs no author-installed Haeryong SDK. The loader supplies integration automatically where supported; optional author metadata or code may add richer region/scenario context. Any bootstrap or rendering wrapper is a derivative and does not rewrite the stored/exported original files or require script sanitization. A page whose runtime cannot provide detailed selection context still renders and offers host page/version-level actions.

Use a MessageChannel or equivalent sender-bound channel created by the trusted host for each integrated rendered page instance. Bind it to the particular child window, document version, exact `page_path` and protocol schema. A local page navigation establishes a fresh channel and disposes the old one while keeping the enclosing result and reader history. Also dispose on unmount/logout. An opaque frame may have origin null, so matching origin alone is insufficient. A render nonce identifies the channel and grants no management permission.

```json
{
  "protocol_version": "1.0",
  "render_instance_id": "render-example",
  "document_id": "doc-example",
  "version_id": "version-example",
  "page_path": "flows/retry.html",
  "sequence": 4,
  "type": "region.selected",
  "payload": {"region_id": "retry", "state": {"scenario": "partial-failure", "step": 3}}
}
```

The IDs above are illustrative labels, not a schema-valid published package fixture. Validate host-bound message type, current sender/page/version identity and typed envelope/payload structure. Display context is JSON/text; only declared context-transfer payloads carry byte buffers. Ignore old-page, stale/wrong-instance messages and coalesce excessive display updates. Region IDs are page-local Unicode strings. Their identity is `(version_id, page_path, region_id)`; the same ID on another page is independent. Optional authored metadata or runtime registration can supply stable regions. Ordinary DOM IDs may provide best-effort anchors. Pages without either still render and support page/version-level notes and questions.

Host display context may contain ordinary JSON without fixed author-facing field, string, enum or total-byte caps. A selected framework's internal state does not have to fit a Haeryong schema. A page may supply an appropriate serializable selection or scenario snapshot when integrating with the host; lack of one does not block rendering. Transfer large context in chunks automatically and stage it as an opaque `context_ref` rather than placing the entire object in every control message. Bind transient page context to its originating owner/session, version, page and render instance. When an explicit Save/Ask action is accepted, the saved record or job adopts the immutable context and its lifetime pins. Subsequent reads use current authorization for that record and do not require the originating session or render instance to remain alive. Loading a page or sending display context does not start an AI request or save personal review. Until the owner chooses a host action, context may remain local. See the [schema registry](schema-registry.md) for context storage and lifecycle.

| Direction/type | Payload | Host behavior |
| --- | --- | --- |
| child `viewer.ready` | profile and optional page-local region context | Confirm the loaded page instance |
| child `region.selected` | page-local region ID or fallback selection, optional text and state/context_ref | Update reader context; Ask/Notes/Review remain host actions |
| child `state.changed` | page-local selection and JSON display state/context_ref | Track the selected scenario as display context, not source evidence |
| child `reference.requested` | exactly `{reference_id:string}` | Only an enabled current channel may dispatch an opt-in reference; the host verifies the declaration and current source page before authorized resolution |
| host `reference.navigation` | exactly `{enabled:boolean}` | Bound to the current protocol/page/render-instance envelope, monotonic sequence and private channel generation; the loader defaults to disabled and the host enables only for `featureEnabled(capabilities.features,"references")` |
| child `viewer.error` | plain error code/message, optional details context_ref | Show a readable error and recovery action |
| child `region.focused` | page-local `region_id` plus `found`/`focused` booleans | Honest observed result of ONE host-initiated `region.focus` attempt on the current binding: `found` reports a matching document element and `focused` that it actually received focus. A modal host overlay or an inert background makes `focused` false; a logical region without a matching element makes `found` false and never blocks reading. Message delivery alone is not an ack, and this message upgrades no selection, evidence, verification or authority |
| host `region.focus` | page-local region ID | Request focus/highlight within the selected page. Both request entrypoints — the optional host `region` deep-link hash on page ready and the host-owned outline — first focus the frame element itself under the channel's captured guard and only then dispatch; the loader attempts real element focus (adding `tabindex="-1"` only when absent) and answers with `region.focused`. Focus is best-effort: in the native viewer the first programmatic attempt may honestly report `focused=false` before the page has been read, and reading the page with real keyboard input followed by re-selection focused the declared region in the measured runs; the child acknowledgment remains the only success authority and no pointer recovery or cause beyond these measurements is claimed |
| host `theme.set` | named theme and presentation tokens | Update artifact appearance without passing owner/agent or delivery credentials |

The reference callback is absent unless `features.references` is explicitly true.
The loader intercepts only an ordinary primary activation of an opt-in
`a[data-haeryong-reference]` on that enabled channel. Absent/false capabilities,
unmarked links, modifiers, downloads and new-window/named-target activations keep
their existing href behavior. Capability loss sends `reference.navigation` with
`enabled=false`, removes the host callback and discards pending snapshots and
resolutions. Fabricated requests cannot bypass the host gate. The child supplies
no target URL, source-version override or privileged action.

The Reader receives the captured version, page, host context, reload and render
generation, plus a correlated position snapshot. It checks dispatch authority
and the source declaration before resolving. Authored source aliases and unique
Unicode-equivalent spellings are preserved; the host sends its captured current
page and the declared region to the bound resolver, which validates canonical
source identity and placement. Stale navigation, channel replacement
and logout discard the result. Unresolved, unavailable, denied and gone targets
leave the source usable with a local notice. Only a validated host-generated
relative canonical Reader URL can push a target entry. The source URL, position
and host entry context are retained in `history.state` under `safeReturn`
validation and the current library/principal/runtime binding, without credentials.
Each reference pushes one target entry. Back and Forward retain ordinary history
traversal. The host return action pushes one explicit entry at the saved source
URL with its saved host context and position, independently of intervening child
session-history entries. Restoring position also requires that saved context to
match the current entry. A nested reference replaces the immediate return context
without serializing a return chain. Artifact query/fragment and host
`#region` remain independently encoded values.

Within one viewer effect/channel, repeated reports equal to the URL-normalized
initial tuple retain the host's original opaque tuple only until the first
report of any other tuple. After that first different tuple, every report is
recorded exactly as reported, including a later return to the normalized initial
spelling. A reload creates a fresh tracker. No percent decoding is involved.
A hash-only host history entry with absent state retains the live document's
context. A different host route with absent state establishes a new context
before rendering, including an explicit safe connect return.

`ReaderRoute` parses the host region once into a typed intent. The host binds its
selection to the exact version/page/context/reload immediately and queues focus
until that page's explicit channel-ready callback. Hash-only changes use the same
guarded outline focus path, including actual modal close and frame focus before
dispatch. Page navigation clears an old intent. Missing or ambiguous elements
never choose an arbitrary match; failed focus reports an honest notice. Late
acknowledgments must match the selected region and full captured channel identity.
The isolated viewer does not independently read the host hash.

### Large context transfer messages

The automatic loader uses the same sender-bound page channel for large context. All messages retain the envelope's protocol, render-instance, document/version/page and sequence identity. A host-generated or loader-generated `transfer_id` identifies one immutable serialized snapshot within that channel; it is not an author-required ID or a credential. A changed snapshot starts a new transfer. Chunk payload bytes are transferable byte buffers rather than a giant JSON control message. Their offsets and digests refer to the exact UTF-8 serialized JSON/text bytes, not JavaScript string indices. The incremental path can serialize/stage a stable snapshot without requiring one complete string or ArrayBuffer in memory.

For an already materialized snapshot, loader and host may negotiate a simpler transferable-ArrayBuffer fast path with the same sender binding, media type, complete-byte digest and sealed-result semantics. Freeze any optimized envelope only after G-VIEW evidence and reflect it in the shared schema; no new message name is prescribed here. The bounded-memory incremental path remains available without an author-facing size threshold. [Transfer semantics](https://html.spec.whatwg.org/multipage/structured-data.html#structureddeserializewithtransfer) do not establish guaranteed zero-copy across every browser/WebView process boundary; measure the actual target.

| Direction/type | Payload | Receiver rule |
| --- | --- | --- |
| child `context.transfer.begin` | `transfer_id`, `media_type` for JSON or UTF-8 text | Bind one transfer to the current page instance; identical replay returns progress, changed media/context binding conflicts |
| child `context.transfer.chunk` | `transfer_id`, `offset`, `bytes`, `bytes_sha256` | Verify chunk digest and accept contiguous bytes; identical accepted offset/bytes replay, changed bytes or a gap is rejected |
| child `context.transfer.end` | `transfer_id`, `bytes_sha256` of the complete serialized snapshot | Declare end-of-input, verify contiguous bytes and final digest, validate JSON/text and seal; identical completion replay returns the same result |
| child `context.transfer.abort` | `transfer_id` | Stop unadopted transfer work and acknowledge closure; no deletion of an already adopted record |
| host `context.transfer.ack` | `transfer_id`, `next_offset`, `credit_bytes` | Report the contiguous accepted position and current flow-control credit; the loader sends only within that credit |
| host `context.transfer.ready` | `transfer_id`, `context_ref`, `bytes_sha256` | Return the sealed context handle for this page instance; the handle itself grants no access |
| host `context.transfer.error` | `transfer_id`, `code`, `retryable` | Report a typed transfer failure without a successful context reference; recoverable replay begins with the same transfer identity |

Chunk size, queue credit and idle recovery are internal transport controls. They impose no total context-byte, field, string or progressing-transfer deadline. Backpressure pauses production or staging; it does not silently keep a prefix as complete. A chunk acknowledgement describes temporary receiver flow-control state, not a saved note/question or a durable HTTP upload receipt. HTTP upload status owns durable resume/checkpoints; the frame channel needs no second persistent chunk ledger. If a receiver restarts or loses local state, report interruption, reconcile any service-staged bytes through HTTP and reconstruct missing input rather than inventing acknowledged durable bytes.

The trusted host may keep context local until transfer/staging is needed; a `context.transfer.ready` reply requires an actual service-sealed context object. It stages through authorized `purpose=context` transport and automatically generates and preserves the HTTP operation/upload identities for that logical transfer, using its own header credential. The child receives no owner bearer, generic upload proxy or arbitrary target selector. Staging uses the same serialized bytes/digest. A ready `context_ref` echoed by `state.changed` or `region.selected` must belong to the current owner/session/version/page/render binding; possession of another handle cannot import its context. The two sides of that proof are concrete: the trusted host enforces the active Window, the exact renderer origin including its private port and the channel generation before dispatching, and its mandatory verification callback then performs the server's closed fresh-binding proof — one GET carrying the `Haeryong-Context-Binding` header pair, answered by a body-less `304` with the strong ETag and `Haeryong-Context-Verified` marker proving current authorization, the exact originating session, the persisted tuple and the digest in a single transaction, with `412` as the binding rejection — before any ready reply and again before every echo acceptance. The ordinary authorized recovery GET stays session-independent and never emits that marker.

Explicit Save/Ask remains a separate host action and idempotent mutation. Before acknowledging acceptance, its transaction adopts the sealed context and transfers the required lifetime pin to the saved record or job. Replaying the action reuses that adoption. Until then the host retains any local bytes needed to stage it and displays pending state, not Saved. Channel disposal can release only temporary buffers no longer needed by pending staging or actions; durable staging follows the [upload lifecycle](http-api.md) and current persisted pins. An authorized explicit abort/abandonment may make only unadopted, unpinned work eligible for cleanup; neither disposal nor logout proves that a pending or unknown-outcome Save/Ask failed. Recheck adoption and active transfer/job/copy/recovery pins atomically before cleanup, including a navigation racing with Save/Ask; an accepted action wins its required object lifetime. No automatic staging expiry is enabled by default. A lost heartbeat, expired delivery lease, crash or mobile background suspension never by itself proves upload abandonment. Any configured cleanup policy must preserve resumable acknowledged staging and reclaim only proven inactive unreferenced work under its recorded ownership/abandonment rules. It is not a content admission limit or personal-note retention rule.

Ordinary local HTML navigation needs no declared library reference. There is no generic privileged postMessage operation. Review, deletion, settings, publication, source collection, arbitrary authenticated fetch and shell/native calls are not viewer messages. A forged reference does not expand source access. Host-owned controls stay visually and semantically outside the artifact. Reviewing an exact version concerns the complete result directory; reading or focusing one page never marks other pages or the whole version Reviewed.

## Lifecycle and recovery

When access is revoked or a document becomes trash, the host closes the affected renderer and its delivery session and stops new protected retrieval. Handle stream invalidation and current-state resynchronization even if a normal content fetch is now denied. Logout removes the remembered owner bearer for that device, ends associated delivery authority and clears protected host views. A saved note/question keeps its adopted context under the record's own authorization; renderer cleanup must not erase it. Actual browser storage loss follows the reconnect path in [authentication](authentication.md), without claiming that a remembered session can override browser storage policy.

An artifact may hang, allocate more memory than the device can supply, fail to load a dependency or crash its rendering context. Do not promise CPU, memory or process containment, or that a shared WebView can always keep host controls responsive. Provide error/reload/close recovery where available and a documented desktop/app restart path for an unresponsive context. Durable service jobs and saved data survive ordinary UI recovery. A failed page does not corrupt its sibling files or the stored version. Information already displayed or sent to an external service cannot be recalled.

## Focused G-VIEW evidence

The early TASK-001-04 receiver may seal an actual temporary service object to prove exact context transport and channel binding. Its fixture-only HTTP path, in-memory transfer identity and temporary reference do not implement or freeze the production `purpose=context` upload/operation identities, durable resume, adoption or lifetime pins described above. Those remain required at their named production owners; a temporary fixture result must not be labelled Saved or adopted. Both directions of the early page channel still retain the full protocol/binding/sequence envelope and honor advertised flow-control credit.

G-VIEW records `pass` for the bounded [viewer experiment](../testing/viewer-spike.md). Its sole closing list is the entire [TASK-001-04 observable checklist](../tasks/EPIC-001/TASK-001-04.md#observable-completion-and-tests), not every future product behavior in this contract. Required early environments are the pinned macOS ARM64 Wails build, the selected primary browser and an actual agent-operated Aside browser through the private HTTPS path under the [2026-10-15 owner amendment](../decisions.md#owner-amendment-2026-10-15-agent-operated-private-browser-gate). Missing any required proof is blocked. Android Chrome, Safari iOS/iPadOS and the remaining P-11 targets stay in the agreed later release plan; their absence is not an extra early closing criterion or permission to remove them from release scope.

Use the existing spike harness, not a duplicate production application. It proves useful multi-page JavaScript, exact concurrent-version root-relative fetch/module/worker bytes, page/query/fragment navigation, selection-context transfer, delivery authority/lifetime, authored Service Worker and origin-reuse behavior, and focused host/native separation. Include above-former-limit loading and actual range/reconnect behavior without claiming production import/export. Record versions, URLs, site relationship, proxy mapping, native sender checks, storage and tested limitations. No global current pointer, Referer-dependent routing, cross-version fallback or restrictive JavaScript conversion passes.

| Evidence stage | Required claim and explicit non-claim |
| --- | --- |
| TASK-001-04 / G-VIEW | Real renderer and delivery proof on the three early environments. Small fixture receivers may check stale-page context and transient cancellation. A spike without preferred-default, Continue or Notes/Ask UI can pass if all its actual closing assertions pass; it does not claim those product features or durable adoption work. |
| TASK-003-03 and TASK-003-05 | Production reader preference/Continue/page-position behavior, large-context transport and actual Wails integration. Reuse and rerun the renderer fixtures rather than implementing the companion early. |
| EPIC-005 / EPIC-006 | Durable note/Ask adoption, navigation races, provider dispatch and persisted recovery with implemented services. Early in-memory demonstrations do not pass these cases. |
| EPIC-007 / EPIC-010 | Integrated second-device workflows and agreed release-target regressions, including real personal-state behavior, restore invalidation, complete transfers and portability. |

Fake or minimal host resources can test that an artifact cannot invoke management/native operations, but must be labelled fixture resources. Actual restoration, saved notes, source reads and model submission are not G-VIEW prerequisites. Any additional case executed early records only its bounded result. Public hostile-content hosting, same-OS-user containment and exhaustive egress testing remain outside scope; this document claims no executed runtime result.

## Saved note context consumer (TASK-005-02)

The trusted Reader's explicit Save captures its exact version/page/optional region,
selected text and ready context_ref. The loader may include selected_text alongside a
region.selected echo; the context still follows the existing mandatory fresh-binding
proof. The note transaction adopts the sealed bytes before acknowledging Saved.
A navigation racing with Save cannot rebind that captured request or destroy accepted
context. Drafts and pending requests remain distinct; channel disposal is not failure
or abandonment evidence.

Saved current/history context reads use the annotation/revision-scoped
[stream route](http-api.md#anchored-notes-and-revisit-task-005-02), with current record
owner authority and read pins. The shared annotationContextStream operation returns
bytes and metadata across browser/native/Go. It does not call verifyContextFresh or
require the original render instance/session. No context_ref alone grants access;
ordinary /contexts recovery and the body-less ready/echo proof keep their existing rules.

TASK-005-03 binds each renderer delivery to the document's durable trash generation.
A trash→restore cycle cannot reactivate an older handoff, cookie or renew request,
even when no request observed the intervening trash. The shared host closes a denied
renderer after content-free invalidation and checks again on stream reconnect/resync.
Restore permits a fresh authorized renderer session only. Saved Note history/context
ownership survives disposal; pending owner intent never submits automatically.

## Captured Ask and saved history (TASK-006-05)

The shared trusted Reader Ask panel prepares a new draft only through an
explicit host action. It freezes the current version/page/region/query/fragment,
full display context, provider, mode and selected source rows. A later page,
ready event, state.changed/region.selected message or default change cannot
submit or retarget it. Explicit Submit stages complete text/context and admits
one original K. New drafts read fresh remembered settings and approved mappings;
old drafts and uncertain journals keep their saved scope. Provider/disclosure
availability is stated separately from feature support and unobserved account
readiness. No owner credential or generic authenticated proxy is exposed to the
artifact frame.

Saved history streams full question, display context and answer bodies and keeps
final, partial and error states separate. Source citations show exact identity,
location/hash, producing-attempt observation or separate posthoc verification,
current availability and limitations. Normal stream invalidation refreshes saved
views and clears denied protected data without deleting a local captured draft,
original key/context or automatically resubmitting it. Accepted job actions are
bound to that same captured request; recovery uses the shared receipt-first
per-decision runtime journal.

The closed native operations are questionStart
`{version_id,operation_id,request}`, questionList `{version_id,cursor?}`,
questionGet/questionTextStream/questionContextStream `{question_id}`,
questionAnswers `{question_id,cursor?}`, and answerGet/answerBodyStream
`{answer_id}`. Unknown fields/identities fail before HTTP. Streams reuse the
existing named stream pull/close protocol, exact digest/size descriptor and
Go-held credential with current attachment/daemon/record guards before each
pull. These operations are neither arbitrary URLs nor filesystem selectors.
Browser and native clients share the same captured request/history semantics;
actual rendered and native-platform proof remains separately scoped evidence.

## Supported private browser construction (TASK-007-01)

Production bootstrap adds delivery `private_renderer_origin` and construction
`private_https_renderer_origin` for a configured,
version-bound HTTPS origin on the trusted external hostname with its own
content-only loopback upstream. Distinct ports retain ordinary relative and
root-relative pages, scripts, styles, modules and workers from each exact
immutable version. The trusted parent, remote delivery origin and sticky local
binding are separate. Remote-first allocation claims its configured upstream;
external aliases and local tuple ownership remain permanently reserved through
restart and mapping changes. An unmapped or unsupported selection explicitly
retains attachment delivery rather than constructing a local renderer.

The local-only native Reader facade does not consume this browser construction:
it masks remote renderer features and refuses Open/renew before dispatch, while
local companion-origin handoff remains supported. [Private ingress evidence](../testing/private-ingress.md)
records actual Chrome/Serve web scope. It does not replace historical G-VIEW
results or establish Wails, mobile, Service Worker replacement or Stage A proof.

## Registered external shell (TASK-014-03)

The external handoff consumes its one-use offer only from the registered
origin captured by Open. Its HTML response declares that shell as its only
frame ancestor. Authored HTML uses `frame-ancestors 'self' <shell-origin>` so
same-version nested renderer frames can run under that shell. Each delivery
binds a narrow HttpOnly cookie to its version and renderer origin. Different
parents can consume the same version in separate browser contexts. A browser
cookie jar with an active external delivery cannot redeem a different
parent's offer for that version. A new authorized handoff can replace known
ended or expired slots.

An unambiguous external top-level navigation targets the session's registered
Reader route. The redirect document retains the browser-owned `page`,
`page_query` and `page_fragment` encoding. Ambiguous or ended selection
returns inert plain-text `403`. The renderer does not promote an authored
query or fragment to a management parameter. Shell credentials are never
put in authored payloads or the Reader message channel.

Remote external shells use an exact per-version HTTPS mapping on the same
normalized hostname at a different origin. Missing and unsupported mappings
preserve the attachment path and return `503 FEATURE_NOT_READY` with
`renderer_remote_ingress` before reservation. The external path does not
require enabling Haeryong remote management. The existing `SameSite=Strict`
cookie remains in use. Another host-only cookie on the same HTTPS hostname
does not authorize renderer content. Handoff, retrieval and stream guards
recheck the current registered origin, scope and template together with
version lifecycle and authority. External requests do not extend the lease.
Each write is bounded by the earlier of five seconds and the lease deadline.

## Single-port response-enforced opaque-sandbox delivery (TASK-017-01)

Under [ADR-006](../adr/ADR-006.md#single-port-response-enforced-opaque-sandbox-amendment-2026-12-16)
and the [2026-12-16 owner execution direction](../decisions.md#owner-execution-direction-2026-12-16-epic-017-pre-freeze-probe-ratification-w1n1-and-local-verified-execution-scope),
`render_bootstrap.delivery` adds `single_port_opaque_sandbox`. Published versions
render at `/r/{session_token}/...` and unpublished drafts render at
`/rd/{session_token}/...` on the single configured port without per-version
`renderer_mappings` or `renderer_pool` bindings.

### Dual sandbox enforcement, top-level deflection, and D-08/W1 trade-offs

- **Dual enforcement:** Every rendered iframe sets
  `<iframe sandbox="allow-scripts allow-forms allow-popups">` (explicitly omitting
  `allow-same-origin` and `allow-popups-to-escape-sandbox`), and every `/r/` and
  `/rd/` HTTP response (across HTML, SVG, XHTML, XML, and all executable formats)
  emits:
  `Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self' <registered-gul-origins>`
  (adding frozen local Companion `http://127.0.0.1:9271` **exclusively** for local
  Companion-bound render sessions, never remote or non-Companion sessions; port
  `9271` is permanently forbidden as `network.listener.port` or `--port` so
  `'self'` never collides with the Companion origin — **amended `TASK-015-03`:**
  Companion framing/handoff is retired and unconditionally returns `403`,
  `http://127.0.0.1:9271` is never emitted in `frame-ancestors`, and port `9271`
  remains permanently reserved),
  `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`,
  `Referrer-Policy: no-referrer`, and scoped read-only
  `Access-Control-Allow-Origin: *` for opaque-origin relative ES module and `fetch`
  subresources.
- **Single-port `Open` (`201`) and `Renew` (`200`) wire responses:** `Open`
  returns `201` with `{session_id, delivery: "single_port_opaque_sandbox", content_base_url, entry_url, expires_at, renew_url, close_url}`
  (where `content_base_url` is `/r/{session_token}/` or `/rd/{session_token}/`;
  no delivery cookie, no form-POST handoff). `Renew` returns `200` extending
  `expires_at` on the existing `session_id` without minting or returning a new
  `session_token`. Durable operation receipts and same-key `Open` replays store
  and return only non-secret session metadata (`session_id`, `state`,
  `expires_at`) and never re-emit raw `session_token`.
- **Top-level deflection:** Direct top-level browser navigation to `/r/` or `/rd/`
  is deflected safely (non-executable response or credential-free logical Reader
  route redirect) and never executes authored bytes as an interactive top-level
  management-origin document.
- **Gul single-gateway `/r/` and `/rd/` boundary (`network.remote_enabled: false`):**
  Both published `/r/{session_token}/...` and draft `/rd/{session_token}/...`
  capability deliveries are remote-eligible for registered remote Gul
  `shell_origins` while Haeryong runs local-only (`network.remote_enabled: false`,
  omitting `render_origin`). Carried `Cookie` and `Authorization` headers grant
  zero authority on `/r/`, `/rd/`, and `/__haeryong/loader.js` while dual
  `CSP: sandbox`, `frame-ancestors`, and top-level deflection hold.
- **Accepted D-08 trade-offs (W1):** Authored result directories use relative `./`
  URLs (matching `use-haeryong`) rather than root-relative `/assets/...`, in-iframe
  `localStorage`/`IndexedDB` is unavailable, and direct-URL
  `new Worker('./...')` plus Module Workers are unsupported under opaque `null`
  origin (ratified W1; Classic `Blob` Worker via `fetch` + `URL.createObjectURL` +
  `importScripts(absUrl)` remains supported).

### `ViewerChannel` null-origin security

- **Separated outbound target vs. inbound verification:** Because the sandboxed
  opaque frame executes at origin `"null"`, the trusted parent transfers the
  `MessageChannel` port to `iframe.contentWindow` using an explicit initial
  outbound handshake target while enforcing strict inbound verification of **both**
  `event.origin === "null"` **and** `event.source === iframe.contentWindow`.
- **Multi-factor channel binding:** Every channel binds the registered parent
  origin, active `render_session_id`, exact canonical logical `page_path` (plus
  version/draft identity), one-time cryptographic handshake token/nonce, and
  monotonic document/channel generation.
- **Immediate invalidation and rejection:** Navigation, reload, session close,
  revocation, or unmount immediately invalidates the prior channel and generation.
  Late bootstrap handshakes, stale-generation messages, and messages originating
  from nested/sub-frames (`event.source !== iframe.contentWindow`) are dropped and
  never mutate host state.
- **Management API closure:** `/api/v1/*` rejects `Origin: null` unconditionally;
  opaque frames hold zero access to owner bearers, cookies, `parent.document`, or
  management routes.

### `/__haeryong/loader.js`, logical-path separation, N1 nested hydration, and new-tab opening

- **Loader serving and derivative injection:** `/__haeryong/loader.js` is served
  on the single port (`Cache-Control: no-store`, `X-Content-Type-Options: nosniff`,
  `Access-Control-Allow-Origin: *`) and injected into streamed HTML derivatives
  (`derivative.go`) without mutating stored immutable version/draft bytes.
- **Strict physical-vs-logical `page_path` separation:** Physical capability URLs
  (`/r/{session_token}/{encoded_path}` and `/rd/{session_token}/{encoded_path}`)
  are strictly separated from logical result-directory `page_path`, preserving
  UTF-8 characters, spaces, percent-encoding, query strings, fragments, `<base>`,
  and nested relative paths. Capability tokens are stripped from Copy link,
  new-window links, browser history, reading positions, page positions, saved
  context, and diagnostics/logs.
- **N1 nested relative `<iframe src="./...">` hydration:** To keep strict HTTP
  `frame-ancestors` on 100% of `/r/` and `/rd/` responses while supporting nested
  same-document embeds (such as `stack-diagram` `<iframe src="./diagrams/...">`),
  `derivative.go` / `/__haeryong/loader.js` transparently hydrate same-document
  relative nested iframes via `fetch` + `<base href="...">` + `srcdoc`, preserving
  opaque `null` origin isolation and relative ES module/`fetch` execution inside
  the nested frame.
- **Trusted-parent-initiated new-tab logical Reader opening:** In-result new-tab
  activations (`target="_blank"`, `Ctrl/Cmd+Click`, middle-click) targeting a
  logical page inside the result directory emit a validated `ViewerChannel` intent
  carrying only logical `(page_path, page_query, page_fragment)` (zero capability
  token). The **trusted parent shell** constructs and opens the credential-free
  logical Reader URL in a new unsandboxed tab with normal owner authentication,
  eliminating iframe-side `window.open()` for Reader tabs while keeping
  `allow-popups-to-escape-sandbox` omitted.

### Five-case `RenderSessionLease` `Idempotency-Key` contract

1. **Confirmed server Open non-acceptance** (server returns a definitive JSON error
   such as `400`, `401`, `403`, `404`, `410`, `412`, or `503` without establishing
   a session): discard the stored Open `Idempotency-Key` immediately so the next
   attempt allocates a fresh key without causing `409 OPERATION_CONFLICT`.
2. **Uncertain transport outcome** (network disconnect, timeout, lost initial
   `201` response, or non-JSON proxy error): retain the stored `Idempotency-Key`
   and query `GET /api/v1/operations/{operation_id}` (or same-key replay) to
   determine whether `Open` succeeded. Because server receipts store only a
   token hash and never re-emit raw `session_token`, if an existing `session_id`
   is discovered without the raw token, retire that unreachable `session_id` via
   Close (`POST /api/v1/versions/{id}/render-sessions/{session_id}/close` or
   `DELETE /api/v1/drafts/{id}/render-sessions/{session_id}`), discard the
   retired key only after confirmed Close or confirmed unavailability
   (`404`/`410`), and open a fresh session with a new `Idempotency-Key`.
3. **`409 OPERATION_RECONCILIATION_REQUIRED`:** retain the `Idempotency-Key` and
   query `GET /api/v1/operations/{operation_id}` for the existing operation; if
   an unreachable `session_id` is present without a raw `session_token`, apply
   the same Close-then-discard-then-fresh-Open recovery from case 2 rather than
   blind-discarding or duplicate-opening.
4. **Open succeeded, initial Renew failed:** execute existing Close retirement
   (`POST .../close` or `DELETE .../render-sessions/{session_id}`) so the newly
   opened server lease is retired cleanly.
5. **No capability-token reactivation:** expired, closed, or revoked capability
   tokens are never reactivated across daemon restart, session/authority loss,
   Trash/Restore, or application-managed restore; recovery always performs a fresh
   authorized Open.
