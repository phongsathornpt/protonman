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

func TestNormalizeConfigProfileAndTransportEqual(t *testing.T) {
	cfgProfile, err := NormalizeProfile(Profile{
		ID: "prod-box", Name: "Production", AuthMethod: AuthConfig, ConfigHost: "prod-alias",
		RemoteWorkspace: "/srv/app/",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfgProfile.ConfigHost != "prod-alias" || cfgProfile.Host != "prod-alias" || cfgProfile.Port != 0 || cfgProfile.User != "" {
		t.Fatalf("normalized config profile = %#v", cfgProfile)
	}
	if cfgProfile.Target() != "prod-alias" {
		t.Fatalf("Target = %q, want prod-alias", cfgProfile.Target())
	}
	if _, err := NormalizeProfile(Profile{ID: "bad", Name: "Bad", AuthMethod: AuthConfig, RemoteWorkspace: "/srv"}); err == nil {
		t.Fatal("config profile without alias must fail")
	}
	renamed := cfgProfile
	renamed.Name = "Production EU"
	if !TransportEqual(cfgProfile, renamed) {
		t.Fatal("rename-only change should keep TransportEqual true")
	}
	retargeted := cfgProfile
	retargeted.ConfigHost = "staging-alias"
	if TransportEqual(cfgProfile, retargeted) {
		t.Fatal("ConfigHost change should make TransportEqual false")
	}
	// Explicit IPv6 formatting still works for manual profiles.
	manual := Profile{Host: "::1", Port: 2222, User: "root", AuthMethod: AuthAgent}
	if manual.Target() != "root@[::1]:2222" {
		t.Fatalf("IPv6 target = %q", manual.Target())
	}
}
