package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestPutIsIdempotentPerContact(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	card := Card{SLContactID: 1, Alias: "a@x.io", ContactEmail: "b@y.io", ReverseAlias: "r@sl.co", ProtonID: "P1", Fingerprint: "f1"}
	if err := st.Put(ctx, card); err != nil {
		t.Fatal(err)
	}

	card.Fingerprint = "f2"
	if err := st.Put(ctx, card); err != nil {
		t.Fatal(err)
	}

	all, err := st.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("got %d rows, want 1", len(all))
	}
	if all[1].Fingerprint != "f2" || all[1].ProtonID != "P1" {
		t.Fatalf("row = %+v", all[1])
	}
}

func TestGetMissingReportsAbsence(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, ok, err := st.Get(context.Background(), 99); err != nil || ok {
		t.Fatalf("Get() = ok %v, err %v", ok, err)
	}
}
