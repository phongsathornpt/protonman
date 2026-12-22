package sshconnection

import "testing"

func TestNormalizeProfileDefaultsAndValidation(t *testing.T) {
	profile, err := NormalizeProfile(Profile{
		ID: "staging-frontend", Name: "staging-frontend", Host: "staging.example.com",
		User: "ubuntu", AuthMethod: AuthAgent, RemoteWorkspace: "/srv/app/../app/design-review/",
	})
	if err != nil {
		t.Fatal(err)
	}
	if profile.Port != DefaultPort || profile.RemoteWorkspace != "/srv/app/design-review" {
		t.Fatalf("normalized profile = %#v", profile)
	}
	if profile.Target() != "ubuntu@staging.example.com:22" {
		t.Fatalf("target = %q", profile.Target())
	}
	if _, err := NormalizeProfile(Profile{ID: "p", Name: "p", Host: "h", User: "u", AuthMethod: AuthKey, RemoteWorkspace: "/srv"}); err == nil {
		t.Fatal("key auth without private key path must fail")
	}
	if _, err := NormalizeProfile(Profile{ID: "p", Name: "p", Host: "h", User: "u", AuthMethod: AuthPassword, RemoteWorkspace: "relative"}); err == nil {
		t.Fatal("relative remote workspace must fail")
	}
	if _, err := NormalizeProfile(Profile{ID: "p", Name: "p", Host: "bad host", User: "u", AuthMethod: AuthPassword, RemoteWorkspace: "/srv"}); err == nil {
		t.Fatal("host with whitespace must fail")
	}
	for _, invalid := range []Profile{
		{ID: "p\x00id", Name: "p", Host: "h", User: "u", AuthMethod: AuthPassword, RemoteWorkspace: "/srv"},
		{ID: "p", Name: "p\nname", Host: "h", User: "u", AuthMethod: AuthPassword, RemoteWorkspace: "/srv"},
		{ID: "p", Name: "p", Host: "h\x7f", User: "u", AuthMethod: AuthPassword, RemoteWorkspace: "/srv"},
		{ID: "p", Name: "p", Host: "h", User: "u\x00", AuthMethod: AuthPassword, RemoteWorkspace: "/srv"},
		{ID: "p", Name: "p", Host: "h", User: "u", AuthMethod: AuthKey, PrivateKeyPath: "/tmp/id\x00", RemoteWorkspace: "/srv"},
		{ID: "p", Name: "p", Host: "h", User: "u", AuthMethod: AuthPassword, RemoteWorkspace: "/srv\napp"},
	} {
		if _, err := NormalizeProfile(invalid); err == nil {
			t.Fatalf("expected control char rejection for %#v", invalid)
		}
	}
}

func TestNormalizeProfilesRejectsDuplicates(t *testing.T) {
	profile := Profile{ID: "p1", Name: "P", Host: "host", User: "u", AuthMethod: AuthPassword, RemoteWorkspace: "/srv"}
	if _, err := NormalizeProfiles([]Profile{profile, profile}); err == nil {
		t.Fatal("expected duplicate id error")
	}
	list, err := NormalizeProfiles([]Profile{profile})
	if err != nil || len(list) != 1 {
		t.Fatalf("profiles = %#v err=%v", list, err)
	}
}
