# Contact details on the login screen

Status: approved. Date: 2026-12-24.

## Intent

Asset tags carry QR codes that link to Homebox. Someone who finds a lost item and
scans its tag lands on the login screen. A collection owner can put a message and
contact details there so the finder can return the item.

## Goals

- A collection owner sets a message and contact details in Collection → Settings.
- A logged-out visitor who followed an item, location or asset link sees them.
- Off until filled in.

## Non-goals

- Per-item messages, a "report found" form, translations beyond English.

## Approaches

| Approach | Trade-off |
|---|---|
| Per collection, set in the app (**chosen**) | Editable in the UI, correct with several users. Needs a migration and a public endpoint. |
| Instance-wide, environment variables | Much smaller, but not editable in the app and shared by everyone. |
| Instance-wide, set in the app | Needs an admin role that does not exist; without one any user could rewrite the login screen. |

## Behaviour

- Two plain-text fields on the collection: message (1,000 characters) and contact
  details (500). Only the owner can change them. Updates that omit them leave
  them alone.
- `GET /api/v1/public/contact?entity=<uuid>` or `?assetId=<id>` is unauthenticated
  and rate limited. It returns only those two fields, and empty values in demo
  mode.
- Which collection answers:
  1. If the instance has one collection, that one.
  2. Otherwise an item or location ID resolves to its owning collection.
  3. An asset ID resolves only if it exists in exactly one collection.
  4. Otherwise nothing.
- The login screen shows a card above the form. Text keeps line breaks and is
  never turned into links.
- When there is something to show, OIDC auto-redirect is skipped and the sign-in
  button stays.
