package protonx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	proton "github.com/ProtonMail/go-proton-api"
	"github.com/emersion/go-vcard"
)

// UIDPrefix marks the cards this tool owns, so a sync never touches a contact
// card written by hand in Proton.
const UIDPrefix = "slpc:"

// CardInput is one Proton contact standing for one SimpleLogin reverse alias.
//
// Label is what Proton shows and, more importantly, what recipient
// autocomplete matches on, so it carries the real address the user thinks in.
// The card holds no address other than the reverse alias, which is why picking
// this contact cannot leak the real one.
type CardInput struct {
	SLContactID  int64
	Label        string
	ReverseAlias string
}

func (in CardInput) UID() string {
	return fmt.Sprintf("%s%d", UIDPrefix, in.SLContactID)
}

// Fingerprint identifies the card contents, letting a sync skip unchanged ones.
func (in CardInput) Fingerprint() string {
	sum := sha256.Sum256([]byte(in.UID() + "\x00" + in.Label + "\x00" + in.ReverseAlias))
	return hex.EncodeToString(sum[:])
}

// Upsert writes the card and returns its Proton contact id. An empty protonID
// creates; anything else updates in place, keeping the id stable across syncs.
func (c *Client) Upsert(ctx context.Context, protonID string, in CardInput) (string, error) {
	cards, err := c.buildCards(in)
	if err != nil {
		return "", err
	}

	if protonID != "" {
		contact, err := c.API.UpdateContact(ctx, protonID, proton.UpdateContactReq{Cards: cards})
		if err != nil {
			return "", fmt.Errorf("update contact %s: %w", protonID, err)
		}
		return contact.ID, nil
	}

	res, err := c.API.CreateContacts(ctx, proton.CreateContactsReq{
		Contacts:  []proton.ContactCards{{Cards: cards}},
		Overwrite: 0,
		Labels:    0,
	})
	if err != nil {
		return "", fmt.Errorf("create contact: %w", err)
	}
	if len(res) != 1 {
		return "", fmt.Errorf("create contact: expected 1 response, got %d", len(res))
	}
	if res[0].Response.Code != proton.SuccessCode {
		return "", fmt.Errorf("create contact: %d: %s", res[0].Response.Code, res[0].Response.Message)
	}
	return res[0].Response.Contact.ID, nil
}

func (c *Client) Delete(ctx context.Context, protonIDs ...string) error {
	if len(protonIDs) == 0 {
		return nil
	}
	return c.API.DeleteContacts(ctx, proton.DeleteContactsReq{IDs: protonIDs})
}

// Owned lists the Proton contacts this tool wrote, keyed by SimpleLogin contact
// id. It is what lets a fresh checkout adopt cards created by an earlier run.
func (c *Client) Owned(ctx context.Context) (map[int64]string, error) {
	contacts, err := c.API.GetAllContacts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list contacts: %w", err)
	}

	out := map[int64]string{}
	for _, contact := range contacts {
		var id int64
		if _, err := fmt.Sscanf(contact.UID, UIDPrefix+"%d", &id); err != nil {
			continue
		}
		out[id] = contact.ID
	}
	return out, nil
}

// buildCards produces a single signed cleartext card. The address has to stay
// readable by the server: recipient autocomplete matches against the contact
// emails the API parses out, and it cannot parse what it cannot read.
func (c *Client) buildCards(in CardInput) (proton.Cards, error) {
	card, err := proton.NewCard(c.Keyring, proton.CardTypeSigned)
	if err != nil {
		return nil, err
	}

	fields := []struct {
		key   string
		value *vcard.Field
	}{
		{vcard.FieldUID, &vcard.Field{Value: in.UID()}},
		{vcard.FieldFormattedName, &vcard.Field{Value: in.Label}},
		{vcard.FieldEmail, &vcard.Field{
			Value:  in.ReverseAlias,
			Group:  "item1",
			Params: vcard.Params{vcard.ParamType: {"internet"}, vcard.ParamPreferred: {"1"}},
		}},
	}
	for _, f := range fields {
		if err := card.Set(c.Keyring, f.key, f.value); err != nil {
			return nil, fmt.Errorf("set %s: %w", f.key, err)
		}
	}

	return proton.Cards{card}, nil
}
