package store

import "testing"

// Pure helpers only — no Postgres. DB-backed List/Upsert/Resolve coverage needs
// a live DATABASE_URL and is intentionally omitted here.

func TestNormalizeFallbackPolicy(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
	}{
		{"", FallbackCompatibleOnly},
		{"compatible_only", FallbackCompatibleOnly},
		{"COMPATIBLE_ONLY", FallbackCompatibleOnly},
		{"none", FallbackNone},
		{" None ", FallbackNone},
		{"weird", FallbackCompatibleOnly},
	}
	for _, tc := range cases {
		if got := normalizeFallbackPolicy(tc.in); got != tc.want {
			t.Fatalf("normalizeFallbackPolicy(%q)=%q want %q", tc.in, got, tc.want)
		}
	}
}

func TestProfileAllModels(t *testing.T) {
	t.Parallel()
	if !profileAllModels("auto", 0) {
		t.Fatal("auto with empty members should set AllModels")
	}
	if !profileAllModels("AUTO", 0) {
		t.Fatal("AUTO with empty members should set AllModels")
	}
	if profileAllModels("auto", 2) {
		t.Fatal("auto with members must not set AllModels")
	}
	if profileAllModels("rapide", 0) {
		t.Fatal("non-auto empty members must not set AllModels")
	}
}

func TestMemberPublicNames(t *testing.T) {
	t.Parallel()
	got := memberPublicNames([]ProfileMember{
		{PublicModel: " code ", Weight: 10},
		{PublicModel: "", Weight: 1},
		{PublicModel: "fast", Weight: 5},
	})
	if len(got) != 2 || got[0] != "code" || got[1] != "fast" {
		t.Fatalf("unexpected names: %#v", got)
	}
	if memberPublicNames(nil) != nil {
		t.Fatal("nil members should yield nil names")
	}
}

func TestNormalizeProfileName(t *testing.T) {
	t.Parallel()
	if got := normalizeProfileName("  Auto "); got != "auto" {
		t.Fatalf("got %q", got)
	}
}
