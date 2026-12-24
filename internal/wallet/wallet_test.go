package wallet

import "testing"

func TestAddressFromPublicDeterministic(t *testing.T) {
	pub := "e5898bd76385efb814c0905250487175f4f02873f3e89104b5fa0f41ff81cb57"
	a := AddressFromPublic(pub)
	if a != AddressFromPublic(pub) {
		t.Fatal("address should be deterministic")
	}
	if !IsValidAddress(a) {
		t.Fatalf("address should be valid: %s", a)
	}
	if len(a) != 43 {
		t.Fatalf("address length should be 43 (df1 + 40 hex), got %d", len(a))
	}
}

func TestNewAccountAndLookup(t *testing.T) {
	w := New()
	acc, err := w.NewAccount("primary")
	if err != nil {
		t.Fatalf("new account: %v", err)
	}
	if acc.Address == "" || acc.Public == "" || acc.Private == "" {
		t.Fatal("account fields should be populated")
	}
	if got, ok := w.ByAddress(acc.Address); !ok || got.Public != acc.Public {
		t.Fatal("ByAddress should find the account")
	}
	if got, ok := w.ByPublic(acc.Public); !ok || got.Address != acc.Address {
		t.Fatal("ByPublic should find the account")
	}
}

func TestImportRejectsDuplicate(t *testing.T) {
	w := New()
	acc, _ := w.NewAccount("a")
	if _, err := w.Import("b", acc.Private); err == nil {
		t.Fatal("expected duplicate import error")
	}
}
