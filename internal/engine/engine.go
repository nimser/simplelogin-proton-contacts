// Package engine holds the one write path shared by every front end: turn a
// SimpleLogin contact into a Proton contact card.
//
// Creating a reverse alias for a stranger and syncing the whole account are the
// same operation at different scales, so they run through the same code.
package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/nimser/simplelogin-proton-contacts/internal/protonx"
	"github.com/nimser/simplelogin-proton-contacts/internal/sl"
	"github.com/nimser/simplelogin-proton-contacts/internal/store"
)

type Engine struct {
	SL    *sl.Client
	PX    *protonx.Client
	Store *store.Store
}

type Result struct {
	Alias        string `json:"alias"`
	Contact      string `json:"contact"`
	ReverseAlias string `json:"reverse_alias"`
	Existed      bool   `json:"existed"`
}

// ReverseAlias creates (or finds) the reverse alias for contactEmail on
// aliasEmail and writes the Proton card, so the contact is in autocomplete on
// every device from then on.
func (e *Engine) ReverseAlias(ctx context.Context, aliasEmail, contactEmail string) (Result, error) {
	alias, err := e.findAlias(ctx, aliasEmail)
	if err != nil {
		return Result{}, err
	}

	contact, err := e.SL.CreateContact(ctx, alias.ID, contactEmail)
	if err != nil {
		return Result{}, err
	}

	if err := e.writeCard(ctx, alias, contact); err != nil {
		return Result{}, err
	}

	return Result{
		Alias:        alias.Email,
		Contact:      contact.Email,
		ReverseAlias: contact.Address(),
		Existed:      contact.Existed,
	}, nil
}

// SyncStats reports what a Sync changed.
type SyncStats struct {
	Aliases  int `json:"aliases"`
	Contacts int `json:"contacts"`
	Created  int `json:"created"`
	Updated  int `json:"updated"`
	Deleted  int `json:"deleted"`
}

// Sync reconciles every SimpleLogin contact into Proton. It is the backfill for
// contacts created outside this tool: from the SimpleLogin dashboard, or
// automatically when someone first mails an alias.
func (e *Engine) Sync(ctx context.Context) (SyncStats, error) {
	var stats SyncStats

	aliases, err := e.SL.Aliases(ctx)
	if err != nil {
		return stats, err
	}
	stats.Aliases = len(aliases)

	known, err := e.Store.All(ctx)
	if err != nil {
		return stats, err
	}

	seen := map[int64]bool{}
	for _, alias := range aliases {
		contacts, err := e.SL.Contacts(ctx, alias.ID)
		if err != nil {
			return stats, err
		}
		stats.Contacts += len(contacts)

		for _, contact := range contacts {
			seen[contact.ID] = true

			in := cardInput(alias, contact)
			if prev, ok := known[contact.ID]; ok && prev.Fingerprint == in.Fingerprint() {
				continue
			} else if ok {
				stats.Updated++
			} else {
				stats.Created++
			}

			if err := e.writeCard(ctx, alias, contact); err != nil {
				return stats, err
			}
		}
	}

	// A contact deleted in SimpleLogin leaves a card pointing at a reverse
	// alias that no longer routes anywhere: remove it rather than let it rot.
	for id, card := range known {
		if seen[id] {
			continue
		}
		if err := e.PX.Delete(ctx, card.ProtonID); err != nil {
			return stats, err
		}
		if err := e.Store.Delete(ctx, id); err != nil {
			return stats, err
		}
		stats.Deleted++
	}

	return stats, nil
}

// Aliases returns the alias list the pickers show.
func (e *Engine) Aliases(ctx context.Context) ([]sl.Alias, error) {
	return e.SL.Aliases(ctx)
}

// CreateAlias makes a new alias from a prefix, on the suffix whose domain
// matches domain (empty means the first suffix offered).
func (e *Engine) CreateAlias(ctx context.Context, prefix, domain, note string) (sl.Alias, error) {
	opts, err := e.SL.AliasOptions(ctx)
	if err != nil {
		return sl.Alias{}, err
	}
	if !opts.CanCreate {
		return sl.Alias{}, fmt.Errorf("simplelogin: account cannot create more aliases")
	}

	for _, suffix := range opts.Suffixes {
		if domain != "" && !strings.HasSuffix(suffix.Suffix, "@"+domain) {
			continue
		}
		return e.SL.CreateAlias(ctx, prefix, suffix.SignedSuffix, note)
	}
	return sl.Alias{}, fmt.Errorf("simplelogin: no alias suffix for domain %q", domain)
}

func (e *Engine) writeCard(ctx context.Context, alias sl.Alias, contact sl.Contact) error {
	in := cardInput(alias, contact)

	protonID := ""
	if prev, ok, err := e.Store.Get(ctx, contact.ID); err != nil {
		return err
	} else if ok {
		protonID = prev.ProtonID
	} else if owned, err := e.PX.Owned(ctx); err == nil {
		// Adopt a card from an earlier run whose state file is gone.
		protonID = owned[contact.ID]
	}

	protonID, err := e.PX.Upsert(ctx, protonID, in)
	if err != nil {
		return err
	}

	return e.Store.Put(ctx, store.Card{
		SLContactID:  contact.ID,
		Alias:        alias.Email,
		ContactEmail: contact.Email,
		ReverseAlias: contact.Address(),
		ProtonID:     protonID,
		Fingerprint:  in.Fingerprint(),
	})
}

func (e *Engine) findAlias(ctx context.Context, email string) (sl.Alias, error) {
	if email == "" {
		return sl.Alias{}, fmt.Errorf("no alias given")
	}
	aliases, err := e.SL.Aliases(ctx)
	if err != nil {
		return sl.Alias{}, err
	}
	for _, alias := range aliases {
		if strings.EqualFold(alias.Email, email) {
			return alias, nil
		}
	}
	return sl.Alias{}, fmt.Errorf("no such alias: %s", email)
}

func cardInput(alias sl.Alias, contact sl.Contact) protonx.CardInput {
	return protonx.CardInput{
		SLContactID:  contact.ID,
		Label:        label(contact, alias),
		ReverseAlias: contact.Address(),
	}
}

// label is what the user types against in recipient autocomplete: the real
// address, plus the alias it goes out as, so the right card is obvious when a
// person is reachable through several aliases.
func label(contact sl.Contact, alias sl.Alias) string {
	if name := contactName(contact); name != "" {
		return fmt.Sprintf("%s (%s \u00b7 via %s)", name, contact.Email, alias.Email)
	}
	return fmt.Sprintf("%s \u00b7 via %s", contact.Email, alias.Email)
}

// contactName digs the display name out of the reverse alias, which SimpleLogin
// formats as `First Last | email at example.com <reverse@alias>`.
func contactName(contact sl.Contact) string {
	display := contact.ReverseAlias
	if i := strings.LastIndex(display, "<"); i >= 0 {
		display = display[:i]
	}
	display = strings.TrimSpace(strings.Trim(strings.TrimSpace(display), `"`))

	name, _, found := strings.Cut(display, "|")
	if !found {
		return ""
	}
	return strings.TrimSpace(name)
}
