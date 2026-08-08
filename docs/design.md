# Design

## The problem

SimpleLogin exposes contacts only per alias (`GET /api/aliases/:id/contacts`),
never across the account. Finding the reverse alias for a person therefore
means remembering which alias holds them. SimpleLogin support confirmed there
is no contact search, and the request has been open since 2023
([app#2426](https://github.com/simple-login/app/discussions/2426),
[app#1819](https://github.com/simple-login/app/discussions/1819)).

Reverse aliases are not derivable either: `generate_reply_email` appends 20-50
random characters, or a random suffix after a mangled sender when
`include_sender_in_reverse_alias` is on. There is nothing to compute, only
something to look up.

## Why Proton contacts

Proton Mail's recipient field is the place the lookup is actually needed, and it
already searches Proton Contacts on both web and Android. Writing the reverse
aliases there means no new surface to consult: the answer appears where the
question is asked.

## Card shape

One Proton contact per (contact, alias) pair. Single address, the reverse
alias. The real address lives in the display name, where autocomplete matches it
but no composer can send to it.

```
FN     Bob Smith (bob@example.com · via shop@alias.dom)
EMAIL  bob_at_example_com_a8f3k@simplelogin.co
UID    slpc:<simplelogin-contact-id>
```

The card is a single signed cleartext card. Proton derives the contact emails it
autocompletes from cards the server can read, so an encrypted-only address would
never surface. This means Proton can see the reverse alias, the display name and
therefore the pairing — no new disclosure, since Proton owns SimpleLogin and
both sides of the mapping already.

`UID` marks the cards this tool owns. Anything else in the address book is never
touched, and a lost state file is recovered by reading the UIDs back.

## One write path

Minting a reverse alias for a stranger and syncing the whole account are the
same write: same SimpleLogin call, same card, same keyring. `engine.Sync` is
the bulk pass, `engine.ReverseAlias` the single one. Sync also reconciles
contacts created elsewhere — the SimpleLogin dashboard, or SimpleLogin's own
automatic contact creation when someone first mails an alias — and deletes cards
whose contact disappeared, since their reverse alias no longer routes anywhere.

## Front ends

Neither Proton client can be extended mid-compose, so the reverse alias is
produced outside the field and injected back.

**Android.** Proton's composer keeps what you type in a Compose `BasicTextField`
and converts it to a chip only on `[\n\r;,\t]` or focus loss
(`ChipsListState.ChipsCreationRegex`, `ComposerChipsListField.kt`), so a
half-typed address is ordinary selectable text. An `ACTION_PROCESS_TEXT`
activity can therefore replace the selection in place. This needs the host app
on `androidx.compose.foundation` 1.9.0+, where `ProcessTextKey` added
third-party actions to the Compose selection toolbar (b/252853717); Proton's app
pins 1.9.3. Clipboard mode is the fallback if the field turns out not to offer
the action.

Two entry points, because one default alias for everyone would defeat aliasing:

- an instant action using the configured default alias,
- a picker that filters existing aliases as you type, and offers to create
  `<what-you-typed>@nwo.pm` when nothing matches.

**Web.** A content script on `mail.proton.me` with the same two commands.

## Deliberate omissions

**No alias guessing.** No "remember the last alias used for this domain". A
heuristic that silently reuses the alias given to one `@gmail.com` person for an
unrelated one links two identities the system exists to keep apart. Selection
stays explicit: default, or pick.

**No unattended re-login.** Only the refresh token and the mailbox password are
stored, so a revoked session stops the run and reports. Storing the account
password and a TOTP seed would make the service able to mint sessions forever,
which is a far larger thing to lose than a sync.
