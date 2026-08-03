package privacy

import "testing"

func TestForMode(t *testing.T) {
	open := ForMode(AdminOpen)
	if !open.MayDecryptData() {
		t.Fatal("admin_open should read data")
	}
	blind := ForMode(AdminBlind)
	if blind.MayDecryptData() {
		t.Fatal("admin_blind must not read data by default")
	}
	if !blind.RequiresGrant() {
		t.Fatal("admin_blind requires grant path")
	}
}
