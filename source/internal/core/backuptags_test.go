package core

import "testing"

func TestBackupTagsAreValidatedAndTidied(t *testing.T) {
	dc := NewDaemonConfig()
	dc.Settings.BackupTags = []string{" backup ", "Nightly", "backup", ""}
	if err := dc.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := dc.Settings.BackupTags; len(got) != 2 || got[0] != "backup" || got[1] != "Nightly" {
		t.Fatalf("tags: %q", got)
	}
	dc.Settings.BackupTags = []string{"two words"}
	if dc.Validate() == nil {
		t.Fatal("a tag with a space was accepted")
	}
}
