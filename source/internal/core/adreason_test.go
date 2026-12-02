package core

import "testing"

// Active Directory's reason for refusing a bind is said in words.
func TestADBindReason(t *testing.T) {
	for diag, want := range map[string]string{
		"80090308: LdapErr: DSID-0C0903A9, comment: AcceptSecurityContext error, data 532, v1db1": ": the password has expired: change it, then sign in",
		"80090308: LdapErr: DSID-0C09044E, comment: AcceptSecurityContext error, data 52e, v4563": ": wrong user name or password",
		"80090308: LdapErr: DSID-0C09044E, comment: AcceptSecurityContext error, data 775, v4563": ": the account is locked out",
		"invalid credentials": "",
		"data 999, v1":        "",
	} {
		if got := adBindReason(diag); got != want {
			t.Errorf("%q: %q, want %q", diag, got, want)
		}
	}
}
